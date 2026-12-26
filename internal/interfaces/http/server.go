// Package http provides the HTTP server, routing, and middlewares for Domus.
package http

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	appalarm "github.com/domus-hub/domus/internal/application/alarm"
	appanomaly "github.com/domus-hub/domus/internal/application/anomaly"
	appassistant "github.com/domus-hub/domus/internal/application/assistant"
	"github.com/domus-hub/domus/internal/application/auth"
	appauto "github.com/domus-hub/domus/internal/application/automation"
	appbackup "github.com/domus-hub/domus/internal/application/backup"
	appbrand "github.com/domus-hub/domus/internal/application/brand"
	appcal "github.com/domus-hub/domus/internal/application/calendar"
	appcamera "github.com/domus-hub/domus/internal/application/camera"
	appchore "github.com/domus-hub/domus/internal/application/chore"
	appclimate "github.com/domus-hub/domus/internal/application/climate"
	appclimatehistory "github.com/domus-hub/domus/internal/application/climate_history"
	appcloudassistant "github.com/domus-hub/domus/internal/application/cloud_assistant"
	appdash "github.com/domus-hub/domus/internal/application/dashboard"
	"github.com/domus-hub/domus/internal/application/energy"
	appfailover "github.com/domus-hub/domus/internal/application/failover"
	appfinance "github.com/domus-hub/domus/internal/application/finance"
	apphelper "github.com/domus-hub/domus/internal/application/helper"
	apphist "github.com/domus-hub/domus/internal/application/history"
	apphome "github.com/domus-hub/domus/internal/application/homecare"
	appintelligence "github.com/domus-hub/domus/internal/application/intelligence"
	applogbook "github.com/domus-hub/domus/internal/application/logbook"
	appmarketplace "github.com/domus-hub/domus/internal/application/marketplace"
	appmedia "github.com/domus-hub/domus/internal/application/media"
	appmed "github.com/domus-hub/domus/internal/application/medicine"
	appmesh "github.com/domus-hub/domus/internal/application/mesh"
	appnotif "github.com/domus-hub/domus/internal/application/notification"
	appota "github.com/domus-hub/domus/internal/application/ota"
	apppantry "github.com/domus-hub/domus/internal/application/pantry"
	apppluginruntime "github.com/domus-hub/domus/internal/application/plugin_runtime"
	"github.com/domus-hub/domus/internal/application/presence"
	appsafety "github.com/domus-hub/domus/internal/application/safety"
	appscene "github.com/domus-hub/domus/internal/application/scene"
	appschedule "github.com/domus-hub/domus/internal/application/schedule"
	appscript "github.com/domus-hub/domus/internal/application/script"
	appshop "github.com/domus-hub/domus/internal/application/shopping"
	appstore "github.com/domus-hub/domus/internal/application/store"
	apptag "github.com/domus-hub/domus/internal/application/tag"
	appte "github.com/domus-hub/domus/internal/application/template_entity"
	appweather "github.com/domus-hub/domus/internal/application/weather"
	appwebhook "github.com/domus-hub/domus/internal/application/webhook"
	appzone "github.com/domus-hub/domus/internal/application/zone"
	"github.com/domus-hub/domus/internal/domain/events"
	domainShop "github.com/domus-hub/domus/internal/domain/shopping"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/config"
	"github.com/domus-hub/domus/internal/infrastructure/crypto"
	"github.com/domus-hub/domus/internal/infrastructure/lantls"
	"github.com/domus-hub/domus/internal/infrastructure/mdnsannouncer"
	mediadvr "github.com/domus-hub/domus/internal/infrastructure/media"
	"github.com/domus-hub/domus/internal/infrastructure/network"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	infrasup "github.com/domus-hub/domus/internal/infrastructure/supervisor"
	wsinfra "github.com/domus-hub/domus/internal/infrastructure/websocket"
	"github.com/domus-hub/domus/internal/interfaces/http/handlers"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/domus-hub/domus/internal/interfaces/http/swagger"
	wstransport "github.com/domus-hub/domus/internal/interfaces/websocket"
	"github.com/domus-hub/domus/internal/plugins/broadlink"
	matterplugin "github.com/domus-hub/domus/internal/plugins/matter"
	"github.com/domus-hub/domus/internal/plugins/midea"
	appocpp "github.com/domus-hub/domus/internal/plugins/ocpp"
	"github.com/domus-hub/domus/internal/plugins/open_display"
	"github.com/domus-hub/domus/internal/plugins/tuya_cloud"
	"github.com/domus-hub/domus/internal/plugins/tuya_local"
	"github.com/domus-hub/domus/internal/plugins/xiaomi_home"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
)

// ServerOption configures additional features on the HTTP server.
type ServerOption func(*Server)

// WithAuth attaches authentication service, rate limiter, and auth routes.
func WithAuth(authService *auth.Service, limiter *auth.RateLimiter) ServerOption {
	return func(s *Server) {
		s.authService = authService
		s.rateLimiter = limiter
	}
}

// WithRepositories attaches domain repositories and enables hardware/spatial routes.
func WithRepositories(repos *sqlite.Repositories, bus events.Bus) ServerOption {
	return func(s *Server) {
		s.repos = repos
		s.bus = bus
	}
}

// WithAutomation attaches an automation engine and scene service.
func WithAutomation(engine *appauto.Engine, sceneService *appscene.Service) ServerOption {
	return func(s *Server) {
		s.autoEngine = engine
		s.sceneService = sceneService
	}
}

// WithAdvancedFeatures configures energy load shedding, multi-tier presence, and solar calculations.
func WithAdvancedFeatures(energyCtrl *energy.Controller, presenceSvc *presence.Service, sunEngine *appauto.SunEngine, commute ...*presence.CommuteTracker) ServerOption {
	return func(s *Server) {
		s.energyCtrl = energyCtrl
		s.presenceSvc = presenceSvc
		s.sunEngine = sunEngine
		if len(commute) > 0 {
			s.commuteTracker = commute[0]
		}
	}
}

// WithSolarSystemConfig attaches the configured home coordinates used by solar forecast endpoints.
func WithSolarSystemConfig(latitude, longitude float64) ServerOption {
	return func(s *Server) {
		s.homeLatitude = latitude
		s.homeLongitude = longitude
	}
}

// WithBackupScheduler attaches the encrypted remote backup scheduler.
// WithShareSecretKey sets the persistent dashboard share-token signing
// key (derived from the master key in main), so share links survive
// restarts instead of using a per-process random key (SEC-16).
func WithShareSecretKey(key []byte) ServerOption {
	return func(s *Server) { s.shareSecretKey = key }
}

func WithBackupScheduler(scheduler *appbackup.Scheduler) ServerOption {
	return func(s *Server) { s.backupScheduler = scheduler }
}

// WithOCPPController attaches the OCPP controller and dedicated station listener.
func WithOCPPController(controller *appocpp.Controller, listenAddr string) ServerOption {
	return func(s *Server) {
		s.ocppController = controller
		s.ocppListenAddr = strings.TrimSpace(listenAddr)
		if s.ocppListenAddr == "" {
			s.ocppListenAddr = ":9000"
		}
	}
}

// WithClimateHistory attaches climate telemetry collection and analytics.
func WithClimateHistory(service *appclimatehistory.Service) ServerOption {
	return func(s *Server) { s.climateHistory = service }
}

// WithWebPushService attaches the authenticated browser Web Push service.
func WithWebPushService(service *appnotif.WebPushService) ServerOption {
	return func(s *Server) { s.webPushService = service }
}

// WithWebSocket attaches the WebSocket real-time broadcast hub.
func WithWebSocket(hub *wsinfra.Hub) ServerOption {
	return func(s *Server) {
		s.wsHub = hub
	}
}

// WithMQTTStatus sets the MQTT broker connectivity state for metrics.
func WithMQTTStatus(connected bool) ServerOption {
	return func(s *Server) {
		s.mqttConnected = connected
	}
}

// WithCORS configures the allowed CORS origins (for dev frontends on different ports).
func WithCORS(origins []string) ServerOption {
	return func(s *Server) {
		s.allowedOrigins = origins
	}
}

// Server encapsulates the HTTP router and net/http server lifecycle.
type Server struct {
	cfg                    config.ServerConfig
	router                 chi.Router
	httpServer             *http.Server
	listener               net.Listener
	lanHTTPServer          *http.Server
	mdnsAnnouncer          *mdnsannouncer.Announcer
	lanListener            net.Listener
	startedAt              time.Time
	authService            *auth.Service
	rateLimiter            *auth.RateLimiter
	repos                  *sqlite.Repositories
	bus                    events.Bus
	wsHub                  *wsinfra.Hub
	webPushService         *appnotif.WebPushService
	autoEngine             *appauto.Engine
	sceneService           *appscene.Service
	mqttConnected          bool
	allowedOrigins         []string
	energyCtrl             *energy.Controller
	presenceSvc            *presence.Service
	sunEngine              *appauto.SunEngine
	homeLatitude           float64
	homeLongitude          float64
	commuteTracker         *presence.CommuteTracker
	vacationSim            *presence.VacationSimulator
	vacationCancel         context.CancelFunc
	tuyaLocalAdapter       *tuya_local.Adapter
	broadlinkAdapter       *broadlink.Adapter
	predictiveClimate      *appclimate.PredictiveService
	climateHistory         *appclimatehistory.Service
	openDisplayAdapter     *open_display.Adapter
	pluginRuntime          *apppluginruntime.Manager
	predictiveCancel       context.CancelFunc
	predictiveDone         chan struct{}
	backupScheduler        *appbackup.Scheduler
	shareSecretKey         []byte
	backupCancel           context.CancelFunc
	ocppController         *appocpp.Controller
	ocppCentral            *appocpp.CentralSystem
	ocppHTTPServer         *http.Server
	ocppListenAddr         string
	ocppModulationMonitors []*energy.OCPPModulationMonitor
	ocppModulationCancels  []context.CancelFunc
	matterAdapter          *matterplugin.Adapter
	waterMonitor           *appanomaly.WaterMonitor
	waterMonitorCancel     context.CancelFunc
	intelligence           *appintelligence.Correlator
	failoverSvc            *appfailover.Service
}

// initializeVacationSimulator restores persisted routines before HTTP routes are exposed.
// The worker itself starts only after the HTTP server successfully binds its listeners.
func (s *Server) initializeVacationSimulator() {
	if s.repos == nil || s.repos.Vacation == nil {
		return
	}
	enabled, jitterMinutes, err := s.repos.Vacation.GetConfig(context.Background())
	if err != nil {
		slog.Error("vacation simulator disabled: could not load persisted configuration", "error", err)
		return
	}
	actions, err := s.repos.Vacation.ListActions(context.Background())
	if err != nil {
		slog.Error("vacation simulator disabled: could not restore persisted routines", "error", err)
		return
	}
	sim := presence.NewVacationSimulator(s.bus, presence.VacationSimulatorConfig{
		Enabled: enabled, JitterMinutes: jitterMinutes,
	}).WithActionStore(s.repos.Vacation)
	for _, action := range actions {
		if err := sim.RegisterAction(action); err != nil {
			slog.Error("vacation routine ignored because its stored configuration is invalid",
				"action_id", action.ID, "error", err)
		}
	}
	s.vacationSim = sim
	slog.Info("vacation simulator initialized", "enabled", enabled, "routines", len(sim.ListActions()))
}

// NewServer builds and configures the HTTP server and router.
// configuredSolarCapacityKW reads the explicitly configured installed PV peak power.
func configuredSolarCapacityKW() float64 {
	value, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("DOMUS_PV_CAPACITY_KWP")), 64)
	if err != nil || value != value || value <= 0 || value > 1000 {
		return 0
	}
	return value
}

