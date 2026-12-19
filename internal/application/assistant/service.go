// Package assistant provides an offline-first Local LLM & Voice Assistant for Domus.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

type Config struct {
	OllamaURL    string `json:"ollama_url"`
	Model        string `json:"model"`
	Enabled      bool   `json:"enabled"`
	SystemPrompt string `json:"system_prompt"`
}

type ActionExecuted struct {
	EntityKey string         `json:"entity_key"`
	Service   string         `json:"service"`
	Params    map[string]any `json:"params,omitempty"`
	Success   bool           `json:"success"`
	Message   string         `json:"message"`
}

type ChatResponse struct {
	UserPrompt      string           `json:"user_prompt"`
	ResponseText    string           `json:"response_text"`
	ActionsExecuted []ActionExecuted `json:"actions_executed"`
	EngineUsed      string           `json:"engine_used"` // "ollama" or "local_heuristic"
	ExecutionTimeMs int64            `json:"execution_time_ms"`
}

type VoiceSatellite struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	AreaName    string    `json:"area_name"`
	Status      string    `json:"status"` // "online", "listening", "muted", "offline"
	WakeWord    string    `json:"wake_word"`
	LastHeardAt time.Time `json:"last_heard_at"`
	MicMuted    bool      `json:"mic_muted"`
}

type Service struct {
	cfg        Config
	bus        events.Bus
	entityRepo entity.Repository
	httpClient *http.Client
	mu         sync.RWMutex
	satellites map[string]*VoiceSatellite
}

func NewService(cfg Config, bus events.Bus, entityRepo entity.Repository) *Service {
	if cfg.OllamaURL == "" {
		cfg.OllamaURL = "http://localhost:11434"
	}
	if cfg.Model == "" {
		cfg.Model = "llama3.2:3b"
	}
	if cfg.SystemPrompt == "" {
		cfg.SystemPrompt = "Sei Domus Assistant, l'assistente vocale locale e privato della casa domotica. Rispondi in italiano in modo conciso e amichevole."
	}

	s := &Service{
		cfg:        cfg,
		bus:        bus,
		entityRepo: entityRepo,
		httpClient: &http.Client{Timeout: 6 * time.Second},
		satellites: make(map[string]*VoiceSatellite),
	}

	return s
}

func (s *Service) GetConfig() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

func (s *Service) UpdateConfig(cfg Config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = cfg
}

// ProcessPrompt interprets user commands, executes actions and returns a voice/text response.
func (s *Service) ProcessPrompt(ctx context.Context, prompt string) (*ChatResponse, error) {
	start := time.Now()
	trimmed := strings.TrimSpace(prompt)
	if trimmed == "" {
		return &ChatResponse{
			UserPrompt:   prompt,
			ResponseText: "Non ho capito, puoi ripetere?",
			EngineUsed:   "local_heuristic",
		}, nil
	}

	// 1. Try Ollama LLM if enabled and reachable
	cfg := s.GetConfig()
	if cfg.Enabled {
		resp, err := s.queryOllama(ctx, trimmed)
		if err == nil && resp != nil {
			resp.ExecutionTimeMs = time.Since(start).Milliseconds()
			return resp, nil
		}
	}

	// 2. Fallback to offline Local Heuristic Engine
	resp := s.executeHeuristic(ctx, trimmed)
	resp.ExecutionTimeMs = time.Since(start).Milliseconds()
	return resp, nil
}

