// Package intelligence correlates recent events across Domus domains without
// executing actions or inferring causal relationships beyond explicit rules.
package intelligence

import (
    "context"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "sort"
    "strings"
    "sync"
    "time"

    "github.com/domus-hub/domus/internal/domain/events"
    "github.com/google/uuid"
)

const (
    correlationWindow = 15*time.Minute
    maxBufferedEvents = 500
    maxStoredInsights = 100
)

type Insight struct {
    ID string `json:"id"`
    Kind string `json:"kind"`
    Severity string `json:"severity"`
    Confidence float64 `json:"confidence"`
    ContextKey string `json:"context_key,omitempty"`
    RelatedEventIDs []string `json:"related_event_ids"`
    RelatedEventTypes []string `json:"related_event_types"`
    FirstSeenAt time.Time `json:"first_seen_at"`
    DetectedAt time.Time `json:"detected_at"`
    ExpiresAt time.Time `json:"expires_at"`
    ActionTaken bool `json:"action_taken"`
    Explanation string `json:"explanation"`
}

type Correlator struct {
    mu sync.RWMutex
    bus events.Bus
    unsubscribe func()
    recent []events.Event
    seenEvents map[string]time.Time
    seenInsights map[string]time.Time
    insights []Insight
}

func NewCorrelator(bus events.Bus) *Correlator {
    c:=&Correlator{bus:bus,seenEvents:make(map[string]time.Time),seenInsights:make(map[string]time.Time)}
    if bus!=nil { c.unsubscribe=bus.SubscribeAll(c.handleEvent) }
    return c
}

func (c *Correlator) Close() {
    if c==nil { return }
    c.mu.Lock()
    unsubscribe:=c.unsubscribe
    c.unsubscribe=nil
    c.mu.Unlock()
    if unsubscribe!=nil { unsubscribe() }
}

func (c *Correlator) handleEvent(ctx context.Context,event events.Event) error {
    if strings.HasPrefix(string(event.Type),"intelligence.") { return nil }
    generated:=c.Process(event)
    if c.bus==nil { return nil }
    for _,insight:=range generated {
        _=c.bus.Publish(ctx,events.Event{
            ID:uuid.NewString(),
            Type:events.IntelligenceCorrelationDetected,
            OccurredAt:insight.DetectedAt,
            Source:"domus.intelligence",
            Payload:insight,
        })
    }
    return nil
}

// Process adds one event to the bounded evidence window and returns only newly
// detected cross-module correlations. It is exported to keep rule behavior testable.
func (c *Correlator) Process(event events.Event) []Insight {
    if c==nil || event.Type=="" || strings.HasPrefix(string(event.Type),"intelligence.") { return nil }
    occurred:=event.OccurredAt
    if occurred.IsZero() { occurred=time.Now().UTC() }
    event.OccurredAt=occurred.UTC()
    if event.ID=="" {
        digest:=sha256.Sum256([]byte(string(event.Type)+"|"+occurred.Format(time.RFC3339Nano)+"|"+payloadContext(event.Payload)))
        event.ID=hex.EncodeToString(digest[:16])
    }
    if !supported(event.Type) { return nil }

    c.mu.Lock()
    defer c.mu.Unlock()
    cutoff:=occurred.Add(-correlationWindow)
    kept:=c.recent[:0]
    for _,old:=range c.recent { if !old.OccurredAt.Before(cutoff) { kept=append(kept,old) } }
    c.recent=kept
    for id,at:=range c.seenEvents { if at.Before(cutoff) { delete(c.seenEvents,id) } }
    for id,at:=range c.seenInsights { if at.Before(occurred.Add(-24*time.Hour)) { delete(c.seenInsights,id) } }
    if _,duplicate:=c.seenEvents[event.ID];duplicate { return nil }
    c.seenEvents[event.ID]=occurred
    if len(c.recent)>=maxBufferedEvents { c.recent=append([]events.Event(nil),c.recent[len(c.recent)-maxBufferedEvents+1:]...) }

    currentKey:=payloadContext(event.Payload)
    generated:=make([]Insight,0,2)
    for _,old:=range c.recent {
        if old.Type==event.Type { continue }
        delta:=occurred.Sub(old.OccurredAt)
        if delta<0 { delta=-delta }
        if delta>correlationWindow { continue }
        kind,severity,confidence,explanation,needsSharedContext:=correlationRule(old.Type,event.Type)
        if kind=="" { continue }
        oldKey:=payloadContext(old.Payload)
        contextKey:=currentKey
        if contextKey=="" { contextKey=oldKey }
        if needsSharedContext && (contextKey=="" || oldKey!=contextKey) { continue }
        if !needsSharedContext && kind!="meal_inventory_pressure" && oldKey!="" && currentKey!="" && oldKey!=currentKey { continue }
        ids:=[]string{old.ID,event.ID}
        types:=[]string{string(old.Type),string(event.Type)}
        sort.Strings(ids); sort.Strings(types)
        signature:=kind+"|"+strings.Join(ids,"|")
        sum:=sha256.Sum256([]byte(signature))
        insightID:=hex.EncodeToString(sum[:12])
        if _,exists:=c.seenInsights[insightID];exists { continue }
        first:=old.OccurredAt
        if occurred.Before(first) { first=occurred }
        insight:=Insight{
            ID:insightID,Kind:kind,Severity:severity,Confidence:confidence,ContextKey:contextKey,
            RelatedEventIDs:ids,RelatedEventTypes:types,FirstSeenAt:first,DetectedAt:occurred,
            ExpiresAt:occurred.Add(24*time.Hour),ActionTaken:false,Explanation:explanation,
        }
        c.seenInsights[insightID]=occurred
        c.insights=append(c.insights,insight)
        generated=append(generated,insight)
    }
    c.recent=append(c.recent,event)
    if len(c.insights)>maxStoredInsights { c.insights=append([]Insight(nil),c.insights[len(c.insights)-maxStoredInsights:]...) }
    return generated
}