func NewServer(cfg config.ServerConfig, version string, startedAt time.Time, pinger handlers.Pinger, opts ...ServerOption) *Server {
	srv := &Server{
		cfg:       cfg,
		startedAt: startedAt,
	}

	for _, opt := range opts {
		opt(srv)
	}
	if cfg.Host != "127.0.0.1" && cfg.Host != "::1" && !strings.EqualFold(cfg.Host, "localhost") && !cfg.CookieSecure {
		slog.Warn("SECURITY: listening on " + cfg.Host + " over plain HTTP with cookie_secure=false; session cookies can be sniffed on the network. Enable HTTPS (LAN listener or trusted reverse proxy), set cookie_secure=true, and never expose this port beyond a trusted LAN/Tailscale")
	}
	if srv.bus != nil {
		srv.intelligence = appintelligence.NewCorrelator(srv.bus)
	}
	srv.initializeVacationSimulator()
	srv.matterAdapter = matterplugin.NewAdapter("matter", srv.bus)

	if srv.ocppController != nil {
		password := strings.TrimSpace(os.Getenv("DOMUS_OCPP_PASSWORD"))
		certPath := strings.TrimSpace(os.Getenv("DOMUS_OCPP_TLS_CERT"))
		keyPath := strings.TrimSpace(os.Getenv("DOMUS_OCPP_TLS_KEY"))
		allowInsecure := strings.EqualFold(strings.TrimSpace(os.Getenv("DOMUS_OCPP_ALLOW_INSECURE_LAN")), "true")
		allowed := make([]string, 0)
		for _, id := range strings.Split(os.Getenv("DOMUS_OCPP_CHARGE_POINTS"), ",") {
			if id = strings.TrimSpace(id); id != "" {
				allowed = append(allowed, id)
			}
		}
		switch {
		case password == "":
			slog.Warn("OCPP listener disabled: DOMUS_OCPP_PASSWORD is not configured")
			srv.ocppController = nil
		case len(allowed) == 0:
			slog.Warn("OCPP listener disabled: DOMUS_OCPP_CHARGE_POINTS must list the enrolled charge point IDs")
			srv.ocppController = nil
		case (certPath == "") != (keyPath == ""):
			slog.Warn("OCPP listener disabled: both TLS certificate and key must be configured")
			srv.ocppController = nil
		case certPath == "" && !allowInsecure:
			slog.Warn("OCPP listener disabled: WSS certificate/key are required; set DOMUS_OCPP_ALLOW_INSECURE_LAN=true only for an isolated development LAN")
			srv.ocppController = nil
		default:
			central, err := appocpp.NewCentralSystem(srv.ocppController, appocpp.CentralSystemConfig{
				Password: password, AllowedChargePointIDs: allowed,
			})
			if err != nil {
				slog.Error("OCPP listener disabled: invalid central system configuration", "error", err)
				srv.ocppController = nil
			} else {
				srv.ocppCentral = central
				if srv.repos != nil && srv.repos.Wallbox != nil {
					srv.ocppController.WithTelemetryObserver(func(ctx context.Context, telem appocpp.WallboxTelemetry, mode appocpp.ChargingMode) error {
						return srv.repos.Wallbox.SaveChargePoint(ctx, telem, mode)
					})
				}
				srv.ocppHTTPServer = &http.Server{
					Addr: srv.ocppListenAddr, Handler: central,
					ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 1 << 20,
				}
			}
		}
	}

	// Automatic OCPP modulation is only enabled when both required live power
	// entities are configured. Missing/stale sensor values skip the command.
	if srv.ocppCentral != nil && srv.ocppController != nil && srv.repos != nil && srv.repos.Entities != nil {
		solarEntity := strings.TrimSpace(os.Getenv("DOMUS_OCPP_SOLAR_SURPLUS_ENTITY"))
		houseLoadEntity := strings.TrimSpace(os.Getenv("DOMUS_OCPP_HOUSE_LOAD_ENTITY"))
		if solarEntity == "" || houseLoadEntity == "" {
			slog.Warn("OCPP automatic modulation disabled: DOMUS_OCPP_SOLAR_SURPLUS_ENTITY and DOMUS_OCPP_HOUSE_LOAD_ENTITY must identify live W/kW sensors")
		} else {
			for _, cpID := range strings.Split(os.Getenv("DOMUS_OCPP_CHARGE_POINTS"), ",") {
				cpID = strings.TrimSpace(cpID)
				if cpID == "" {
					continue
				}
				monitor, err := energy.NewOCPPModulationMonitor(
					srv.ocppController, srv.repos.Entities, cpID, solarEntity, houseLoadEntity,
					10*time.Second, 45*time.Second,
				)
				if err != nil {
					slog.Error("OCPP energy monitor could not be initialized", "charge_point", cpID, "error", err)
					continue
				}
				srv.ocppModulationMonitors = append(srv.ocppModulationMonitors, monitor)
			}
		}
	}

	// Tuya Cloud & Smart Life direct integration (grant_type=1 + QR Code UID Link)
	var tuyaCloudClient tuya_cloud.Provider
	clientID := os.Getenv("TUYA_CLIENT_ID")
	if clientID == "" {
		clientID = os.Getenv("TUYA_CLOUD_CLIENT_ID")
	}
	secret := os.Getenv("TUYA_CLIENT_SECRET")
	if secret == "" {
		secret = os.Getenv("TUYA_CLOUD_CLIENT_SECRET")
	}
	baseURL := os.Getenv("TUYA_ENDPOINT")
	if baseURL == "" {
		baseURL = os.Getenv("TUYA_CLOUD_BASE_URL")
	}
	if baseURL == "" {
		baseURL = "https://openapi.tuyaeu.com"
	}
	uid := os.Getenv("TUYA_UID")
	if uid == "" {
		uid = os.Getenv("TUYA_CLOUD_UID")
	}

	// End-user Smart Life OAuth uses a separate Tuya App Authorization key pair.
	var tuyaOAuthHandler *handlers.TuyaOAuthHandler
	var tuyaOAuthClient *tuya_cloud.OAuthClient
	oauthClientID, oauthSecret, oauthIdentifier := os.Getenv("TUYA_OAUTH_APP_CLIENT_ID"), os.Getenv("TUYA_OAUTH_APP_CLIENT_SECRET"), os.Getenv("TUYA_OAUTH_IDENTIFIER")
	oauthAuthorizeURL, oauthCallbackURL := os.Getenv("TUYA_OAUTH_AUTHORIZE_URL"), os.Getenv("TUYA_OAUTH_CALLBACK_URL")
	if oauthClientID != "" && oauthSecret != "" && oauthIdentifier != "" && oauthAuthorizeURL != "" && oauthCallbackURL != "" && srv.repos != nil && srv.repos.DB != nil && srv.repos.Cipher != nil {
		oauthBaseURL := os.Getenv("TUYA_OAUTH_BASE_URL")
		if oauthBaseURL == "" {
			oauthBaseURL = os.Getenv("TUYA_CLOUD_BASE_URL")
		}
		if oauthBaseURL == "" {
			oauthBaseURL = "https://openapi.tuyaeu.com"
		}
		oauthClient, err := tuya_cloud.NewOAuthClient(tuya_cloud.OAuthConfig{ClientID: oauthClientID, Secret: oauthSecret, Identifier: oauthIdentifier, BaseURL: oauthBaseURL})
		if err != nil {
			slog.Error("tuya user OAuth disabled: invalid configuration", "error", err)
		} else {
			tuyaOAuthClient = oauthClient
		}
	} else if oauthClientID != "" || oauthSecret != "" || oauthIdentifier != "" || oauthAuthorizeURL != "" || oauthCallbackURL != "" {
		slog.Warn("tuya user OAuth disabled: App Authorization credentials, HTTPS H5 URL, callback URL and encrypted database storage are all required")
	}

	// New vendor integrations share the existing encrypted integration repository.
	var imouLifeHandler *handlers.ImouLifeHandler
	var xiaomiHomeHandler *handlers.XiaomiHomeHandler
	var xiaomiCloudHandler *handlers.XiaomiCloudHandler
	var vesyncHandler *handlers.VeSyncHandler
	var mideaHandler *handlers.MideaHandler
	if srv.repos != nil && srv.repos.Integrations != nil && srv.repos.Cipher != nil {
		var handlerErr error
		imouLifeHandler, handlerErr = handlers.NewImouLifeHandler(srv.repos.Integrations, srv.repos.Cipher)
		if handlerErr == nil {
			imouLifeHandler.WithEventBus(srv.bus)
		}
		if handlerErr != nil {
			slog.Error("Imou Life integration disabled: handler initialization failed", "error", handlerErr)
		}
		xiaomiHomeHandler, handlerErr = handlers.NewXiaomiHomeHandler(srv.repos.Integrations, srv.repos.Cipher)
		if handlerErr != nil {
			slog.Error("Xiaomi Home local integration disabled: handler initialization failed", "error", handlerErr)
		}
		xiaomiCloudHandler, handlerErr = handlers.NewXiaomiCloudHandler(
			srv.repos.Integrations, srv.repos.Devices, srv.repos.Entities, srv.repos.Cipher, srv.bus,
		)
		if handlerErr != nil {
			slog.Error("Xiaomi Home Cloud integration disabled: handler initialization failed", "error", handlerErr)
		}
		vesyncHandler, handlerErr = handlers.NewVeSyncHandler(srv.repos.Integrations, srv.repos.Cipher)
		if handlerErr != nil {
			slog.Error("VeSync cloud integration disabled: handler initialization failed", "error", handlerErr)
		}
		mideaHandler, handlerErr = handlers.NewMideaHandler(
			srv.repos.Integrations, srv.repos.Cipher, srv.repos.Devices, srv.repos.Entities,
		)
		if handlerErr == nil {
			mideaHandler.WithEventBus(srv.bus)
		}
		if handlerErr != nil {
			slog.Error("Midea SmartHome integration disabled: handler initialization failed", "error", handlerErr)
		}
	} else {
		slog.Warn("Xiaomi Home and Imou Life integrations disabled: encrypted integration storage is required")
	}

	// Protocol adapters share one Registry, persistence format and supervised lifecycle.
	// The historical feature-specific HTTP handlers below remain stable while the
	// underlying adapters are progressively moved behind this manager.
	if srv.repos != nil && srv.bus != nil && srv.repos.Cipher != nil {
		manager, managerErr := apppluginruntime.NewManager(srv.repos, srv.bus)
		if managerErr != nil {
			slog.Error("plugin runtime disabled: registry initialization failed", "error", managerErr)
		} else {
			srv.pluginRuntime = manager
			if xiaomiCloudHandler != nil {
				xiaomiCloudHandler.WithPluginManager(manager)
			}
			if imouLifeHandler != nil {
				imouLifeHandler.WithPluginManager(manager)
			}
			if vesyncHandler != nil {
				vesyncHandler.WithPluginManager(manager)
			}
			if mideaHandler != nil {
				mideaHandler.WithPluginManager(manager)
			}

			// These protocol transports are managed by the shared plugin runtime,
			// while their existing HTTP handlers continue to own the encrypted
			// user/account configuration and public API compatibility.
			var xiaomiLocalRuntime *xiaomi_home.LocalAdapter

			if xiaomiHomeHandler != nil {
				if adapter, err := manager.Prepare(context.Background(), "xiaomi_miio_transport", "xiaomi_miio_transport", json.RawMessage(`{}`)); err != nil {
					slog.Error("Xiaomi Home local plugin preparation failed", "error", err)
				} else if typed, ok := adapter.(*xiaomi_home.LocalAdapter); ok {
					xiaomiLocalRuntime = typed
				}
			}
			if srv.repos.DB != nil {
				if adapter, err := manager.Prepare(context.Background(), "tuya_local", "tuya_local", json.RawMessage(`{}`)); err != nil {
					slog.Error("Tuya Local plugin preparation failed", "error", err)
				} else if typed, ok := adapter.(*tuya_local.Adapter); ok {
					srv.tuyaLocalAdapter = typed
				}
				if err := restoreLegacyBroadlinkInstance(context.Background(), manager, srv.repos.DB); err != nil {
					slog.Error("BroadLink legacy device migration failed", "error", err)
				}
			}
			if strings.EqualFold(strings.TrimSpace(os.Getenv("DOMUS_OPENDISPLAY_ENABLED")), "true") {
				bridgeURL := strings.TrimSpace(os.Getenv("DOMUS_OPENDISPLAY_BRIDGE_URL"))
				bridgeToken := strings.TrimSpace(os.Getenv("DOMUS_OPENDISPLAY_BRIDGE_TOKEN"))
				pollInterval := 60 * time.Second
				if raw := strings.TrimSpace(os.Getenv("DOMUS_OPENDISPLAY_DISCOVERY_INTERVAL")); raw != "" {
					if parsed, err := time.ParseDuration(raw); err == nil {
						pollInterval = parsed
					} else {
						slog.Error("OpenDisplay disabled: invalid DOMUS_OPENDISPLAY_DISCOVERY_INTERVAL", "error", err)
					}
				}
				scanSeconds := 6
				if raw := strings.TrimSpace(os.Getenv("DOMUS_OPENDISPLAY_BLE_SCAN_SECONDS")); raw != "" {
					if parsed, err := strconv.Atoi(raw); err == nil {
						scanSeconds = parsed
					} else {
						slog.Error("OpenDisplay disabled: invalid DOMUS_OPENDISPLAY_BLE_SCAN_SECONDS", "error", err)
					}
				}
				httpTimeout := 45 * time.Second
				if raw := strings.TrimSpace(os.Getenv("DOMUS_OPENDISPLAY_HTTP_TIMEOUT")); raw != "" {
					if parsed, err := time.ParseDuration(raw); err == nil {
						httpTimeout = parsed
					} else {
						slog.Error("OpenDisplay disabled: invalid DOMUS_OPENDISPLAY_HTTP_TIMEOUT", "error", err)
					}
				}
				pluginConfig, err := json.Marshal(map[string]any{
					"bridge_url": bridgeURL, "token": bridgeToken,
					"poll_interval": pollInterval.String(), "scan_seconds": scanSeconds,
					"http_timeout": httpTimeout.String(),
				})
				if err != nil {
					slog.Error("OpenDisplay plugin configuration could not be encoded", "error", err)
				} else if adapter, err := manager.Prepare(context.Background(), open_display.IntegrationID, open_display.IntegrationID, pluginConfig); err != nil {
					slog.Error("OpenDisplay plugin preparation failed", "error", err)
				} else if typed, ok := adapter.(*open_display.Adapter); ok {
					srv.openDisplayAdapter = typed
				}
			}
			tuyaCloudInstanceID := ""
			if instances, err := manager.ListInstances(context.Background()); err != nil {
				slog.Warn("could not inspect saved plugin instances", "error", err)
			} else {
				for _, instance := range instances {
					if instance.Type == tuya_cloud.PluginType {
						if instance.Enabled {
							tuyaCloudInstanceID = instance.ID
						}
						break
					}
				}
			}
			if tuyaCloudInstanceID == "" && clientID != "" && secret != "" {
				pluginValues := map[string]any{
					"client_id": clientID, "secret": secret, "base_url": baseURL,
				}
				if strings.TrimSpace(uid) != "" {
					pluginValues["uid"] = uid
				}
				if schema := strings.TrimSpace(os.Getenv("TUYA_CLOUD_SCHEMA")); schema != "" {
					pluginValues["schema"] = schema
				}
				pluginConfig, err := json.Marshal(pluginValues)
				if err != nil {
					slog.Error("Tuya Cloud plugin config encoding failed", "error", err)
				} else if instance, err := manager.Create(context.Background(), tuya_cloud.PluginType, tuya_cloud.PluginType, "Tuya Cloud OpenAPI", pluginConfig, true); err != nil {
					slog.Error("Tuya Cloud plugin instance creation failed", "error", err)
				} else {
					tuyaCloudInstanceID = instance.ID
				}
			}
			if err := manager.Start(context.Background()); err != nil {
				slog.Error("plugin runtime failed to start", "error", err)
			}

			if xiaomiHomeHandler != nil && xiaomiLocalRuntime != nil {
				if err := xiaomiHomeHandler.WithPluginAdapter(xiaomiLocalRuntime); err != nil {
					slog.Error("Xiaomi Home local handler could not bind plugin runtime", "error", err)
				}
			}
			if mideaHandler != nil {
				if adapter, ok := manager.GetAdapter(midea.IntegrationID); ok {
					if typed, ok := adapter.(*midea.RuntimeAdapter); ok {
						if err := mideaHandler.WithRuntimeAdapter(typed); err != nil {
							slog.Error("Midea handler could not bind its managed plugin instance", "error", err)
						}
					} else {
						slog.Error("Midea plugin manager returned an unexpected adapter type")
					}
				}
			}
			if tuyaCloudInstanceID != "" {
				if adapter, ok := manager.GetAdapter(tuyaCloudInstanceID); ok {
					if provider, ok := adapter.(tuya_cloud.Provider); ok {
						tuyaCloudClient = provider
					}
				}
			}
			// A saved plugin instance may use a non-default instance ID (the
			// protocol is single-instance, but IDs are user-defined in the manager UI).
			if tuyaCloudClient == nil {
				if instances, err := manager.ListInstances(context.Background()); err == nil {
					for _, instance := range instances {
						if instance.Type != tuya_cloud.PluginType || !instance.Enabled {
							continue
						}
						if adapter, ok := manager.GetAdapter(instance.ID); ok {
							if provider, ok := adapter.(tuya_cloud.Provider); ok {
								tuyaCloudClient = provider
							}
						}
						break
					}
				}
			}
		}
	} else {
		// Compatibility path for installations without the encrypted integration vault.
		// Only Tuya Local's existing legacy device database can still be opened.
		if srv.bus != nil {
			srv.tuyaLocalAdapter = tuya_local.NewAdapter("tuya_local", srv.bus)
			if srv.repos != nil {
				if srv.repos.DB != nil {
					srv.tuyaLocalAdapter.WithPersistence(srv.repos.DB, srv.repos.Cipher)
				}
				srv.tuyaLocalAdapter.WithRepositories(srv.repos.Devices, srv.repos.Entities)
			}
			if err := srv.tuyaLocalAdapter.Start(context.Background()); err != nil {
				slog.Warn("tuya_local: adapter background start failed", "error", err)
			}
		}
		if srv.bus != nil && srv.repos != nil && srv.repos.DB != nil && srv.repos.Cipher != nil {
			srv.broadlinkAdapter = broadlink.NewAdapter("broadlink_local", srv.bus).
				WithPersistence(srv.repos.DB, srv.repos.Cipher).
				WithRepositories(srv.repos.Devices, srv.repos.Entities)
			if err := srv.broadlinkAdapter.Start(context.Background()); err != nil {
				slog.Error("broadlink_local: adapter startup failed", "error", err)
				srv.broadlinkAdapter = nil
			}
		}
	}
	if srv.pluginRuntime == nil && tuyaCloudClient == nil && clientID != "" && secret != "" {
		legacyClient, err := tuya_cloud.New(tuya_cloud.Config{
			ClientID: clientID, Secret: secret, BaseURL: baseURL, UID: uid, Schema: os.Getenv("TUYA_CLOUD_SCHEMA"),
		})
		if err != nil {
			slog.Error("tuya cloud integration disabled: invalid configuration", "error", err)
		} else {
			tuyaCloudClient = legacyClient
		}
	}
	if tuyaOAuthClient != nil {
		h, err := handlers.NewTuyaOAuthHandler(srv.repos.DB, srv.repos.Cipher, tuyaOAuthClient, oauthClientID, oauthAuthorizeURL, oauthCallbackURL, srv.pluginRuntime)
		if err != nil {
			slog.Error("tuya user OAuth disabled: handler initialization failed", "error", err)
		} else {
			tuyaOAuthHandler = h
		}
	}
	if srv.tuyaLocalAdapter != nil && tuyaOAuthHandler != nil {
		tuyaOAuthHandler.WithLocalAdapter(srv.tuyaLocalAdapter)
	}

	srv.failoverSvc = buildFailoverService(srv)
	srv.failoverSvc.Start(context.Background())
	r := chi.NewRouter()

	// Global standard middlewares
	r.Use(chimw.RequestID)
	// NOTE: chimw.RealIP (chi's X-Forwarded-For rewriter) is intentionally
	// omitted. Domus is a local-first hub: the authenticated TCP peer address
	// in r.RemoteAddr is always the source of truth. Blindly trusting XFF
	// headers enables client-IP spoofing (CVE-2026-114437).
	r.Use(domusmw.TraceContext())
	r.Use(domusmw.RequestLogger())
	r.Use(chimw.Recoverer)

	// Security headers (CSP, X-Frame-Options, etc.) and payload limits
	r.Use(domusmw.SecurityHeaders())
	r.Use(domusmw.MaxBodySize(4 * 1024 * 1024)) // 4 MB payload limit against inflation DoS

	// CORS (optional, for development frontends)
	if len(srv.allowedOrigins) > 0 {
		r.Use(domusmw.CORS(srv.allowedOrigins))
	}

	// If auth service is present, extract sessions globally
	if srv.authService != nil {
		r.Use(domusmw.Authenticate(srv.authService, srv.cfg.CookieSecure, srv.cfg.TrustedProxies...))
	}
	// Enforce double-submit CSRF tokens after session authentication has
	// populated the request context. Bearer-token clients remain unaffected.
	r.Use(domusmw.CSRFProtection(srv.allowedOrigins...))

	// The generated local CA bootstrap files are public trust anchors, not
	// credentials. Register them only when Domus manages the LAN certificate.
	if cfg.LAN.Enabled && cfg.LAN.TLSCertFile == "" && cfg.LAN.TLSKeyFile == "" {
		registerLANTrustRoutes(r)
	}

	healthHandler := handlers.NewHealthHandler(version, startedAt, pinger)
	swaggerHandler := swagger.NewHandler()

	// Public health routes
	r.Method(http.MethodGet, "/health", healthHandler)
	// Leader-only health for the external keepalived track script: 200
	// only where writes are allowed (see failover.LeaderHealthy).
	r.Get("/health/leader", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if srv.failoverSvc != nil && !srv.failoverSvc.LeaderHealthy() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]bool{"leader": false})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{"leader": true})
	})

	// Embedded OpenAPI & Swagger UI documentation routes
	r.Get("/docs", swaggerHandler.ServeUI)
	r.Get("/swagger", swaggerHandler.ServeUI)
	r.Get("/api/openapi.yaml", swaggerHandler.ServeSpec)

	// WebSocket real-time route
	if srv.wsHub != nil {
		wsH := wstransport.NewHandler(srv.wsHub, srv.authService, srv.allowedOrigins...)
		if srv.repos != nil {
			wsH.WithBusAndRepo(srv.bus, srv.repos.Entities)
		} else {
			wsH.WithBusAndRepo(srv.bus, nil)
		}
		r.Method(http.MethodGet, "/ws", wsH)
	}

	// API v1 namespace
	r.Route("/api/v1", func(api chi.Router) {
		// Chi requires middleware to be registered before the first route.
		api.Use(domusmw.Idempotency(nil))
		api.Use(domusmw.FailoverFence(srv.failoverSvc))

		if srv.repos != nil && srv.repos.BannedIPs != nil {
			api.Use(domusmw.IPBanMiddleware(srv.repos.BannedIPs))
		}

		// Register the public provider callback only after all API middleware.
		// It is intentionally unauthenticated; its one-time state binds it to
		// the administrator who initiated the authorization.
		if tuyaOAuthHandler != nil {
			tuyaOAuthHandler.RegisterCallback(api)
		}
		if imouLifeHandler != nil {
			imouLifeHandler.RegisterCallback(api)
		}
		if xiaomiCloudHandler != nil {
			xiaomiCloudHandler.RegisterCallback(api)
		}

		if srv.wsHub != nil {
			wsH := wstransport.NewHandler(srv.wsHub, srv.authService, srv.allowedOrigins...)
			if srv.repos != nil {
				wsH.WithBusAndRepo(srv.bus, srv.repos.Entities)
			} else {
				wsH.WithBusAndRepo(srv.bus, nil)
			}
			api.Method(http.MethodGet, "/ws", wsH)
		}

		api.Route("/system", func(sys chi.Router) {
			// Health remains public for local service supervision and installer probes.
			sys.Method(http.MethodGet, "/health", healthHandler)

			// Operational diagnostics and maintenance can expose host details or
			// alter appliance state: require an authenticated administrator.
			sys.With(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin)).Get("/diagnostics", handlers.NewSystemOSHandler(infrasup.NewClient("/run/domus/supervisor.sock", "")).GetDiagnostics)
			sys.With(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin)).Get("/diagnostics/export", handlers.NewSystemOSHandler(infrasup.NewClient("/run/domus/supervisor.sock", "")).ExportDiagnostics)
			osH := handlers.NewSystemOSHandler(infrasup.NewClient("/run/domus/supervisor.sock", ""))
			sys.With(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin)).Get("/maintenance/status", osH.GetMaintenanceStatus)
			sys.With(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin)).Post("/maintenance/enable", osH.EnableMaintenance)
			sys.With(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin)).Post("/maintenance/disable", osH.DisableMaintenance)

			if srv.repos != nil {
				metricsH := handlers.NewSystemMetricsHandler(srv.startedAt, srv.repos, srv.wsHub, srv.mqttConnected)
				if provider, ok := srv.bus.(handlers.BusMetricsProvider); ok {
					metricsH.WithBusMetrics(provider)
				}
				sys.With(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin)).Get("/metrics", metricsH.ServeHTTP)
			}

			// Solar position is informational but still belongs to an authenticated API.
			advH := handlers.NewAdvancedFeaturesHandler(srv.energyCtrl, srv.presenceSvc, srv.sunEngine)
			sys.With(domusmw.RequireAuth()).Get("/sun", advH.GetSunPosition)
		})

		// Auth routes
		if srv.authService != nil {
			authH := handlers.NewAuthHandler(srv.authService, cfg.CookieSecure)
			if srv.repos != nil {
				authH.WithSecurity(srv.repos.TwoFactor, srv.repos.BannedIPs)
			}
			familyH := handlers.NewFamilyHandler(srv.authService, cfg.CookieSecure)

			api.Route("/auth", func(authRouter chi.Router) {
				authRouter.With(domusmw.RateLimit(auth.NewRateLimiter(10, time.Minute))).Post("/setup", authH.Setup)
				authRouter.Get("/setup", authH.SetupStatus)
				authRouter.Get("/setup-status", authH.SetupStatus)

				// Invite lookup & registration
				authRouter.With(domusmw.RateLimit(auth.NewRateLimiter(30, time.Minute))).Get("/invite/{token}", familyH.ValidateInvite)

				// Rate-limited auth endpoints
				if srv.rateLimiter != nil {
					authRouter.With(domusmw.RateLimit(srv.rateLimiter)).Post("/register", familyH.RegisterWithInvite)
					authRouter.With(domusmw.RateLimit(srv.rateLimiter)).Post("/login", authH.Login)
					authRouter.With(domusmw.RateLimit(srv.rateLimiter)).Post("/kiosk-login", authH.KioskLogin)
				} else {
					authRouter.Post("/register", familyH.RegisterWithInvite)
					authRouter.Post("/login", authH.Login)
					authRouter.Post("/kiosk-login", authH.KioskLogin)
				}

				// 2FA TOTP authentication
				authRouter.With(domusmw.RequireAuth()).Post("/2fa/setup", authH.Setup2FA)
				authRouter.With(domusmw.RequireAuth()).Post("/2fa/verify", authH.VerifyAndEnable2FA)
				authRouter.With(domusmw.RequireAuth()).Post("/2fa/disable", authH.Disable2FA)

				// Protected auth routes
				authRouter.With(domusmw.RequireAuth()).Post("/logout", authH.Logout)
				authRouter.With(domusmw.RequireAuth()).Get("/me", authH.Me)
			})

			// Security IP management routes (admin-only)
			api.Route("/security", func(secRouter chi.Router) {
				secRouter.Use(domusmw.RequireAuth(), domusmw.RequireRole(user.RoleAdmin))
				secRouter.Get("/banned-ips", authH.ListBannedIPs)
				secRouter.Post("/banned-ips/unban", authH.UnbanIP)
			})

			// Family management routes (authenticated)
			api.Route("/family", func(famRouter chi.Router) {
				famRouter.Use(domusmw.RequireAuth(), domusmw.RequireViewAccess())
				// All authenticated members can view other family members
				famRouter.Get("/members", familyH.ListMembers)

				// Guest profiles management
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Get("/guests", familyH.ListGuests)
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/guests", familyH.CreateGuest)

				// Role modifications and member removal restricted to Admin
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/members/{id}/role", familyH.UpdateMemberRole)
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/members/{id}/permissions", familyH.UpdateMemberPermissions)
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/members/{id}", familyH.RemoveMember)

				// Invites management restricted to Admin
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Get("/invites", familyH.ListInvites)
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/invites", familyH.CreateInvite)
				famRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/invites/{id}", familyH.RevokeInvite)
			})
		}

		// Domain repository routes (Areas, Devices, Entities)
		if srv.repos != nil {
			areaH := handlers.NewAreaHandler(srv.repos.Areas)
			deviceH := handlers.NewDeviceHandler(srv.repos.Devices).
				WithEntities(srv.repos.Entities).
				WithAreas(srv.repos.Areas).
				WithIntegrations(srv.repos.Integrations)
			entityH := handlers.NewEntityHandler(srv.repos.Entities, srv.bus).WithClimateEngine(srv.autoEngine)
			if xiaomiCloudHandler != nil {
				entityH.WithXiaomiCloud(xiaomiCloudHandler)
			}
			brandSvc := appbrand.NewService(srv.repos.Devices, srv.repos.Entities, srv.repos.Integrations, srv.bus, nil)
			if srv.repos.Cipher != nil {
				brandSvc.WithSecretCipher(srv.repos.Cipher)
			}
			// Pairing must survive restart: rebuild command routing from
			// persisted devices/entities (audit C09).
			if _, err := brandSvc.RestorePairedDevices(context.Background()); err != nil {
				slog.Warn("brand: restore paired devices incomplete", "error", err)
			}

			integrationH := handlers.NewIntegrationHandler(srv.repos.Integrations, srv.bus).WithBrandService(brandSvc)

			var webhookH *handlers.WebhookHandler
			if srv.repos.DB != nil {
				webhookSvc := appwebhook.NewService(srv.repos.DB, srv.bus)
				webhookH = handlers.NewWebhookHandler(webhookSvc)
				if srv.repos.OutboundWebhooks != nil {
					outboundDispatcher := appwebhook.NewOutboundDispatcher(srv.repos.OutboundWebhooks, srv.bus, nil)
					outboundDispatcher.Start(context.Background())
					webhookH = webhookH.WithOutbound(outboundDispatcher)
				}
				api.With(domusmw.RateLimit(auth.NewRateLimiter(120, time.Minute))).HandleFunc("/webhooks/{webhook_id}", webhookH.HandleInbound)
			}

			api.Group(func(domainRouter chi.Router) {
				domainRouter.Use(domusmw.RequireAuth(), domusmw.RequireViewAccess(), domusmw.RequireOperatorForWrites())
				if srv.intelligence != nil {
					intelligenceH := handlers.NewIntelligenceHandler(srv.intelligence)
					domainRouter.Route("/intelligence", func(iRouter chi.Router) {
						iRouter.Get("/insights", intelligenceH.ListRecent)
					})
				}

				domainRouter.Route("/integrations", func(intRouter chi.Router) {
					intRouter.Get("/", integrationH.List)
					intRouter.Get("/catalog", integrationH.GetCatalog)
					intRouter.Get("/discovery/devices", integrationH.ListDiscovered)
					intRouter.With(domusmw.RequireSettingsPermission()).Post("/discovery/scan", integrationH.Scan)
					intRouter.With(domusmw.RequireSettingsPermission()).Post("/discovery/pair", integrationH.Pair)
					intRouter.Get("/{id}", integrationH.GetByID)
					intRouter.With(domusmw.RequireSettingsPermission()).Post("/{id}/reconnect", integrationH.Reconnect)
				})

				if srv.pluginRuntime != nil {
					pluginH := handlers.NewPluginRuntimeHandler(srv.pluginRuntime)
					domainRouter.Route("/plugins", func(pluginRouter chi.Router) {
						pluginRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						pluginRouter.Get("/types", pluginH.ListTypes)
						pluginRouter.Get("/instances", pluginH.ListInstances)
						pluginRouter.Post("/instances", pluginH.Create)
						pluginRouter.Put("/instances/{id}/config", pluginH.UpdateConfig)
						pluginRouter.Post("/instances/{id}/enable", pluginH.Enable)
						pluginRouter.Post("/instances/{id}/disable", pluginH.Disable)
						pluginRouter.Post("/instances/{id}/restart", pluginH.Restart)
						pluginRouter.Delete("/instances/{id}", pluginH.Delete)
					})
				}
				cloudH := handlers.NewTuyaCloudHandler(tuyaCloudClient, srv.pluginRuntime)
				if srv.repos != nil && srv.repos.DB != nil && srv.repos.Cipher != nil {
					cloudH.WithStorage(srv.repos.DB, srv.repos.Cipher)
				}
				if srv.tuyaLocalAdapter != nil {
					cloudH.WithLocalAdapter(srv.tuyaLocalAdapter)
				}
				domainRouter.Route("/integrations/tuya-cloud", func(cloudRouter chi.Router) {
					cloudRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					cloudH.RegisterRoutes(cloudRouter)
				})

				domainRouter.Route("/integrations/tuya-oauth", func(oauthRouter chi.Router) {
					oauthRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					if tuyaOAuthHandler != nil {
						tuyaOAuthHandler.RegisterRoutes(oauthRouter)
					} else {
						oauthRouter.Get("/status", func(w http.ResponseWriter, r *http.Request) {
							w.Header().Set("Content-Type", "application/json")
							_, _ = w.Write([]byte(`{"connected":false,"direct_uid_mode":true}`))
						})
					}
				})
				if srv.tuyaLocalAdapter != nil {
					localH := handlers.NewTuyaLocalHandler(srv.tuyaLocalAdapter)
					domainRouter.Route("/integrations/tuya-local", func(localRouter chi.Router) {
						localRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						localH.RegisterRoutes(localRouter)
					})
				}
				if srv.pluginRuntime != nil || srv.broadlinkAdapter != nil {
					broadlinkH := handlers.NewBroadlinkHandler(srv.broadlinkAdapter)
					if srv.pluginRuntime != nil {
						broadlinkH.WithPluginManager(srv.pluginRuntime)
					}
					domainRouter.Route("/integrations/broadlink-local", func(localRouter chi.Router) {
						localRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						broadlinkH.RegisterRoutes(localRouter)
					})
				}
				if imouLifeHandler != nil {
					domainRouter.Route("/integrations/imou-life", func(imouRouter chi.Router) {
						imouRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						imouLifeHandler.RegisterRoutes(imouRouter)
					})
				}
				if xiaomiHomeHandler != nil {
					domainRouter.Route("/integrations/xiaomi-home", func(xiaomiRouter chi.Router) {
						xiaomiRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						xiaomiHomeHandler.RegisterRoutes(xiaomiRouter)
					})
				}
				if xiaomiCloudHandler != nil {
					domainRouter.Route("/integrations/xiaomi-home/cloud", func(cloudRouter chi.Router) {
						cloudRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						xiaomiCloudHandler.RegisterRoutes(cloudRouter)
					})
				}
				if vesyncHandler != nil {
					domainRouter.Route("/integrations/vesync", func(vesyncRouter chi.Router) {
						vesyncRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						vesyncHandler.RegisterRoutes(vesyncRouter)
					})
				}
				if mideaHandler != nil {
					domainRouter.Route("/integrations/midea", func(mideaRouter chi.Router) {
						mideaRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						mideaHandler.RegisterRoutes(mideaRouter)
					})
				}

				if srv.openDisplayAdapter != nil {
					openDisplayH := handlers.NewOpenDisplayHandler(srv.openDisplayAdapter)
					domainRouter.Route("/integrations/opendisplay", func(openRouter chi.Router) {
						openRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						openRouter.Get("/devices", openDisplayH.ListDevices)
						openRouter.Post("/devices/{address}/image", openDisplayH.UploadImage)
						openRouter.Post("/devices/{address}/actions/{action}", openDisplayH.Action)
					})
				}

				domainRouter.Route("/areas", func(areaRouter chi.Router) {
					areaRouter.Get("/", areaH.List)
					if srv.authService != nil {
						areaRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/", areaH.Create)
						areaRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/{id}", areaH.Update)
						areaRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/{id}", areaH.Delete)
					} else {
						areaRouter.Post("/", areaH.Create)
						areaRouter.Put("/{id}", areaH.Update)
						areaRouter.Delete("/{id}", areaH.Delete)
					}
					areaRouter.Get("/{id}", areaH.GetByID)
				})

				domainRouter.Route("/devices", func(devRouter chi.Router) {
					devRouter.Get("/", deviceH.List)
					devRouter.Get("/{id}", deviceH.GetByID)
					if srv.authService != nil {
						devRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/", deviceH.Create)
						devRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/{id}", deviceH.Delete)
						devRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/{id}", deviceH.Update)
						devRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/{id}/area", deviceH.UpdateArea)
					} else {
						devRouter.Post("/", deviceH.Create)
						devRouter.Delete("/{id}", deviceH.Delete)
						devRouter.Put("/{id}", deviceH.Update)
						devRouter.Put("/{id}/area", deviceH.UpdateArea)
					}
				})

				if srv.climateHistory != nil {
					climateHistoryHandler := handlers.NewClimateHistoryHandler(srv.climateHistory, srv.repos.Entities)
					domainRouter.Route("/climate/history", func(climateRouter chi.Router) {
						climateRouter.Get("/settings", climateHistoryHandler.GetSettings)
						climateRouter.With(domusmw.RequireSettingsPermission()).Put("/settings", climateHistoryHandler.UpdateSettings)
						climateRouter.Get("/history", climateHistoryHandler.GetHistory)
						climateRouter.Get("/summary", climateHistoryHandler.GetSummary)
						climateRouter.Get("/export.csv", climateHistoryHandler.ExportCSV)
					})
				}

				domainRouter.Route("/entities", func(entRouter chi.Router) {
					entRouter.Get("/", entityH.List)
					entRouter.Get("/{id}", entityH.GetByID)
					if srv.authService != nil {
						entRouter.With(domusmw.RequireDeviceControl()).Post("/{id}/command", entityH.Command)
						entRouter.With(domusmw.RequireDeviceControl()).Post("/{id}/climate-profile", entityH.ApplyClimateProfile)
					} else {
						entRouter.Post("/{id}/command", entityH.Command)
						entRouter.Post("/{id}/climate-profile", entityH.ApplyClimateProfile)
					}
					if srv.repos.History != nil {
						var rollupSvc *apphist.RollupService
						if srv.repos.Statistics != nil {
							rollupSvc = apphist.NewRollupService(srv.repos.History, srv.repos.Statistics, srv.repos.Entities)
							go rollupSvc.Start(context.Background(), 1*time.Hour)
						}
						histH := handlers.NewHistoryHandler(srv.repos.History, srv.repos.Entities)
						if srv.repos.Statistics != nil {
							histH.WithStatistics(srv.repos.Statistics, rollupSvc)
						}
						entRouter.Get("/{id}/history", histH.GetEntityHistory)

						domainRouter.Route("/history", func(hRouter chi.Router) {
							hRouter.Get("/statistics", histH.GetStatistics)
							if srv.authService != nil {
								hRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/statistics/rollup", histH.TriggerRollup)
							} else {
								hRouter.Post("/statistics/rollup", histH.TriggerRollup)
							}
						})
					}
				})

				// Mobile & ecosystem services endpoint (/api/v1/services/{domain}/{service})
				if srv.authService != nil {
					domainRouter.With(domusmw.RequireDeviceControl()).Post("/services/{domain}/{service}", entityH.CallService)
				} else {
					domainRouter.Post("/services/{domain}/{service}", entityH.CallService)
				}

				autoH := handlers.NewAutomationHandler(srv.repos.Automations, srv.autoEngine).WithEntities(srv.repos.Entities).WithSunEngine(srv.sunEngine)
				domainRouter.Route("/automations", func(autoRouter chi.Router) {
					autoRouter.Use(domusmw.RequireAutomationManagement())
					autoRouter.Get("/", autoH.List)
					autoRouter.Get("/blueprints", autoH.ListBlueprints)
					if srv.authService != nil {
						autoRouter.With(domusmw.RequireAutomationManagement(), domusmw.RequireUnrestrictedDeviceControl()).Post("/blueprints/{id}/instantiate", autoH.InstantiateBlueprint)
						autoRouter.With(domusmw.RequireAutomationManagement(), domusmw.RequireUnrestrictedDeviceControl()).Post("/", autoH.Create)
						autoRouter.Get("/{id}", autoH.Get)
						autoRouter.With(domusmw.RequireAutomationManagement(), domusmw.RequireUnrestrictedDeviceControl()).Put("/{id}", autoH.Update)
						autoRouter.With(domusmw.RequireAutomationManagement()).Delete("/{id}", autoH.Delete)
						autoRouter.With(domusmw.RequireAutomationManagement(), domusmw.RequireUnrestrictedDeviceControl()).Post("/{id}/trigger", autoH.Trigger)
						autoRouter.Post("/{id}/dry-run", autoH.DryRun)
						autoRouter.Post("/{id}/simulate", autoH.Simulate)
					} else {
						autoRouter.Post("/blueprints/{id}/instantiate", autoH.InstantiateBlueprint)
						autoRouter.Post("/", autoH.Create)
						autoRouter.Get("/{id}", autoH.Get)
						autoRouter.Put("/{id}", autoH.Update)
						autoRouter.Delete("/{id}", autoH.Delete)
						autoRouter.Post("/{id}/trigger", autoH.Trigger)
						autoRouter.Post("/{id}/dry-run", autoH.DryRun)
					}
					autoRouter.Get("/{id}/runs", autoH.ListRuns)
				})

				sceneH := handlers.NewSceneHandler(srv.repos.Scenes, srv.sceneService)
				domainRouter.Route("/scenes", func(sceneRouter chi.Router) {
					sceneRouter.Get("/", sceneH.List)
					if srv.authService != nil {
						sceneRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/", sceneH.Create)
						sceneRouter.Get("/{id}", sceneH.Get)
						sceneRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/{id}", sceneH.Update)
						sceneRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/{id}", sceneH.Delete)
						sceneRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/{id}/apply", sceneH.Apply)
					} else {
						sceneRouter.Post("/", sceneH.Create)
						sceneRouter.Get("/{id}", sceneH.Get)
						sceneRouter.Put("/{id}", sceneH.Update)
						sceneRouter.Delete("/{id}", sceneH.Delete)
						sceneRouter.Post("/{id}/apply", sceneH.Apply)
					}
				})

				// Floors and multi-level floor plan markers
				if srv.repos.Floors != nil {
					floorH := handlers.NewFloorplanHandler(srv.repos.Floors)
					domainRouter.Route("/floors", func(flRouter chi.Router) {
						flRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						flRouter.Get("/", floorH.List)
						flRouter.Post("/", floorH.Create)
						flRouter.Get("/{id}", floorH.GetByID)
						flRouter.Put("/{id}", floorH.Update)
						flRouter.Delete("/{id}", floorH.Delete)
						flRouter.Get("/{id}/markers", floorH.ListMarkers)
						flRouter.Put("/{id}/markers", floorH.SaveMarker)
						flRouter.Delete("/{id}/markers/{markerId}", floorH.DeleteMarker)
					})
				}

				// Chores & Reminders
				if srv.repos.Chores != nil {
					choreService := appchore.NewService(srv.repos.Chores, srv.bus).WithFamilyMembers(srv.repos.Users)
					choreH := handlers.NewChoreHandler(srv.repos.Chores, choreService)
					domainRouter.Route("/chores", func(chRouter chi.Router) {
						chRouter.Get("/", choreH.List)
						chRouter.Get("/summary", choreH.Summary)
						chRouter.Post("/", choreH.Create)
						chRouter.Get("/calendar.ics", choreH.ExportICal)
						chRouter.Post("/sync/google", choreH.SyncGoogleCalendar)
						chRouter.Get("/{id}", choreH.GetByID)
						chRouter.Put("/{id}", choreH.Update)
						chRouter.Delete("/{id}", choreH.Delete)
						chRouter.Post("/{id}/complete", choreH.Complete)
						chRouter.Post("/{id}/reopen", choreH.Reopen)
						chRouter.With(domusmw.RequireSettingsPermission()).Post("/{id}/rotate", choreH.Rotate)
					})
				}

				// Advanced Features: Energy Load Shedding & Multi-tier Presence
				advH := handlers.NewAdvancedFeaturesHandler(srv.energyCtrl, srv.presenceSvc, srv.sunEngine).
					WithCommuteTracker(srv.commuteTracker).
					WithOCPPController(srv.ocppController).
					WithOCPPCentralSystem(srv.ocppCentral).
					WithMatterAdapter(srv.matterAdapter).
					WithEntityRepository(srv.repos.Entities).
					WithWallboxRepository(srv.repos.Wallbox).
					WithVacationSimulator(srv.vacationSim).
					WithVacationRepository(srv.repos.Vacation).
					WithCommuteRepository(srv.repos.Commute).
					WithTariffOptimizer(energy.NewTariffOptimizer(energy.MarketPUN, srv.bus)).
					WithTariffScheduleStore(srv.repos.EnergyTariffs)
				domainRouter.Route("/energy", func(eRouter chi.Router) {
					eRouter.Get("/load-shedding", advH.GetLoadSheddingStatus)
					eRouter.Get("/flow", advH.GetEnergyFlow)
					eRouter.Get("/tariffs", advH.GetTariffs)
					eRouter.Get("/dynamic-tariffs", advH.GetDynamicTariffs)
					eRouter.With(domusmw.RequireSettingsPermission()).Post("/tariffs/import", advH.ImportTariffSchedule)
					eRouter.With(domusmw.RequireSettingsPermission()).Put("/flexible-loads", advH.UpdateFlexibleLoad)
					eRouter.Post("/evaluate-tariffs", advH.EvaluateTariffs)
					eRouter.Get("/bess/schedule", advH.GetBESSSchedule)
					eRouter.Post("/bess/optimize", advH.OptimizeBESS)
					eRouter.With(domusmw.RequireSettingsPermission()).Put("/bess/config", advH.UpdateBESSConfig)
					eRouter.Get("/wallbox", advH.GetWallboxStatus)
					eRouter.Get("/wallbox/ocpp", advH.GetOCPPStatus)
					eRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/wallbox/mode", advH.SetWallboxMode)
					eRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/wallbox/modulate", advH.CalculateOptimalWallboxCurrent)
					if srv.authService != nil {
						eRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/load-shedding", advH.UpdateLoadShedding)
					} else {
						eRouter.Put("/load-shedding", advH.UpdateLoadShedding)
					}
					if srv.repos.UtilityMeters != nil {
						umH := handlers.NewUtilityMeterHandler(srv.repos.UtilityMeters, srv.repos.Entities).WithReadings(srv.repos.UtilityMeterReadings)
						eRouter.Get("/utility-meters", umH.List)
						eRouter.With(domusmw.RequireSettingsPermission()).Post("/utility-meters", umH.Create)
						eRouter.Get("/utility-meters/{id}", umH.Get)
						eRouter.Get("/utility-meters/{id}/readings", umH.ListReadings)
						eRouter.With(domusmw.RequireSettingsPermission()).Post("/utility-meters/{id}/readings", umH.RecordReading)
						eRouter.With(domusmw.RequireSettingsPermission()).Put("/utility-meters/{id}", umH.Update)
						eRouter.With(domusmw.RequireSettingsPermission()).Delete("/utility-meters/{id}", umH.Delete)
						eRouter.Get("/multi-utility-summary", umH.Summary)
					}
				})

				// Spatial Zones and Tracked Persons (Multi-Zone & Bayesian Presence)
				var zoneH *handlers.ZoneHandler
				if srv.repos.Zones != nil {
					zoneSvc := appzone.NewService(srv.repos.Zones, srv.bus)
					zoneH = handlers.NewZoneHandler(zoneSvc, srv.repos.Zones)
					domainRouter.Route("/zones", func(zRouter chi.Router) {
						zRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						zRouter.Get("/", zoneH.ListZones)
						zRouter.Post("/", zoneH.CreateZone)
						zRouter.Get("/{id}", zoneH.GetZone)
						zRouter.Put("/{id}", zoneH.UpdateZone)
						zRouter.Delete("/{id}", zoneH.DeleteZone)
					})
					domainRouter.Route("/persons", func(pRouter chi.Router) {
						pRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						pRouter.Get("/", zoneH.ListPersons)
						pRouter.Post("/", zoneH.CreatePerson)
						pRouter.Get("/{id}", zoneH.GetPerson)
						pRouter.Put("/{id}", zoneH.UpdatePerson)
						pRouter.Delete("/{id}", zoneH.DeletePerson)
						pRouter.Post("/{id}/location", zoneH.UpdatePersonLocation)
					})
				}

				// Template Entities (Expressions, Formula Evaluator & Virtual Sensors)
				if srv.repos.Templates != nil {
					teSvc := appte.NewService(srv.repos.Templates, srv.repos.Entities, srv.bus)
					_ = teSvc.Start(context.Background())
					teH := handlers.NewTemplateEntityHandler(teSvc, srv.repos.Templates)
					domainRouter.Route("/template-entities", func(teRouter chi.Router) {
						teRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						teRouter.Get("/", teH.List)
						teRouter.Post("/", teH.Create)
						teRouter.Post("/preview", teH.Preview)
						teRouter.Get("/{id}", teH.Get)
						teRouter.Put("/{id}", teH.Update)
						teRouter.Delete("/{id}", teH.Delete)
					})
				}

				domainRouter.Route("/presence", func(pRouter chi.Router) {
					pRouter.Post("/gps", advH.UpdateGPS)
					pRouter.Post("/room", advH.UpdateRoomPresence)
					pRouter.Get("/status", advH.GetPresenceStatus)
					pRouter.Get("/vacation", advH.GetVacationMode)
					pRouter.With(domusmw.RequireAutomationManagement()).Get("/vacation/actions", advH.ListVacationActions)
					pRouter.With(domusmw.RequireAutomationManagement(), domusmw.RequireUnrestrictedDeviceControl()).Post("/vacation", advH.SetVacationMode)
					pRouter.With(domusmw.RequireAutomationManagement(), domusmw.RequireUnrestrictedDeviceControl()).Post("/vacation/actions", advH.RegisterVacationAction)
					pRouter.With(domusmw.RequireAutomationManagement()).Delete("/vacation/actions/{id}", advH.DeleteVacationAction)
					pRouter.Post("/commute", advH.UpdateCommuteLocation)
					pRouter.Get("/commute/{userId}", advH.GetCommuteStatus)
					if zoneH != nil {
						pRouter.Get("/persons", zoneH.ListPersons)
					}
				})

				// Hardware Modern Standards & Commissioning
				domainRouter.Route("/hardware", func(hwRouter chi.Router) {
					hwRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					hwRouter.Get("/homekit", advH.GetHomeKitPairing)
					hwRouter.Post("/matter/commission", advH.CommissionMatter)
				})

				// Custom Widget Dashboards & Kiosk Mode
				if srv.repos.Dashboards != nil {
					dashService := appdash.NewService(srv.repos.Dashboards).WithSecretKey(srv.shareSecretKey)
					dashH := handlers.NewDashboardHandler(dashService)
					domainRouter.Route("/dashboards", func(dRouter chi.Router) {
						dRouter.Get("/", dashH.List)
						dRouter.Get("/{id}", dashH.Get)
						dRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/", dashH.Create)
						dRouter.With(domusmw.RequireRole(user.RoleAdmin)).Put("/{id}", dashH.Update)
						dRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/{id}", dashH.Delete)
						dRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/default", dashH.SetDefault)
						dRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/share", dashH.Share)
						dRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/share/revoke", dashH.RevokeShare)
					})
					api.Get("/dashboards/shared/{token}", dashH.GetShared)
				}

				// User Virtual Helpers
				if srv.repos.Helpers != nil {
					helperService := apphelper.NewService(srv.repos.Helpers, srv.bus)
					helperH := handlers.NewHelperHandler(helperService)
					domainRouter.Route("/helpers", func(hRouter chi.Router) {
						hRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						hRouter.Get("/", helperH.List)
						hRouter.Post("/", helperH.Create)
						hRouter.Post("/import", helperH.Import)
						hRouter.Get("/{id}", helperH.Get)
						hRouter.Put("/{id}", helperH.Update)
						hRouter.Delete("/{id}", helperH.Delete)
						hRouter.Post("/{id}/action", helperH.Action)
					})
				}

				// Ecosystem routes: Cameras, Tags, Notifications, Schedules/Calendar, Media, Weather/Solar, Mesh, OTA, Store
				var camRepo appcamera.Repository = appcamera.NewMemoryRepository()
				if srv.repos.Cameras != nil {
					camRepo = srv.repos.Cameras
				}
				camSvc := appcamera.NewService(camRepo, srv.bus)

				var tagRepo apptag.Repository = apptag.NewMemoryRepository()
				if srv.repos.Tags != nil {
					tagRepo = srv.repos.Tags
				}
				tagSvc := apptag.NewService(tagRepo, srv.bus)

				notifMgr := appnotif.NewManager(srv.bus)

				var calRepo appcal.Repository = appcal.NewMemoryRepository()
				if srv.repos.Calendar != nil {
					calRepo = srv.repos.Calendar
				}
				calSvc := appcal.NewService(calRepo, srv.bus)

				var mediaRepo appmedia.Repository = appmedia.NewMemoryRepository()
				if srv.repos.Media != nil {
					mediaRepo = srv.repos.Media
					if err := srv.repos.Media.RemoveLegacyDemoPlayers(context.Background()); err != nil {
						slog.Warn("failed to remove legacy demo media players", "error", err)
					}
				}
				mediaSvc := appmedia.NewService(mediaRepo, srv.bus, mediadvr.NewDrivers()...)

				var weatherCli appweather.ForecastProvider
				if srv.pluginRuntime != nil {
					if adapter, err := srv.pluginRuntime.Prepare(context.Background(), "weather_openmeteo", "weather_forecast", json.RawMessage(`{}`)); err != nil {
						slog.Warn("Open-Meteo provider plugin unavailable; using application fallback client", "error", err)
					} else if provider, ok := adapter.(appweather.ForecastProvider); ok {
						weatherCli = provider
					}
				}
				if weatherCli == nil {
					weatherCli = appweather.NewClient()
				}
				meshSvc := appmesh.NewService(srv.repos.Devices)

				var otaRepo appota.Repository = appota.NewMemoryRepository()
				if srv.repos.OTA != nil {
					otaRepo = srv.repos.OTA
				}
				otaSvc := appota.NewService(otaRepo, srv.bus)

				var storeRepo appstore.Repository = appstore.NewMemoryRepository()
				if srv.repos.Store != nil {
					_ = srv.repos.Store.SeedDefaultPackages(context.Background())
					storeRepo = srv.repos.Store
				}
				storeSvc := appstore.NewService(storeRepo)

				var marketplaceH *handlers.MarketplaceHandler
				if srv.repos.DB != nil {
					marketplaceSvc, marketplaceErr := appmarketplace.NewService(
						sqlite.NewMarketplaceRepository(srv.repos.DB),
						appmarketplace.ConfigFromEnv(),
					)
					if marketplaceErr != nil {
						slog.Error("plugin marketplace disabled: invalid configuration", "error", marketplaceErr)
					} else {
						marketplaceH = handlers.NewMarketplaceHandler(marketplaceSvc)
					}
				}

				assistantSvc := appassistant.NewService(appassistant.Config{Enabled: true}, srv.bus, srv.repos.Entities)
				if rawSatellites := strings.TrimSpace(os.Getenv("DOMUS_VOICE_SATELLITES_JSON")); rawSatellites != "" {
					if err := assistantSvc.ConfigureSatellitesJSON(rawSatellites); err != nil {
						slog.Error("invalid DOMUS_VOICE_SATELLITES_JSON; additional voice satellites were not registered", "error", err)
					}
				}
				voicePipeline := appassistant.NewVoicePipeline(appassistant.VoicePipelineConfig{
					// Native Wyoming TCP is preferred; HTTP endpoints remain an optional adapter fallback.
					WhisperAddress:  strings.TrimSpace(os.Getenv("DOMUS_WHISPER_ADDR")),
					PiperAddress:    strings.TrimSpace(os.Getenv("DOMUS_PIPER_ADDR")),
					WhisperEndpoint: strings.TrimSpace(os.Getenv("DOMUS_WHISPER_ENDPOINT")),
					PiperEndpoint:   strings.TrimSpace(os.Getenv("DOMUS_PIPER_ENDPOINT")),
					Language:        strings.TrimSpace(os.Getenv("DOMUS_VOICE_LANGUAGE")),
					VoiceModel:      strings.TrimSpace(os.Getenv("DOMUS_VOICE_MODEL")),
				}, assistantSvc)

				// HA base (heartbeat/lease/fencing) is opt-in via env; without
				// peer+token+lease it stays disabled and fail-closed. VIP and
				// WAL replication are not implemented and not claimed.
				failoverSvc := srv.failoverSvc

				ecoH := handlers.NewEcosystemHandler(camSvc, tagSvc, notifMgr, calSvc, mediaSvc, weatherCli, meshSvc, otaSvc, storeSvc).
					WithFailover(failoverSvc).
					WithOTBRClient(appmesh.NewOTBRClient(strings.TrimSpace(os.Getenv("DOMUS_OTBR_URL")))).
					WithLocalNVR(appcamera.NewLocalNVR(camSvc, srv.bus).WithRepository(srv.repos.NVR)).
					WithBackupRepository(srv.repos.Backup).
					WithSolarSystemConfig(srv.homeLatitude, srv.homeLongitude, configuredSolarCapacityKW()).
					WithBackupService(appbackup.NewService(), srv.backupScheduler).
					WithVoicePipeline(voicePipeline).
					WithBus(srv.bus)

				domainRouter.Route("/intercom", func(iRouter chi.Router) {
					iRouter.Use(domusmw.RequireCameraView())
					iRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/ring", ecoH.RingIntercomDoorbell)
					iRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/unlock", ecoH.UnlockIntercomGate)
					iRouter.Post("/{id}/audio", ecoH.NegotiateIntercomAudio)
				})

				domainRouter.Route("/cameras", func(cRouter chi.Router) {
					cRouter.Use(domusmw.RequireCameraView())
					cRouter.Get("/", ecoH.ListCameras)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/", ecoH.CreateCamera)
					cRouter.Get("/nvr/status", ecoH.GetNVRStatus)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/nvr/start", ecoH.StartNVRIngestion)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/nvr/stop", ecoH.StopNVRIngestion)
					cRouter.Get("/faces", ecoH.ListFamilyFaces)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/faces", ecoH.RegisterFamilyFace)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/faces/{id}", ecoH.DeleteFamilyFace)
					cRouter.Get("/plates", ecoH.ListAuthorizedPlates)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/plates", ecoH.RegisterAuthorizedPlate)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Delete("/plates/{plate}", ecoH.DeleteAuthorizedPlate)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/webrtc", ecoH.NegotiateWebRTC)
					cRouter.Get("/{id}/zones", ecoH.GetCameraZones)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/zones", ecoH.AddCameraZone)
					cRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/{id}/detect", ecoH.ProcessAIDetection)
					cRouter.Get("/events", ecoH.ListCameraEvents)
					cRouter.Get("/events/{id}/clip", ecoH.GetEventClip)
				})

				domainRouter.With(domusmw.RequireCameraView()).Get("/nvr/status", ecoH.GetNVRStatus)

				domainRouter.Route("/tags", func(tRouter chi.Router) {
					tRouter.Get("/", ecoH.ListTags)
					tRouter.Get("/{id}", ecoH.GetTag)
					tRouter.With(domusmw.RequireSettingsPermission()).Post("/", ecoH.CreateTag)
					tRouter.With(domusmw.RequireSettingsPermission()).Put("/{id}", ecoH.UpdateTag)
					tRouter.With(domusmw.RequireSettingsPermission()).Delete("/{id}", ecoH.DeleteTag)
					tRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/{id}/scan", ecoH.ScanTag)
				})

				domainRouter.Route("/notifications/actionable", func(nRouter chi.Router) {
					nRouter.Get("/", ecoH.ListActionableNotifications)
					nRouter.With(domusmw.RequireSettingsPermission()).Post("/", ecoH.CreateActionableNotification)
					nRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/actions/{action_id}", ecoH.HandleNotificationAction)
				})
				domainRouter.Get("/notifications", ecoH.ListActionableNotifications)

				if srv.repos.PushTokens != nil || srv.webPushService != nil {
					var pushH *handlers.PushHandler
					if srv.repos.PushTokens != nil {
						pushSvc := appnotif.NewPushService(srv.repos.PushTokens, nil, srv.bus, nil)
						pushH = handlers.NewPushHandler(pushSvc)
					}
					var webPushH *handlers.WebPushHandler
					if srv.webPushService != nil {
						webPushH = handlers.NewWebPushHandler(srv.webPushService)
					}
					domainRouter.Route("/notifications/push", func(pRouter chi.Router) {
						if pushH != nil {
							pRouter.Post("/tokens", pushH.RegisterToken)
							pRouter.Delete("/tokens", pushH.RevokeToken)
							pRouter.Get("/tokens", pushH.ListTokens)
							pRouter.With(domusmw.RequireSettingsPermission()).Post("/send", pushH.Send)
						}
						if webPushH != nil {
							pRouter.Get("/vapid-public-key", webPushH.PublicKey)
							pRouter.Post("/subscriptions", webPushH.RegisterSubscription)
							pRouter.Delete("/subscriptions", webPushH.DeleteSubscription)
							pRouter.Get("/preferences", webPushH.GetPreferences)
							pRouter.Get("/diagnostics", webPushH.Diagnostics)
							pRouter.Put("/preferences", webPushH.SavePreferences)
							pRouter.Post("/test", webPushH.SendTest)
						}
					})
				}

				domainRouter.Route("/schedules", func(sRouter chi.Router) {
					sRouter.Get("/", ecoH.ListSchedules)
					sRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/", ecoH.CreateSchedule)
					sRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Put("/{id}", ecoH.UpdateSchedule)
					sRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Delete("/{id}", ecoH.DeleteSchedule)
				})

				if srv.repos.WeeklySchedules != nil {
					weeklySvc := appschedule.NewMatrixService(srv.repos.WeeklySchedules, srv.bus, nil)
					weeklyH := handlers.NewWeeklyScheduleHandler(weeklySvc)
					domainRouter.Route("/schedules/weekly", func(wRouter chi.Router) {
						wRouter.Get("/", weeklyH.List)
						wRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/", weeklyH.Create)
						wRouter.Get("/{id}", weeklyH.Get)
						wRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Put("/{id}", weeklyH.Update)
						wRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Delete("/{id}", weeklyH.Delete)
						wRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/evaluate", weeklyH.Evaluate)
					})
				}

				if srv.repos.Scripts != nil {
					scriptSvc := appscript.NewService(srv.repos.Scripts, srv.bus)
					scriptH := handlers.NewScriptHandler(scriptSvc)
					domainRouter.Route("/scripts", func(scRouter chi.Router) {
						scRouter.Use(domusmw.RequireRole(user.RoleAdmin))
						scRouter.Get("/", scriptH.List)
						scRouter.Post("/", scriptH.Create)
						scRouter.Get("/{id}", scriptH.Get)
						scRouter.Put("/{id}", scriptH.Update)
						scRouter.Delete("/{id}", scriptH.Delete)
						scRouter.Post("/{id}/execute", scriptH.Execute)
					})
				}

				if srv.repos.Logbook != nil {
					logbookSvc := applogbook.NewService(srv.repos.Logbook, srv.repos.Entities, srv.bus)
					_ = logbookSvc.Start(context.Background())
					logbookH := handlers.NewLogbookHandler(logbookSvc)
					domainRouter.Route("/logbook", func(lRouter chi.Router) {
						lRouter.Get("/", logbookH.Query)
					})
				}

				if srv.repos.ClimateCompensations != nil {
					climateSvc, err := appclimate.NewService(srv.repos.ClimateCompensations, srv.bus, nil)
					if err == nil {
						climateH := handlers.NewClimateCompensatorHandler(climateSvc)
						domainRouter.Route("/climate/compensations", func(cRouter chi.Router) {
							cRouter.Get("/", climateH.List)
							cRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/", climateH.Create)
							cRouter.Get("/{id}", climateH.Get)
							cRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Put("/{id}", climateH.Update)
							cRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Delete("/{id}", climateH.Delete)
						})
					}
				}

				if srv.repos.PredictiveClimate != nil {
					predSvc := appclimate.NewPredictiveService(srv.repos.PredictiveClimate, srv.repos.Entities, weatherCli, srv.bus, nil)
					srv.predictiveClimate = predSvc
					predH := handlers.NewPredictiveClimateHandler(predSvc)
					domainRouter.Route("/climate/predictive", func(pRouter chi.Router) {
						predH.RegisterRoutes(pRouter)
					})
				}

				domainRouter.Route("/calendar", func(calRouter chi.Router) {
					calRouter.Get("/events", ecoH.ListCalendarEvents)
					calRouter.Post("/import", ecoH.ImportICal)
				})

				domainRouter.Route("/media", func(mRouter chi.Router) {
					mRouter.Get("/players", ecoH.ListMediaPlayers)
					mRouter.Get("/bluetooth", ecoH.GetBluetoothStatus)
					mRouter.With(domusmw.RequireSettingsPermission()).Post("/bluetooth/power", ecoH.SetBluetoothPower)
					mRouter.With(domusmw.RequireSettingsPermission()).Post("/bluetooth/discoverable", ecoH.SetBluetoothDiscoverable)
					mRouter.With(domusmw.RequireSettingsPermission()).Post("/pair-bluetooth", ecoH.PairBluetooth)
					mRouter.With(domusmw.RequireSettingsPermission()).Post("/discover", ecoH.DiscoverMediaPlayers)
					mRouter.With(domusmw.RequireSettingsPermission()).Post("/pair-airplay", ecoH.PairAirPlay)
					mRouter.With(domusmw.RequireSettingsPermission()).Post("/players", ecoH.CreateMediaPlayer)
					mRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/players/{id}/play", ecoH.PlayMedia)
					mRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/players/{id}/volume", ecoH.SetPlayerVolume)
					mRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/players/{id}/state", ecoH.SetPlayerState)
					mRouter.With(domusmw.RequireSettingsPermission()).Delete("/players/{id}", ecoH.DeleteMediaPlayer)
					mRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/broadcast", ecoH.BroadcastAnnouncement)
				})

				domainRouter.Route("/weather", func(wRouter chi.Router) {
					wRouter.Get("/forecast", ecoH.GetWeatherForecast)
					wRouter.Get("/solar-forecast", ecoH.GetSolarForecast)
				})

				domainRouter.Route("/mesh", func(meshRouter chi.Router) {
					meshRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					meshRouter.Get("/topology", ecoH.GetMeshTopology)
					meshRouter.Get("/thread/topology", ecoH.GetThreadTopology)
				})

				domainRouter.Route("/system/remote-access", func(raRouter chi.Router) {
					raRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					raRouter.Get("/wireguard/server", ecoH.GetWireGuardServer)
					raRouter.Get("/wireguard/peers", ecoH.ListWireGuardPeers)
					raRouter.Post("/wireguard/peers", ecoH.EnrollWireGuardPeer)
					raRouter.Delete("/wireguard/peers/{id}", ecoH.RemoveWireGuardPeer)
					raRouter.Get("/tailscale", ecoH.GetTailscaleStatus)
					raRouter.Post("/tailscale/connect", ecoH.ConnectTailscale)
				})

				domainRouter.Route("/system/backup/remote", func(bkRouter chi.Router) {
					bkRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					bkRouter.Get("/config", ecoH.GetRemoteBackupConfig)
					bkRouter.Put("/config", ecoH.UpdateRemoteBackupConfig)
					bkRouter.Post("/config", ecoH.UpdateRemoteBackupConfig)
					bkRouter.Post("/sync", ecoH.TriggerRemoteBackupSync)
					bkRouter.Get("/records", ecoH.ListRemoteBackupRecords)
				})

				domainRouter.Route("/voice", func(vRouter chi.Router) {
					vRouter.With(domusmw.RequireUnrestrictedDeviceControl()).Post("/process", ecoH.ProcessVoiceSpeech)
				})

				domainRouter.Route("/ota", func(otaRouter chi.Router) {
					otaRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					otaRouter.Get("/devices", ecoH.ListOTADevices)
					otaRouter.Post("/devices/{id}/upgrade", ecoH.TriggerOTAUpgrade)
					otaRouter.Get("/flasher/catalog", ecoH.ListFlasherFirmwares)
					otaRouter.Get("/flasher/{id}/manifest", ecoH.GetFlasherManifest)
					otaRouter.Post("/flasher/provision", ecoH.GenerateFlasherProvision)
				})

				// Peer heartbeats use a dedicated shared secret rather than a browser
				// admin session. The handler fails closed if the secret is unset.
				api.Post("/system/failover/heartbeat", ecoH.ReceiveHeartbeat)
				api.Post("/system/failover/vote", ecoH.FailoverVote)
				api.Post("/system/failover/append", ecoH.FailoverAppend)
				api.Post("/system/failover/snapshot", ecoH.FailoverSnapshot)
				domainRouter.Route("/system/failover", func(foRouter chi.Router) {
					foRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					foRouter.Get("/status", ecoH.GetFailoverStatus)
					foRouter.Post("/promote", ecoH.PromoteNode)
				})

				domainRouter.Route("/store", func(stRouter chi.Router) {
					stRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					stRouter.Get("/packages", ecoH.ListStorePackages)
					stRouter.Post("/packages/{id}/install", ecoH.InstallStorePackage)
					stRouter.Post("/packages/{id}/uninstall", ecoH.UninstallStorePackage)
					stRouter.Post("/community/submit", ecoH.SubmitCommunityPackage)
					stRouter.Post("/community/{id}/approve", ecoH.ApproveCommunityPackage)
					stRouter.Post("/community/{id}/reject", ecoH.RejectCommunityPackage)
					if marketplaceH != nil {
						stRouter.Get("/repositories", marketplaceH.ListRepositories)
						stRouter.Post("/repositories", marketplaceH.AddRepository)
						stRouter.Delete("/repositories/{id}", marketplaceH.RemoveRepository)
						stRouter.Post("/repositories/{id}/sync", marketplaceH.SyncRepository)
						stRouter.Get("/catalog/packages", marketplaceH.ListPackages)
						stRouter.Post("/catalog/packages/{id}/install", marketplaceH.InstallPackage)
						stRouter.Post("/catalog/packages/{id}/uninstall", marketplaceH.UninstallPackage)
					}
				})

				// Shared Shopping List routes
				var shopRepo appshop.Repository = appshop.NewMemoryRepository()
				if srv.repos.Shopping != nil {
					shopRepo = srv.repos.Shopping
				}
				shopSvc := appshop.NewService(shopRepo, srv.bus)
				shopH := handlers.NewShoppingHandler(shopSvc)
				domainRouter.Route("/shopping", func(shRouter chi.Router) {
					shRouter.Get("/", shopH.List)
					shRouter.Get("/{id}", shopH.Get)
					shRouter.Post("/", shopH.Create)
					shRouter.Post("/import", shopH.Import)
					shRouter.Put("/{id}", shopH.Update)
					shRouter.Post("/{id}/toggle", shopH.Toggle)
					shRouter.Delete("/{id}", shopH.Delete)
					shRouter.Post("/clear-completed", shopH.ClearCompleted)
				})

				// Household Finance, Expenses & Budgets
				if srv.repos.Finance != nil {
					financeSvc := appfinance.NewService(srv.repos.Finance, srv.bus)
					financeH := handlers.NewFinanceHandler(financeSvc)
					domainRouter.Route("/finance", func(finRouter chi.Router) {
						finRouter.Get("/expenses", financeH.List)
						finRouter.Post("/expenses", financeH.Create)
						finRouter.Post("/expenses/import", financeH.Import)
						finRouter.Get("/expenses/{id}", financeH.GetByID)
						finRouter.Put("/expenses/{id}", financeH.Update)
						finRouter.Delete("/expenses/{id}", financeH.Delete)
						finRouter.Get("/summary", financeH.GetSummary)
						finRouter.Get("/budgets", financeH.ListBudgets)
						finRouter.Post("/budgets", financeH.SetBudget)
						finRouter.Delete("/budgets/{id}", financeH.DeleteBudget)
						finRouter.Get("/insights", financeH.GetInsights)
					})
				}

				// Household Food Inventory, Recipes, Meal Planning & Receipt OCR
				if srv.repos.Pantry != nil {
					var finRecorder apppantry.FinanceRecorder
					if srv.repos.Finance != nil {
						finRecorder = appfinance.NewService(srv.repos.Finance, srv.bus)
					}
					var shopAdder apppantry.ShoppingListAdder
					if srv.repos.Shopping != nil {
						shopSvc := appshop.NewService(srv.repos.Shopping, srv.bus)
						shopAdder = &shoppingPantryAdapter{svc: shopSvc}
					}
					pantrySvc := apppantry.NewService(srv.repos.Pantry, srv.bus, finRecorder, shopAdder, nil)
					pantryH := handlers.NewPantryHandler(pantrySvc)
					pantryH.RegisterRoutes(domainRouter)
				}

				if srv.repos.Medicines != nil {
					medSvc := appmed.NewService(srv.repos.Medicines, srv.bus)
					medH := handlers.NewMedicineHandler(medSvc).WithTherapies(srv.repos.MedicineTherapies, srv.repos.Users)
					medH.RegisterRoutes(domainRouter)
				}

				// Security Alarm Control Panel & Zigbee Direct Binding & Inbound Webhooks
				if srv.repos.DB != nil {
					alarmSvc := appalarm.NewService(srv.repos.DB, srv.bus, &appalarm.BusSirenController{Bus: srv.bus}).
						WithPINHasher(crypto.NewArgon2Hasher(crypto.DefaultArgon2Params()))
					alarmH := handlers.NewAlarmHandler(alarmSvc)
					alarmH.RegisterRoutes(domainRouter)

					bindingSvc := appmesh.NewBindingService(srv.repos.DB)
					bindingH := handlers.NewBindingHandler(bindingSvc)
					bindingH.RegisterRoutes(domainRouter)

					if webhookH != nil {
						domainRouter.Route("/webhook-configs", func(whRouter chi.Router) {
							whRouter.Use(domusmw.RequireRole(user.RoleAdmin))
							whRouter.Get("/", webhookH.ListWebhooks)
							whRouter.Post("/", webhookH.CreateWebhook)
							whRouter.Delete("/{id}", webhookH.DeleteWebhook)
							whRouter.Get("/outbound", webhookH.ListOutbound)
							whRouter.Post("/outbound", webhookH.CreateOutbound)
							whRouter.Delete("/outbound/{id}", webhookH.DeleteOutbound)
							whRouter.Post("/outbound/{id}/test", webhookH.TestOutbound)
						})
						domainRouter.Route("/webhooks/outbound", func(obRouter chi.Router) {
							obRouter.Use(domusmw.RequireRole(user.RoleAdmin))
							obRouter.Get("/", webhookH.ListOutbound)
							obRouter.Post("/", webhookH.CreateOutbound)
							obRouter.Delete("/{id}", webhookH.DeleteOutbound)
							obRouter.Post("/{id}/test", webhookH.TestOutbound)
						})
					}
				}

				// Local LLM & Voice Assistant
				assistantH := handlers.NewAssistantHandler(assistantSvc)
				assistantH.RegisterRoutes(domainRouter)

				// Cloud Voice Assistant Bridge (Amazon Alexa & Google Home Smart Home Actions)
				cloudAssistantToken := strings.TrimSpace(os.Getenv("DOMUS_CLOUD_ASSISTANT_TOKEN"))
				cloudAssistantSvc := appcloudassistant.NewService(
					srv.repos.Entities,
					srv.bus,
					cloudAssistantToken,
					cloudAssistantToken != "",
				)
				if cloudAssistantToken == "" {
					slog.Warn("cloud voice assistant endpoints disabled: DOMUS_CLOUD_ASSISTANT_TOKEN is not configured")
				} else if !cloudAssistantSvc.IsEnabled() {
					slog.Warn("cloud voice assistant endpoints disabled: DOMUS_CLOUD_ASSISTANT_TOKEN is too weak (minimum 32 high-entropy characters, e.g. openssl rand -hex 32)")
				}
				cloudAssistantH := handlers.NewCloudAssistantHandler(cloudAssistantSvc)
				cloudAssistantH.RegisterRoutes(api)

				// Audit log endpoint (admin-only via RBAC)
				auditH := handlers.NewAuditHandler(srv.repos.Audit)
				if srv.authService != nil {
					domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Get("/audit", auditH.ServeHTTP)
				} else {
					domainRouter.Get("/audit", auditH.ServeHTTP)
				}

				// Network device discovery, IoT fingerprinting & guardian quarantine
				networkScanner := network.NewScanner(srv.bus, network.Config{})
				networkGuardian, _ := network.NewGuardian(srv.bus, network.GuardianConfig{})
				networkH := handlers.NewNetworkHandler(networkScanner).WithGuardian(networkGuardian)
				domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Get("/network/devices", networkH.ListDiscovered)
				domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/network/scan", networkH.TriggerScan)
				domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/network/probe", networkH.ProbeHost)
				domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Get("/network/leaks", networkH.ListLeaks)
				domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/network/quarantine", networkH.QuarantineDevice)
				domainRouter.With(domusmw.RequireRole(user.RoleAdmin)).Post("/network/unblock", networkH.UnblockDevice)

				// Household Predictive Anomaly Engine (Water Leaks, Appliance Health, Condensation Mold)
				anomalySvc := appanomaly.NewService(srv.bus).WithRepository(srv.repos.Anomaly)
				waterFlowEntityKey := strings.TrimSpace(os.Getenv("DOMUS_WATER_FLOW_ENTITY"))
				anomalyH := handlers.NewAnomalyHandler(anomalySvc).
					WithWaterFlowEntity(srv.repos.Entities, waterFlowEntityKey)
				if waterFlowEntityKey != "" && srv.repos.Entities != nil {
					monitor, monitorErr := appanomaly.NewWaterMonitor(
						anomalySvc, srv.repos.Entities, waterFlowEntityKey, 30*time.Second,
						appanomaly.DefaultWaterFlowMaxAge,
					)
					if monitorErr != nil {
						slog.Error("water leak monitor could not be initialized", "error", monitorErr)
					} else {
						srv.waterMonitor = monitor
					}
				}
				domainRouter.Route("/anomalies", func(anRouter chi.Router) {
					anRouter.Use(domusmw.RequireRole(user.RoleAdmin))
					anomalyH.RegisterRoutes(anRouter)
				})

				// Deterministic Sub-50ms Emergency Safe-Stop Pipeline
				safetySvc := appsafety.NewService(srv.bus).WithRepository(srv.repos.Safety)
				safetyH := handlers.NewSafetyHandler(safetySvc)
				domainRouter.Route("/safety", func(safRouter chi.Router) {
					safetyH.RegisterRoutes(safRouter)
				})

				// Household asset registry, maintenance, document vault and anomaly-to-chore links.
				if srv.repos.HomeCare != nil {
					var choreCreator apphome.ChoreCreator
					if srv.repos.Chores != nil {
						choreCreator = appchore.NewService(srv.repos.Chores, srv.bus)
					}
					homeCareService := apphome.NewService(srv.repos.HomeCare, choreCreator)
					if srv.repos.Calendar != nil {
						homeCareService.WithCalendar(appcal.NewService(srv.repos.Calendar, srv.bus))
					}
					if srv.repos.Shopping != nil {
						homeCareService.WithShopping(appshop.NewService(srv.repos.Shopping, srv.bus))
					}
					homeCareHandler := handlers.NewHomeCareHandler(homeCareService, anomalySvc)
					domainRouter.Route("/home-care", func(homeRouter chi.Router) {
						homeCareHandler.RegisterRoutes(homeRouter)
					})
				}
			})
		}
	})

	// Serve the compiled Vue application and support HTML5 history-mode routes.
	// API, WebSocket and operational endpoints must keep their own 404 behavior.
	if webDir := strings.TrimSpace(cfg.WebDir); webDir != "" {
		if info, err := os.Stat(webDir); err == nil && info.IsDir() {
			fileServer := http.FileServer(http.Dir(webDir))
			r.NotFound(func(w http.ResponseWriter, req *http.Request) {
				requestPath := req.URL.Path
				if requestPath == "/api" || strings.HasPrefix(requestPath, "/api/") ||
					requestPath == "/ws" || requestPath == "/health" ||
					requestPath == "/docs" || requestPath == "/swagger" {
					http.NotFound(w, req)
					return
				}

				relativePath := strings.TrimPrefix(
					filepath.Clean("/"+strings.TrimPrefix(requestPath, "/")),
					string(filepath.Separator),
				)
				target := filepath.Join(webDir, relativePath)
				if targetInfo, statErr := os.Stat(target); statErr == nil && !targetInfo.IsDir() {
					fileServer.ServeHTTP(w, req)
					return
				}

				// Missing files (for example, a JS bundle) must remain 404s.
				// Only extensionless paths are eligible for the SPA entry point.
				if filepath.Ext(requestPath) != "" {
					http.NotFound(w, req)
					return
				}
				indexFile := filepath.Join(webDir, "index.html")
				if _, statErr := os.Stat(indexFile); statErr != nil {
					http.NotFound(w, req)
					return
				}
				http.ServeFile(w, req, indexFile)
			})
		}
	}

	srv.router = r
	srv.httpServer = newHTTPServer(cfg.Addr(), r)
	if cfg.LAN.Enabled {
		srv.lanHTTPServer = newHTTPServer(cfg.LAN.Addr(), r)
	}

	return srv
}