// BuildTools returns the OpenAI/Ollama-compatible tool schemas for Domus entity control.
func (s *Service) BuildTools() []map[string]any {
	return []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "control_device",
				"description": "Control a smart home light, switch or appliance (turn on, turn off, toggle, brightness)",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"entity_key": map[string]any{
							"type":        "string",
							"description": "Entity key, e.g. light.soggiorno, light.cucina, switch.fan, group.all_lights",
						},
						"service": map[string]any{
							"type":        "string",
							"enum":        []string{"turn_on", "turn_off", "toggle"},
							"description": "Service action to perform",
						},
						"brightness": map[string]any{
							"type":        "integer",
							"description": "Brightness percentage from 1 to 100",
						},
					},
					"required": []string{"entity_key", "service"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "set_climate",
				"description": "Set HVAC target temperature or heating setpoint on a thermostat",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"entity_key": map[string]any{
							"type":        "string",
							"description": "Thermostat entity key, e.g. climate.salotto, climate.camera",
						},
						"temperature": map[string]any{
							"type":        "number",
							"description": "Target temperature in degrees Celsius (e.g. 20.5)",
						},
					},
					"required": []string{"entity_key", "temperature"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "activate_scene",
				"description": "Activate a pre-configured automation scene or home routine",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"scene_id": map[string]any{
							"type":        "string",
							"description": "Scene identifier, e.g. scene.cinema, scene.buonanotte, scene.relax",
						},
					},
					"required": []string{"scene_id"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "query_entity_state",
				"description": "Read the live state or temperature of an entity",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"entity_key": map[string]any{
							"type":        "string",
							"description": "Entity key to check (e.g. sensor.temperatura_esterna, lock.portone)",
						},
					},
					"required": []string{"entity_key"},
				},
			},
		},
	}
}

