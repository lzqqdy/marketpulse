package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lzqqdy/marketpulse/internal/alerts"
	"github.com/lzqqdy/marketpulse/internal/ai"
	"github.com/lzqqdy/marketpulse/internal/admin"
	"github.com/lzqqdy/marketpulse/internal/briefing"
	"github.com/lzqqdy/marketpulse/internal/config"
	"github.com/lzqqdy/marketpulse/internal/event"
	"github.com/lzqqdy/marketpulse/internal/marketdata"
	"github.com/lzqqdy/marketpulse/internal/portfolio"
	"github.com/lzqqdy/marketpulse/internal/users"
)

// Handler serves HTTP JSON endpoints.
type Handler struct {
	Config      *config.Config
	MarketData  marketdata.MarketDataService
	Users       users.Service
	Alerts      alerts.Service
	AlertStream *alerts.StreamServer
	Portfolio   portfolio.Service
	AI          ai.Service
	Events      event.Service
	Briefing    *briefing.Service
	Admin       *admin.Service
	StartedAt   time.Time
}

// HealthResponse is returned by GET /healthz.
type HealthResponse struct {
	Status       string            `json:"status"`
	UptimeSec    int64             `json:"uptimeSec"`
	SymbolCount  int               `json:"symbolCount"`
	StoreVersion uint64            `json:"storeVersion"`
	AppMode      string            `json:"appMode"`
	Ingest       map[string]string `json:"ingest"`
	Users        string            `json:"users,omitempty"`
	Alerts       string            `json:"alerts,omitempty"`
	Portfolio    string            `json:"portfolio,omitempty"`
	AI           string            `json:"ai,omitempty"`
	Event        string            `json:"event,omitempty"`
	Briefing     string            `json:"briefing"`
}

func (h *Handler) Healthz(c *gin.Context) {
	usersState := "disabled"
	if h.Users != nil && h.Users.Enabled() {
		usersState = "enabled"
	}
	alertsState := "disabled"
	if h.Alerts != nil && h.Alerts.Enabled() {
		alertsState = "enabled"
	}
	portfolioState := "disabled"
	if h.Portfolio != nil && h.Portfolio.Enabled() {
		portfolioState = "enabled"
	}
	aiState := "disabled"
	if h.AI != nil && h.AI.Enabled() {
		aiState = "enabled"
	}
	eventState := "disabled"
	if h.Events != nil && h.Events.Enabled() {
		eventState = "enabled"
	}
	briefingState := "disabled"
	if h.Briefing != nil {
		briefingState = "enabled"
	}
	c.JSON(http.StatusOK, HealthResponse{
		Status:       "ok",
		UptimeSec:    int64(time.Since(h.StartedAt).Seconds()),
		SymbolCount:  h.MarketData.SymbolCount(),
		StoreVersion: h.MarketData.Version(),
		AppMode:      h.Config.App.Mode,
		Ingest:       h.MarketData.IngestStatus(),
		Users:        usersState,
		Alerts:       alertsState,
		Portfolio:    portfolioState,
		AI:           aiState,
		Event:        eventState,
		Briefing:     briefingState,
	})
}

func (h *Handler) Snapshot(c *gin.Context) {
	c.JSON(http.StatusOK, h.MarketData.Snapshot())
}

func (h *Handler) ProviderStatus(c *gin.Context) {
	c.JSON(http.StatusOK, h.MarketData.ProviderStatus())
}