// Router returns the underlying Chi router for testing or route inspection.
func (s *Server) Router() chi.Router {
	return s.router
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

// Start serves the primary HTTP endpoint and an optional HTTPS LAN endpoint.
// Both listeners share one router and one application instance.
func (s *Server) Start() error {
	primary, err := net.Listen("tcp", s.cfg.Addr())
	if err != nil {
		return fmt.Errorf("http server failed to listen on %s: %w", s.cfg.Addr(), err)
	}
	s.listener = primary
	type endpoint struct {
		name     string
		server   *http.Server
		listener net.Listener
	}
	endpoints := []endpoint{{name: "primary", server: s.httpServer, listener: primary}}
	if s.cfg.LAN.Enabled {
		cert, fingerprint, caFingerprint, certErr := lantls.LoadOrCreateTrusted(s.cfg.LAN.TLSCertFile, s.cfg.LAN.TLSKeyFile)
		if certErr != nil {
			_ = primary.Close()
			return fmt.Errorf("load LAN TLS certificate: %w", certErr)
		}
		slog.Info("LAN HTTPS certificate ready", "sha256_fingerprint", fingerprint)
		if caFingerprint != "" {
			slog.Info("Domus LAN root CA available for browser trust", "ca_sha256_fingerprint", caFingerprint, "android_download", "/.well-known/domus/lan-ca.crt", "apple_profile", "/.well-known/domus/lan-ca.mobileconfig")
		}
		lan, listenErr := net.Listen("tcp", s.cfg.LAN.Addr())
		if listenErr != nil {
			_ = primary.Close()
			return fmt.Errorf("HTTPS LAN server failed to listen on %s: %w", s.cfg.LAN.Addr(), listenErr)
		}
		s.lanListener = lan
		tlsListener := tls.NewListener(lan, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		endpoints = append(endpoints, endpoint{name: "LAN HTTPS", server: s.lanHTTPServer, listener: tlsListener})
		if s.cfg.LAN.MDNSEnabled {
			announcer, annErr := mdnsannouncer.Start(s.cfg.LAN.Port, fingerprint)
			if annErr != nil {
				slog.Warn("mDNS announcement unavailable; mobile discovery will need a manual address", "error", annErr)
			} else {
				s.mdnsAnnouncer = announcer
				slog.Info("announcing _domus._tcp via mDNS", "port", s.cfg.LAN.Port)
			}
		}
	}
	if s.ocppHTTPServer != nil {
		listener, listenErr := net.Listen("tcp", s.ocppHTTPServer.Addr)
		if listenErr != nil {
			_ = primary.Close()
			if s.lanListener != nil {
				_ = s.lanListener.Close()
			}
			return fmt.Errorf("OCPP listener failed to listen on %s: %w", s.ocppHTTPServer.Addr, listenErr)
		}
		var ocppListener net.Listener = listener
		certPath := strings.TrimSpace(os.Getenv("DOMUS_OCPP_TLS_CERT"))
		keyPath := strings.TrimSpace(os.Getenv("DOMUS_OCPP_TLS_KEY"))
		if certPath != "" || keyPath != "" {
			if certPath == "" || keyPath == "" {
				_ = listener.Close()
				_ = primary.Close()
				if s.lanListener != nil {
					_ = s.lanListener.Close()
				}
				return fmt.Errorf("both DOMUS_OCPP_TLS_CERT and DOMUS_OCPP_TLS_KEY are required for WSS")
			}
			certificate, certErr := tls.LoadX509KeyPair(certPath, keyPath)
			if certErr != nil {
				_ = listener.Close()
				_ = primary.Close()
				if s.lanListener != nil {
					_ = s.lanListener.Close()
				}
				return fmt.Errorf("load OCPP TLS certificate: %w", certErr)
			}
			ocppListener = tls.NewListener(listener, &tls.Config{
				Certificates: []tls.Certificate{certificate},
				MinVersion:   tls.VersionTLS12,
			})
		}
		endpoints = append(endpoints, endpoint{name: "OCPP 1.6J", server: s.ocppHTTPServer, listener: ocppListener})
	}
	if s.backupScheduler != nil {
		ctx, cancel := context.WithCancel(context.Background())
		s.backupCancel = cancel
		s.backupScheduler.Start(ctx)
	}
	if s.vacationSim != nil {
		ctx, cancel := context.WithCancel(context.Background())
		s.vacationCancel = cancel
		s.vacationSim.Start(ctx)
	}
	if s.waterMonitor != nil {
		ctx, cancel := context.WithCancel(context.Background())
		s.waterMonitorCancel = cancel
		go s.waterMonitor.Run(ctx)
	}
	for _, monitor := range s.ocppModulationMonitors {
		ctx, cancel := context.WithCancel(context.Background())
		s.ocppModulationCancels = append(s.ocppModulationCancels, cancel)
		go monitor.Run(ctx)
	}
	s.startPredictiveClimateScheduler()
	errCh := make(chan error, len(endpoints))
	for _, ep := range endpoints {
		ep := ep
		slog.Info("http endpoint listening", "endpoint", ep.name, "addr", ep.server.Addr)
		go func() {
			serveErr := ep.server.Serve(ep.listener)
			if serveErr != nil && serveErr != http.ErrServerClosed {
				errCh <- fmt.Errorf("%s server error: %w", ep.name, serveErr)
			} else {
				errCh <- nil
			}
		}()
	}
	serveErr := <-errCh
	if serveErr != nil {
		// One endpoint died: do not leave the others serving a half-dead
		// hub until main happens to call Shutdown.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		for _, ep := range endpoints {
			_ = ep.server.Shutdown(shutdownCtx)
		}
		cancel()
	}
	return serveErr
}

func (s *Server) startPredictiveClimateScheduler() {
	if s.predictiveClimate == nil || s.predictiveCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.predictiveCancel = cancel
	s.predictiveDone = make(chan struct{})
	done := s.predictiveDone
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		evaluate := func() {
			evalCtx, evalCancel := context.WithTimeout(ctx, 2*time.Minute)
			defer evalCancel()
			if _, err := s.predictiveClimate.EvaluateAll(evalCtx); err != nil {
				slog.WarnContext(evalCtx, "predictive climate scheduled evaluation failed", "error", err)
			}
		}
		evaluate()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				evaluate()
			}
		}
	}()
}