// OllamaToolCall represents a tool invocation requested by Ollama.
type OllamaToolCall struct {
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

// ExecuteToolCall parses arguments and executes a smart home function call.
func (s *Service) ExecuteToolCall(ctx context.Context, name string, rawArgs []byte) (ActionExecuted, error) {
	// Clean raw arguments in case they are JSON-escaped strings
	trimmed := bytes.TrimSpace(rawArgs)
	if len(trimmed) > 1 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		var unescaped string
		if err := json.Unmarshal(trimmed, &unescaped); err == nil {
			trimmed = []byte(unescaped)
		}
	}

	var args map[string]any
	if err := json.Unmarshal(trimmed, &args); err != nil {
		return ActionExecuted{}, fmt.Errorf("failed to parse tool arguments: %w", err)
	}

	switch name {
	case "control_device":
		entityKey, _ := args["entity_key"].(string)
		if entityKey == "" {
			entityKey, _ = args["entity_id"].(string)
		}
		service, _ := args["service"].(string)
		if service == "" {
			service, _ = args["action"].(string)
		}
		if entityKey == "" || service == "" {
			return ActionExecuted{}, fmt.Errorf("control_device missing entity_key or service")
		}

		if service != "turn_on" && service != "turn_off" && service != "toggle" {
			return ActionExecuted{}, fmt.Errorf("control_device unsupported service %q", service)
		}
		ent, err := s.requireEntity(ctx, entityKey)
		if err != nil {
			return ActionExecuted{}, err
		}
		if !ent.Writable || (ent.Domain != "light" && ent.Domain != "switch" && ent.Domain != "fan" && ent.Domain != "cover") {
			return ActionExecuted{}, fmt.Errorf("control_device entity %q is not a writable light/switch/fan/cover", entityKey)
		}
		var params map[string]any
		if briRaw, ok := args["brightness"]; ok {
			b, ok := briRaw.(float64)
			if !ok || b < 1 || b > 100 {
				return ActionExecuted{}, fmt.Errorf("control_device brightness must be 1-100")
			}
			params = map[string]any{"brightness": int(b)}
		}
		if err := s.dispatchCommand(ctx, entityKey, service, params); err != nil {
			return ActionExecuted{EntityKey: entityKey, Service: service, Params: params, Success: false, Message: err.Error()}, err
		}
		return ActionExecuted{
			EntityKey: entityKey,
			Service:   service,
			Params:    params,
			Success:   true,
			Message:   fmt.Sprintf("Comando %s inviato a %s", service, entityKey),
		}, nil

	case "set_climate":
		entityKey, _ := args["entity_key"].(string)
		if entityKey == "" {
			entityKey, _ = args["entity_id"].(string)
		}
		var temp float64
		if tVal, ok := args["temperature"].(float64); ok {
			temp = tVal
		}
		if entityKey == "" || temp == 0 {
			return ActionExecuted{}, fmt.Errorf("set_climate missing entity_key or temperature")
		}
		if temp < 5 || temp > 35 {
			return ActionExecuted{}, fmt.Errorf("set_climate temperature %.1f outside 5-35°C", temp)
		}
		ent, err := s.requireEntity(ctx, entityKey)
		if err != nil {
			return ActionExecuted{}, err
		}
		if ent.Domain != "climate" || !ent.Writable {
			return ActionExecuted{}, fmt.Errorf("set_climate entity %q is not a writable climate entity", entityKey)
		}
		params := map[string]any{"temperature": temp}
		if err := s.dispatchCommand(ctx, entityKey, "set_temperature", params); err != nil {
			return ActionExecuted{EntityKey: entityKey, Service: "set_temperature", Params: params, Success: false, Message: err.Error()}, err
		}
		return ActionExecuted{
			EntityKey: entityKey,
			Service:   "set_temperature",
			Params:    params,
			Success:   true,
			Message:   fmt.Sprintf("Setpoint %.1f°C inviato a %s", temp, entityKey),
		}, nil

	case "activate_scene":
		sceneID, _ := args["scene_id"].(string)
		if sceneID == "" {
			sceneID, _ = args["entity_key"].(string)
		}
		if sceneID == "" {
			return ActionExecuted{}, fmt.Errorf("activate_scene missing scene_id")
		}

		ent, err := s.requireEntity(ctx, sceneID)
		if err != nil {
			return ActionExecuted{}, err
		}
		if ent.Domain != "scene" {
			return ActionExecuted{}, fmt.Errorf("activate_scene entity %q is not a scene", sceneID)
		}
		if err := s.dispatchCommand(ctx, sceneID, "activate", nil); err != nil {
			return ActionExecuted{EntityKey: sceneID, Service: "activate", Success: false, Message: err.Error()}, err
		}
		return ActionExecuted{
			EntityKey: sceneID,
			Service:   "activate",
			Success:   true,
			Message:   fmt.Sprintf("Attivazione scena %s inviata", sceneID),
		}, nil

	case "query_entity_state":
		entityKey, _ := args["entity_key"].(string)
		if entityKey == "" {
			entityKey, _ = args["entity_id"].(string)
		}
		if entityKey == "" {
			return ActionExecuted{}, fmt.Errorf("query_entity_state missing entity_key")
		}

		ent, err := s.requireEntity(ctx, entityKey)
		if err != nil {
			return ActionExecuted{}, err
		}
		msg := fmt.Sprintf("Stato attuale di %s: %s", entityKey, ent.State)

		return ActionExecuted{
			EntityKey: entityKey,
			Service:   "query_state",
			Success:   true,
			Message:   msg,
		}, nil

	default:
		return ActionExecuted{}, fmt.Errorf("unsupported tool: %s", name)
	}
}

