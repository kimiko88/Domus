// Package handlers exposes read-only cross-module intelligence insights.
package handlers

import (
    "net/http"
    "strconv"

    appintelligence "github.com/domus-hub/domus/internal/application/intelligence"
)

type IntelligenceHandler struct { correlator *appintelligence.Correlator }

func NewIntelligenceHandler(correlator *appintelligence.Correlator) *IntelligenceHandler {
    return &IntelligenceHandler{correlator:correlator}
}

// ListRecent returns recent event correlations. Insights are informational and
// never execute automations or device commands.
func (h *IntelligenceHandler) ListRecent(w http.ResponseWriter,r *http.Request) {
    limit:=50
    if raw:=r.URL.Query().Get("limit");raw!="" {
        parsed,err:=strconv.Atoi(raw)
        if err!=nil || parsed<1 || parsed>100 {
            writeError(w,http.StatusBadRequest,"INVALID_LIMIT","limit must be between 1 and 100")
            return
        }
        limit=parsed
    }
    if h.correlator==nil {
        writeJSON(w,http.StatusOK,map[string]any{"insights":[]appintelligence.Insight{},"total":0})
        return
    }
    insights:=h.correlator.Recent(limit)
    writeJSON(w,http.StatusOK,map[string]any{"insights":insights,"total":len(insights)})
}