func (s *Server) stopPredictiveClimateScheduler(ctx context.Context) {
	if s.predictiveCancel == nil {
		return
	}
	s.predictiveCancel()
	select {
	case <-s.predictiveDone:
	case <-ctx.Done():
		slog.WarnContext(ctx, "timed out waiting for predictive climate scheduler to stop")
	}
	s.predictiveCancel = nil
	s.predictiveDone = nil
}

// Shutdown gracefully stops the HTTP server without interrupting active connections.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.mdnsAnnouncer != nil {
		s.mdnsAnnouncer.Stop()
		s.mdnsAnnouncer = nil
	}
	s.stopPredictiveClimateScheduler(ctx)
	if s.intelligence != nil {
		s.intelligence.Close()
		s.intelligence = nil
	}
	if s.vacationSim != nil {
		s.vacationSim.Stop()
		if s.vacationCancel != nil {
			s.vacationCancel()
			s.vacationCancel = nil
		}
		if err := s.vacationSim.Wait(ctx); err != nil {
			slog.WarnContext(ctx, "vacation simulator did not stop cleanly", "error", err)
		}
	}
	if s.backupCancel != nil {
		s.backupCancel()
		s.backupCancel = nil
	}
	if s.backupScheduler != nil {
		s.backupScheduler.Stop()
	}
	if s.waterMonitorCancel != nil {
		s.waterMonitorCancel()
		s.waterMonitorCancel = nil
	}
	for _, cancel := range s.ocppModulationCancels {
		cancel()
	}
	s.ocppModulationCancels = nil
	if s.ocppCentral != nil {
		s.ocppCentral.Close()
	}
	if s.pluginRuntime != nil {
		if err := s.pluginRuntime.Stop(ctx); err != nil {
			slog.WarnContext(ctx, "plugin runtime did not stop cleanly", "error", err)
		}
	} else {
		if s.tuyaLocalAdapter != nil {
			_ = s.tuyaLocalAdapter.Stop(ctx)
		}
		if s.broadlinkAdapter != nil {
			_ = s.broadlinkAdapter.Stop(ctx)
		}
		if s.openDisplayAdapter != nil {
			if err := s.openDisplayAdapter.Stop(ctx); err != nil {
				slog.WarnContext(ctx, "OpenDisplay adapter did not stop cleanly", "error", err)
			}
		}
	}
	// Shut every listener down concurrently: sequentially sharing one ctx
	// let the first slow listener starve the others of their budget.
	servers := []*http.Server{s.httpServer}
	if s.lanHTTPServer != nil {
		servers = append(servers, s.lanHTTPServer)
	}
	if s.ocppHTTPServer != nil {
		servers = append(servers, s.ocppHTTPServer)
	}
	errCh := make(chan error, len(servers))
	for _, srv := range servers {
		go func(srv *http.Server) { errCh <- srv.Shutdown(ctx) }(srv)
	}
	var shutdownErr error
	for range servers {
		if err := <-errCh; err != nil {
			shutdownErr = errors.Join(shutdownErr, err)
		}
	}
	return shutdownErr
}