// queryOllama calls the local Ollama API instance with tools and system prompt.
func (s *Service) queryOllama(ctx context.Context, prompt string) (*ChatResponse, error) {
	s.mu.RLock()
	ollamaURL := s.cfg.OllamaURL
	model := s.cfg.Model
	systemPrompt := s.cfg.SystemPrompt
	s.mu.RUnlock()

	reqBody := map[string]any{
		"model":  model,
		"stream": false,
		"tools":  s.BuildTools(),
		"messages": []map[string]any{
			{"role": "system", "content": systemPrompt + " Usa le function tools fornite quando l'utente ti chiede di controllare luci, clima o scene."},
			{"role": "user", "content": prompt},
		},
	}

	payloadBytes, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaURL+"/api/chat", bytes.NewReader(payloadBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	httpResp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ollama returned status %d", httpResp.StatusCode)
	}

	var ollamaRes struct {
		Message struct {
			Role      string           `json:"role"`
			Content   string           `json:"content"`
			ToolCalls []OllamaToolCall `json:"tool_calls"`
		} `json:"message"`
	}

	if err := json.NewDecoder(httpResp.Body).Decode(&ollamaRes); err != nil {
		return nil, err
	}

	var actions []ActionExecuted
	if len(ollamaRes.Message.ToolCalls) > 0 {
		for _, tc := range ollamaRes.Message.ToolCalls {
			act, err := s.ExecuteToolCall(ctx, tc.Function.Name, tc.Function.Arguments)
			if err != nil {
				actions = append(actions, ActionExecuted{Success: false, Message: "Comando non eseguito: " + err.Error()})
			} else {
				actions = append(actions, act)
			}
		}
	}

	reply := strings.TrimSpace(ollamaRes.Message.Content)
	engine := "ollama"

	if len(actions) > 0 {
		engine = "ollama_tool_calling"
		if reply == "" {
			if allSucceeded(actions) {
				reply = fmt.Sprintf("Fatto, ho inviato il comando a %s.", actions[0].EntityKey)
			} else {
				reply = "Non sono riuscito a eseguire il comando: " + actions[0].Message
			}
		}
	} else {
		// Fallback to heuristic parser if no tool was invoked by LLM
		heuristic := s.executeHeuristic(ctx, prompt)
		if len(heuristic.ActionsExecuted) > 0 {
			actions = heuristic.ActionsExecuted
		}
		if reply == "" {
			reply = heuristic.ResponseText
		}
	}

	return &ChatResponse{
		UserPrompt:      prompt,
		ResponseText:    reply,
		ActionsExecuted: actions,
		EngineUsed:      engine,
	}, nil
}

// --- Real-entity resolution (C10): the heuristic and tool paths must never
// invent entity keys or report success for a command that was not dispatched
// to an entity that actually exists.

func normalizeName(v string) string {
	v = strings.ToLower(v)
	v = strings.NewReplacer("_", " ", "-", " ", ".", " ").Replace(v)
	return strings.Join(strings.Fields(v), " ")
}

func (s *Service) listEntities(ctx context.Context, domain string) ([]*entity.Entity, error) {
	if s.entityRepo == nil {
		return nil, fmt.Errorf("assistant: entity repository not configured")
	}
	return s.entityRepo.List(ctx, entity.ListFilter{Domain: domain})
}

