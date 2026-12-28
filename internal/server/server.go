package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/lzqqdy/marketpulse/internal/api"
	"github.com/lzqqdy/marketpulse/internal/config"
	"github.com/lzqqdy/marketpulse/internal/logging"
)

// Server wraps the Gin engine and dependencies.
type Server struct {
	engine *gin.Engine
	cfg    *config.Config
}

// New builds a configured Gin server.
func New(deps Deps) *Server {
	cfg := deps.Config
	if cfg.App.Mode == "release" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(gin.RecoveryWithWriter(logging.ErrorWriter()))
	r.Use(corsMiddleware(cfg))

	h := &api.Handler{
		Config:      cfg,
		MarketData:  deps.MarketData,
		Users:       deps.Users,
		Alerts:      deps.Alerts,
		AlertStream: deps.AlertStream,
		Portfolio:   deps.Portfolio,
		AI:          deps.AI,
		Events:      deps.Events,
		Briefing:    deps.Briefing,
		Admin:       deps.Admin,
		StartedAt:   time.Now().UTC(),
	}
	api.Register(r, h)

	if deps.Upload != nil && deps.Upload.Dir() != "" {
		public := deps.Upload.PublicPath()
		r.Static(public, deps.Upload.Dir())
		slog.Info("serving uploads", "path", public, "dir", deps.Upload.Dir())
	}

	if dir := cfg.App.StaticDir; dir != "" {
		if err := mountStatic(r, dir); err != nil {
			slog.Warn("static dir unavailable, skipping SPA", "dir", dir, "err", err)
		} else {
			slog.Info("serving frontend", "dir", dir)
		}
	}

	return &Server{engine: r, cfg: cfg}
}

// Run serves until the listener fails or ctx requests a graceful shutdown.
func (s *Server) Run(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.App.Addr)
	if err != nil {
		return err
	}
	return s.serve(ctx, ln, 8*time.Second)
}

func (s *Server) serve(ctx context.Context, ln net.Listener, grace time.Duration) error {
	// HTTP shutdown does not track hijacked connections. Cancel just the
	// WebSocket handlers on shutdown so ordinary requests can finish.
	var sockets sync.WaitGroup
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if websocket.IsWebSocketUpgrade(r) {
			sockets.Add(1)
			defer sockets.Done()
			streamCtx, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			r = r.WithContext(streamCtx)
		}
		s.engine.ServeHTTP(w, r)
	})}

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	slog.Info("shutting down", "grace", grace)
	drain, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err := srv.Shutdown(drain); err != nil {
		_ = srv.Close()
		return fmt.Errorf("HTTP shutdown: %w", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}

	// No new upgrades can start after HTTP shutdown has completed.
	done := make(chan struct{})
	go func() {
		sockets.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-drain.Done():
		return fmt.Errorf("WebSocket shutdown: %w", drain.Err())
	}
}

// Engine exposes the Gin engine for tests.
func (s *Server) Engine() *gin.Engine {
	return s.engine
}

// AddrLabel returns a human-readable listen address for logs.
func AddrLabel(cfg *config.Config) string {
	return fmt.Sprintf("%s (mode=%s)", cfg.App.Addr, cfg.App.Mode)
}

func corsMiddleware(cfg *config.Config) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(cfg.CORS.AllowedOrigins))
	for _, o := range cfg.CORS.AllowedOrigins {
		allowed[o] = struct{}{}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin != "" {
			if _, ok := allowed[origin]; ok || cfg.App.Mode == "debug" {
				c.Header("Access-Control-Allow-Origin", origin)
				c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
				c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Session-Token, Upgrade, Connection")
				c.Header("Vary", "Origin")
			}
		}
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	}
}
