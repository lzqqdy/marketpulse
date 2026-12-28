package server

import (
	"database/sql"

	"github.com/lzqqdy/marketpulse/internal/alerts"
	"github.com/lzqqdy/marketpulse/internal/ai"
	"github.com/lzqqdy/marketpulse/internal/admin"
	"github.com/lzqqdy/marketpulse/internal/briefing"
	"github.com/lzqqdy/marketpulse/internal/config"
	"github.com/lzqqdy/marketpulse/internal/event"
	"github.com/lzqqdy/marketpulse/internal/marketdata"
	platformredis "github.com/lzqqdy/marketpulse/internal/platform/redis"
	"github.com/lzqqdy/marketpulse/internal/platform/upload"
	"github.com/lzqqdy/marketpulse/internal/portfolio"
	"github.com/lzqqdy/marketpulse/internal/users"
)

// Deps bundles server dependencies.
type Deps struct {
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
	Upload      *upload.Store
	MySQL       *sql.DB
	Redis       *platformredis.Client
}