// resolveTargets returns writable, available entities of domain matching room
// (empty room = all). Callers decide ambiguity policy.
func (s *Service) resolveTargets(ctx context.Context, domain, room string) ([]*entity.Entity, error) {
	ents, err := s.listEntities(ctx, domain)
	if err != nil {
		return nil, err
	}
	var out []*entity.Entity
	for _, e := range ents {
		if e == nil || !e.Writable || !e.Available {
			continue
		}
		if room != "" {
			hay := normalizeName(e.EntityKey + " " + e.Name + " " + e.AreaID)
			if !strings.Contains(" "+hay+" ", " "+normalizeName(room)+" ") && !strings.Contains(hay, normalizeName(room)) {
				continue
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Service) requireEntity(ctx context.Context, key string) (*entity.Entity, error) {
	if s.entityRepo == nil {
		return nil, fmt.Errorf("assistant: entity repository not configured; cannot verify %q", key)
	}
	ent, err := s.entityRepo.GetByKey(ctx, key)
	if err != nil || ent == nil {
		return nil, fmt.Errorf("assistant: entity %q not found", key)
	}
	if !ent.Available {
		return nil, fmt.Errorf("assistant: entity %q is unavailable", key)
	}
	return ent, nil
}

// dispatchToAll dispatches to each target, returning one ActionExecuted per
// target with Success reflecting the actual Publish result.
func (s *Service) dispatchToAll(ctx context.Context, targets []*entity.Entity, service string, params map[string]any) []ActionExecuted {
	var actions []ActionExecuted
	for _, e := range targets {
		err := s.dispatchCommand(ctx, e.EntityKey, service, params)
		act := ActionExecuted{EntityKey: e.EntityKey, Service: service, Params: params, Success: err == nil}
		if err != nil {
			act.Message = "Comando non inviato: " + err.Error()
		} else {
			act.Message = fmt.Sprintf("Comando %s inviato a %s", service, e.EntityKey)
		}
		actions = append(actions, act)
	}
	return actions
}

func allSucceeded(actions []ActionExecuted) bool {
	if len(actions) == 0 {
		return false
	}
	for _, a := range actions {
		if !a.Success {
			return false
		}
	}
	return true
}

// currentTemperature reads a real temperature from entity attributes/state.
func currentTemperature(e *entity.Entity) (float64, bool) {
	if e.Attributes != "" {
		var attrs map[string]any
		if json.Unmarshal([]byte(e.Attributes), &attrs) == nil {
			for _, k := range []string{"current_temperature", "temperature"} {
				if v, ok := attrs[k].(float64); ok {
					return v, true
				}
			}
		}
	}
	if v, err := strconv.ParseFloat(strings.TrimSpace(e.State), 64); err == nil {
		return v, true
	}
	return 0, false
}

func wordPresent(lower, word string) bool {
	return regexp.MustCompile(`\b` + regexp.QuoteMeta(word) + `\b`).MatchString(lower)
}

// executeHeuristic implements offline keyword parsing for Italian commands.
// It only acts on entities that exist in the repository; when nothing real
// matches it says so instead of fabricating a success (audit C10).
func (s *Service) executeHeuristic(ctx context.Context, prompt string) *ChatResponse {
	lower := strings.ToLower(prompt)
	resp := func(text string, actions []ActionExecuted) *ChatResponse {
		return &ChatResponse{UserPrompt: prompt, ResponseText: text, ActionsExecuted: actions, EngineUsed: "local_heuristic"}
	}
	isTurnOn := wordPresent(lower, "accendi") || wordPresent(lower, "apri") || wordPresent(lower, "attiva")
	isTurnOff := wordPresent(lower, "spegni") || wordPresent(lower, "chiudi") || wordPresent(lower, "disattiva")
	// Negation / ambiguity: never guess an action the user negated or contradicted.
	if (isTurnOn || isTurnOff) && (wordPresent(lower, "non") || wordPresent(lower, "mai")) {
		return resp("Ho capito una negazione, quindi non eseguo nessun comando. Riformula in positivo se vuoi che agisca.", nil)
	}
	if isTurnOn && isTurnOff {
		return resp("La richiesta contiene sia accensione sia spegnimento: non eseguo nulla, dimmi quale delle due.", nil)
	}
	rooms := []string{"salotto", "soggiorno", "cucina", "camera", "bagno", "studio", "giardino", "ingresso", "balcone"}
	matchedRoom := ""
	for _, r := range rooms {
		if wordPresent(lower, r) {
			matchedRoom = r
			break
		}
	}
	// All lights on/off.
	if (isTurnOff || isTurnOn) && (wordPresent(lower, "tutto") || strings.Contains(lower, "tutte le luci") || strings.Contains(lower, "tutte luci")) {
		svc := "turn_off"
		if isTurnOn {
			svc = "turn_on"
		}
		targets, err := s.resolveTargets(ctx, "light", "")
		if err != nil || len(targets) == 0 {
			return resp("Non trovo nessuna luce reale e disponibile da comandare, quindi non ho eseguito nulla.", nil)
		}
		actions := s.dispatchToAll(ctx, targets, svc, nil)
		if !allSucceeded(actions) {
			return resp("Non sono riuscito a inviare il comando a tutte le luci.", actions)
		}
		if svc == "turn_off" {
			return resp(fmt.Sprintf("Ho inviato lo spegnimento a %d luci.", len(actions)), actions)
		}
		return resp(fmt.Sprintf("Ho inviato l'accensione a %d luci.", len(actions)), actions)
	}
	// Single-room / generic light.
	if isTurnOn || isTurnOff {
		svc := "turn_on"
		if isTurnOff {
			svc = "turn_off"
		}
		var params map[string]any
		if m := regexp.MustCompile(`(\d+)\s*%`).FindStringSubmatch(lower); len(m) > 1 {
			pct, _ := strconv.Atoi(m[1])
			if pct < 1 || pct > 100 {
				return resp("La luminosità deve essere tra 1% e 100%: non ho eseguito nulla.", nil)
			}
			params = map[string]any{"brightness": pct}
		}
		targets, err := s.resolveTargets(ctx, "light", matchedRoom)
		if err != nil || len(targets) == 0 {
			where := ""
			if matchedRoom != "" {
				where = " in " + matchedRoom
			}
			return resp(fmt.Sprintf("Non trovo nessuna luce reale e disponibile%s, quindi non ho eseguito nulla.", where), nil)
		}
		if matchedRoom == "" && len(targets) > 1 {
			return resp("Ci sono più luci e non hai detto quale stanza: non eseguo nulla, specifica la stanza.", nil)
		}
		actions := s.dispatchToAll(ctx, targets, svc, params)
		if !allSucceeded(actions) {
			return resp("Non sono riuscito a inviare il comando alla luce.", actions)
		}
		verb := "acceso"
		if svc == "turn_off" {
			verb = "spento"
		}
		where := ""
		if matchedRoom != "" {
			where = " in " + matchedRoom
		}
		return resp(fmt.Sprintf("Ho inviato il comando: luce %s%s (%d dispositivi).", verb, where, len(actions)), actions)
	}
	// Climate set / query.
	if strings.Contains(lower, "temperatura") || strings.Contains(lower, "gradi") {
		if m := regexp.MustCompile(`(\d+([.,]\d+)?)\s*(gradi|°)`).FindStringSubmatch(lower); len(m) > 1 {
			tempVal, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
			if tempVal < 5 || tempVal > 35 {
				return resp("La temperatura richiesta è fuori dall'intervallo consentito (5–35°C): non ho eseguito nulla.", nil)
			}
			targets, err := s.resolveTargets(ctx, "climate", matchedRoom)
			if err != nil || len(targets) == 0 {
				return resp("Non trovo nessun termostato reale e disponibile, quindi non ho impostato nulla.", nil)
			}
			if matchedRoom == "" && len(targets) > 1 {
				return resp("Ci sono più termostati: specifica la stanza, non ho impostato nulla.", nil)
			}
			actions := s.dispatchToAll(ctx, targets, "set_temperature", map[string]any{"temperature": tempVal})
			if !allSucceeded(actions) {
				return resp("Non sono riuscito a inviare il setpoint al termostato.", actions)
			}
			return resp(fmt.Sprintf("Ho inviato il setpoint di %.1f°C a %d termostati.", tempVal, len(actions)), actions)
		}
		// Query: average real readings only.
		var sum float64
		var n int
		for _, domain := range []string{"climate", "sensor"} {
			ents, err := s.listEntities(ctx, domain)
			if err != nil {
				continue
			}
			for _, e := range ents {
				if e == nil || !e.Available {
					continue
				}
				if domain == "sensor" && !strings.Contains(normalizeName(e.EntityKey+" "+e.Name), "temp") && e.UnitOfMeasurement != "°C" {
					continue
				}
				if matchedRoom != "" && !strings.Contains(normalizeName(e.EntityKey+" "+e.Name+" "+e.AreaID), matchedRoom) {
					continue
				}
				if v, ok := currentTemperature(e); ok {
					sum += v
					n++
				}
			}
		}
		if n == 0 {
			return resp("Non ho nessuna lettura di temperatura reale disponibile, quindi non posso dirti quanti gradi ci sono.", nil)
		}
		return resp(fmt.Sprintf("La temperatura media rilevata da %d sensori è di %.1f°C.", n, sum/float64(n)), nil)
	}
	if wordPresent(lower, "freddo") || (wordPresent(lower, "caldo") && !strings.Contains(lower, "scald")) {
		delta, svc := 1.0, "increase_temperature"
		if wordPresent(lower, "caldo") {
			delta, svc = -1.0, "decrease_temperature"
		}
		targets, err := s.resolveTargets(ctx, "climate", matchedRoom)
		if err != nil || len(targets) == 0 {
			return resp("Non trovo nessun termostato reale e disponibile, quindi non ho modificato nulla.", nil)
		}
		if matchedRoom == "" && len(targets) > 1 {
			return resp("Ci sono più termostati: specifica la stanza, non ho modificato nulla.", nil)
		}
		actions := s.dispatchToAll(ctx, targets, svc, map[string]any{"temperature_delta": delta})
		if !allSucceeded(actions) {
			return resp("Non sono riuscito a inviare la modifica al termostato.", actions)
		}
		purpose := "riscaldare"
		if delta < 0 {
			purpose = "rinfrescare"
		}
		return resp(fmt.Sprintf("Ho inviato una variazione di %+.0f°C a %d termostati per %s.", delta, len(actions), purpose), actions)
	}
	// Night / leaving routines: real scene if it exists + real lights off.
	// No perimeter/security verification is claimed: none is performed here.
	if strings.Contains(lower, "dormire") || strings.Contains(lower, "buonanotte") || strings.Contains(lower, "esco") || strings.Contains(lower, "sto uscendo") {
		sceneName := "buonanotte"
		if strings.Contains(lower, "esco") || strings.Contains(lower, "sto uscendo") {
			sceneName = "fuori casa"
		}
		var actions []ActionExecuted
		sceneDone := false
		if scenes, err := s.resolveTargets(ctx, "scene", sceneName); err == nil && len(scenes) > 0 {
			actions = append(actions, s.dispatchToAll(ctx, scenes[:1], "activate", nil)...)
			sceneDone = allSucceeded(actions)
		}
		lights, _ := s.resolveTargets(ctx, "light", "")
		lightActions := s.dispatchToAll(ctx, lights, "turn_off", nil)
		actions = append(actions, lightActions...)
		if len(actions) == 0 {
			return resp("Non trovo né una scena reale né luci disponibili: non ho eseguito nulla.", nil)
		}
		parts := []string{}
		if sceneDone {
			parts = append(parts, "scena attivata")
		} else {
			parts = append(parts, "nessuna scena corrispondente trovata")
		}
		parts = append(parts, fmt.Sprintf("spegnimento inviato a %d luci", len(lightActions)))
		greeting := "Buonanotte! "
		if sceneName != "buonanotte" {
			greeting = "A presto! "
		}
		return resp(greeting+strings.Join(parts, "; ")+". Non ho verificato il perimetro di sicurezza.", actions)
	}
	if strings.Contains(lower, "allarme") {
		if strings.Contains(lower, "attiva") || strings.Contains(lower, "arma") {
			return resp("Per motivi di sicurezza, puoi armare l'allarme direttamente dal pannello o inserire il PIN a voce.", nil)
		}
		ents, err := s.listEntities(ctx, "alarm_control_panel")
		if err != nil || len(ents) == 0 {
			return resp("Non ho nessuna centrale di allarme reale da cui leggere lo stato.", nil)
		}
		return resp(fmt.Sprintf("Stato allarme rilevato: %s.", ents[0].State), nil)
	}
	return resp("Non ho capito un comando eseguibile, quindi non ho eseguito nulla.", nil)
}

func (s *Service) dispatchCommand(ctx context.Context, entityKey, service string, params map[string]any) error {
	if s.bus == nil {
		return fmt.Errorf("assistant: event bus not configured")
	}
	{
		return s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.CommandRequested,
			OccurredAt: time.Now().UTC(),
			Source:     "assistant:voice_pipeline",
			Payload: map[string]any{
				"entity_key": entityKey,
				"service":    service,
				"params":     params,
			},
		})
	}
}

// RegisterSatellite adds or updates a voice satellite device.
func (s *Service) RegisterSatellite(sat VoiceSatellite) VoiceSatellite {
	s.mu.Lock()
	defer s.mu.Unlock()

	if sat.ID == "" {
		sat.ID = "sat_" + uuid.NewString()[:8]
	}
	if sat.Status == "" {
		sat.Status = "online"
	}
	sat.LastHeardAt = time.Now().UTC()
	s.satellites[sat.ID] = &sat
	return sat
}

// VoiceSatelliteConfig is the small, non-secret portion of a room satellite
// that can be provisioned through DOMUS_VOICE_SATELLITES_JSON.
type VoiceSatelliteConfig struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	AreaName string `json:"area_name"`
	WakeWord string `json:"wake_word,omitempty"`
}