func (c *Correlator) Recent(limit int) []Insight {
    if c==nil { return []Insight{} }
    c.mu.RLock()
    defer c.mu.RUnlock()
    if limit<=0 || limit>maxStoredInsights { limit= maxStoredInsights }
    result:=make([]Insight,0,limit)
    cutoff:=time.Now().UTC().Add(-24*time.Hour)
    for i:=len(c.insights)-1;i>=0 && len(result)<limit;i-- {
        if c.insights[i].ExpiresAt.After(cutoff) { result=append(result,c.insights[i]) }
    }
    return result
}

func supported(t events.EventType) bool {
    switch t {
    case events.DeviceOffline, events.CommandFailed, events.AutomationRunFailed,
        events.EmergencyTriggered, events.EntityStateChanged, events.MealPlanConsumed,
        events.PantryLowStock, events.FinanceExpenseCreated, events.HomeMaintenanceDue:
        return true
    default: return false
    }
}

func correlationRule(a,b events.EventType) (kind,severity string,confidence float64,explanation string,shared bool) {
    has:=func(x,y events.EventType)bool{return (a==x&&b==y)||(a==y&&b==x)}
    switch {
    case has(events.EmergencyTriggered,events.EntityStateChanged):
        return "safety_cross_signal","critical",0.95,"A safety emergency and an entity state transition share a device or area context.",true
    case has(events.DeviceOffline,events.CommandFailed):
        return "device_command_degradation","warning",0.90,"A device became unavailable while a command to the same context failed.",true
    case has(events.DeviceOffline,events.AutomationRunFailed):
        return "automation_device_outage","warning",0.88,"An automation failure coincided with a device outage in the same context.",true
    case has(events.HomeMaintenanceDue,events.DeviceOffline):
        return "maintenance_asset_outage","warning",0.86,"A maintenance milestone and device outage share an asset or device context.",true
    case has(events.MealPlanConsumed,events.PantryLowStock):
        return "meal_inventory_pressure","info",0.78,"A meal was consumed shortly before a pantry low-stock signal; review the suggested shopping list.",false
    case has(events.FinanceExpenseCreated,events.PantryLowStock):
        return "household_spend_stock_signal","info",0.70,"A household expense and a low-stock event occurred close together; this is a temporal association, not proof of causation.",false
    default:
        return "","",0,"",false
    }
}

func payloadContext(payload any) string {
    if payload==nil { return "" }
    var data map[string]any
    switch value:=payload.(type) {
    case map[string]any: data=value
    default:
        raw,err:=json.Marshal(payload)
        if err!=nil || len(raw)>64*1024 { return "" }
        _=json.Unmarshal(raw,&data)
    }
    if data==nil { return "" }
    for _,key:=range []string{"asset_id","device_id","entity_key","area_id","chore_id","maintenance_id","pantry_item_id"} {
        if value,ok:=data[key].(string);ok && strings.TrimSpace(value)!="" { return key+":"+strings.TrimSpace(value) }
    }
    return ""
}