type shoppingPantryAdapter struct {
	svc *appshop.Service
}

func (a *shoppingPantryAdapter) AddItem(ctx context.Context, title string, quantity string, category string, addedBy string) error {
	_, err := a.svc.AddItem(ctx, title, quantity, domainShop.Category(category), addedBy)
	return err
}

// buildFailoverService selects the HA mode from the environment:
//   - DOMUS_FAILOVER_MEMBERS set  -> consensus election/lease/replication
//     (invalid config fences writes, fail closed);
//   - else peer URL + token + lease path -> legacy shared-storage lease;
//   - else single-node, unchanged.
func buildFailoverService(srv *Server) *appfailover.Service {
	nodeID := strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_NODE_ID"))
	token := strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_TOKEN"))
	if token == "" {
		token = strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_HEARTBEAT_TOKEN"))
	}
	svc := appfailover.NewService(nodeID, appfailover.RoleStandby, "", srv.bus)
	if membersEnv := strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_MEMBERS")); membersEnv != "" {
		members, err := appfailover.ParseMembers(membersEnv)
		if err != nil {
			slog.Error("failover: invalid DOMUS_FAILOVER_MEMBERS, writes fenced", "error", err)
			// Route through cluster validation so the node stays fenced.
			return svc.WithClusterConfig(appfailover.ClusterConfig{NodeID: nodeID, Token: token})
		}
		cfg := appfailover.ClusterConfig{
			NodeID:      nodeID,
			Members:     members,
			Token:       token,
			StatePath:   strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_STATE_PATH")),
			ReplicaPath: strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_REPLICA_PATH")),
		}
		if cfg.StatePath == "" {
			cfg.StatePath = "./data/failover-state.json"
		}
		// Replication shipping needs the serving DB path + a snapshot
		// source; without a DB handle the node still elects/fences and
		// can receive replicas, it just cannot ship as leader.
		dbPath := strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_DB_PATH"))
		if dbPath == "" {
			dbPath = strings.TrimSpace(os.Getenv("DOMUS_DATABASE_PATH"))
		}
		if dbPath != "" && srv.repos != nil && srv.repos.DB != nil {
			db := srv.repos.DB
			cfg.DBPath = dbPath
			cfg.SnapshotFunc = func(ctx context.Context) ([]byte, error) {
				tmp, err := os.CreateTemp("", "domus-ha-snapshot-*.db")
				if err != nil {
					return nil, err
				}
				tmpPath := tmp.Name()
				_ = tmp.Close()
				_ = os.Remove(tmpPath) // VACUUM INTO requires a non-existent target
				defer os.Remove(tmpPath)
				// Path is process-generated (CreateTemp), not user input.
				if _, err := db.ExecContext(ctx, "VACUUM INTO '"+strings.ReplaceAll(tmpPath, "'", "''")+"'"); err != nil {
					return nil, fmt.Errorf("failover snapshot: %w", err)
				}
				return os.ReadFile(tmpPath)
			}
		}
		return svc.WithClusterConfig(cfg)
	}
	return svc.WithHAConfig(appfailover.HAConfig{
		PeerURL:   strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_PEER_URL")),
		Token:     token,
		LeasePath: strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_LEASE_PATH")),
	})
}