// ConfigureSatellitesJSON loads up to 32 statically provisioned satellites.
// Configuration is kept in the service process and is reloaded on restart.
func (s *Service) ConfigureSatellitesJSON(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	if len(raw) > 16<<10 {
		return fmt.Errorf("assistant: voice satellite configuration exceeds 16 KiB")
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var configs []VoiceSatelliteConfig
	if err := decoder.Decode(&configs); err != nil {
		return fmt.Errorf("assistant: parse voice satellite configuration: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("assistant: voice satellite configuration has trailing JSON data")
	}
	if len(configs) > 32 {
		return fmt.Errorf("assistant: at most 32 voice satellites can be configured")
	}

	idPattern := regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
	seen := make(map[string]struct{}, len(configs))
	for _, cfg := range configs {
		if !idPattern.MatchString(cfg.ID) {
			return fmt.Errorf("assistant: invalid voice satellite ID %q", cfg.ID)
		}
		if strings.TrimSpace(cfg.Name) == "" || len(cfg.Name) > 128 {
			return fmt.Errorf("assistant: satellite %q requires a name up to 128 bytes", cfg.ID)
		}
		if strings.TrimSpace(cfg.AreaName) == "" || len(cfg.AreaName) > 128 {
			return fmt.Errorf("assistant: satellite %q requires an area_name up to 128 bytes", cfg.ID)
		}
		if _, duplicate := seen[cfg.ID]; duplicate {
			return fmt.Errorf("assistant: duplicate voice satellite ID %q", cfg.ID)
		}
		seen[cfg.ID] = struct{}{}
	}
	for _, cfg := range configs {
		s.RegisterSatellite(VoiceSatellite{
			ID: cfg.ID, Name: strings.TrimSpace(cfg.Name), AreaName: strings.TrimSpace(cfg.AreaName),
			WakeWord: strings.TrimSpace(cfg.WakeWord), Status: "online",
		})
	}
	return nil
}

// ListSatellites returns all registered room microphones and smart display satellites.
func (s *Service) ListSatellites() []VoiceSatellite {
	s.mu.RLock()
	defer s.mu.RUnlock()

	res := make([]VoiceSatellite, 0, len(s.satellites))
	for _, sat := range s.satellites {
		res = append(res, *sat)
	}
	return res
}

// ProcessSatelliteVoice handles voice prompts originating from a specific room satellite.
func (s *Service) ProcessSatelliteVoice(ctx context.Context, satID, prompt string) (*ChatResponse, error) {
	s.mu.Lock()
	sat, ok := s.satellites[satID]
	if ok && sat != nil {
		sat.LastHeardAt = time.Now().UTC()
		sat.Status = "listening"
	}
	s.mu.Unlock()

	// Contextual room adaptation: if prompt is generic (e.g. "accendi la luce") and satellite has an area name,
	// resolve room-specific intent if not already specified in the sentence.
	processedPrompt := prompt
	if sat != nil && sat.AreaName != "" {
		lower := strings.ToLower(prompt)
		if (strings.Contains(lower, "luce") || strings.Contains(lower, "luci")) &&
			!strings.Contains(lower, strings.ToLower(sat.AreaName)) &&
			!strings.Contains(lower, "tutt") {
			processedPrompt = fmt.Sprintf("%s in %s", prompt, sat.AreaName)
		}
	}

	resp, err := s.ProcessPrompt(ctx, processedPrompt)
	if ok && sat != nil {
		s.mu.Lock()
		sat.Status = "online"
		s.mu.Unlock()
	}
	return resp, err
}
