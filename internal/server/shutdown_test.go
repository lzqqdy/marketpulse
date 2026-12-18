package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
	"github.com/lzqqdy/marketpulse/internal/config"
	"github.com/lzqqdy/marketpulse/internal/marketdata"
)

func startTestServer(t *testing.T, srv *Server, grace time.Duration) (string, context.CancelFunc, <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan error, 1)
	go func() { done <- srv.serve(ctx, ln, grace) }()
	return ln.Addr().String(), cancel, done
}

func waitForShutdown(t *testing.T, done <-chan error, want error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, want) {
			t.Fatalf("shutdown returned %v, want %v", err, want)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("server did not stop")
	}
}

func TestShutdownDrainsHTTPAndClosesWebSockets(t *testing.T) {
	cfg := &config.Config{Symbols: []string{"BTC"}}
	md := marketdata.New(cfg)
	srv := New(Deps{Config: cfg, MarketData: md})
	release := make(chan struct{})
	srv.Engine().GET("/slow", func(c *gin.Context) {
		c.Writer.Flush()
		select {
		case <-release:
			c.String(http.StatusOK, "complete")
		case <-c.Request.Context().Done():
		}
	})
	addr, cancel, done := startTestServer(t, srv, 2*time.Second)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/slow")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws://"+addr+"/ws/v1/market/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatal(err)
	}
	cancel()
	if _, _, err := conn.ReadMessage(); !websocket.IsCloseError(err, websocket.CloseGoingAway) {
		t.Fatalf("expected going-away close, got %v", err)
	}
	select {
	case err := <-done:
		t.Fatalf("server returned before the HTTP response finished: %v", err)
	default:
	}
	close(release)
	body, err := io.ReadAll(resp.Body)
	if err != nil || string(body) != "complete" {
		t.Fatalf("response interrupted: %q, %v", body, err)
	}
	waitForShutdown(t, done, nil)
	if n := md.StreamClientCount(); n != 0 {
		t.Fatalf("%d WebSocket clients still registered", n)
	}
}

func TestShutdownForcesCloseAfterGracePeriod(t *testing.T) {
	srv := &Server{engine: gin.New()}
	stopped := make(chan struct{})
	srv.Engine().GET("/blocked", func(c *gin.Context) {
		c.Writer.Flush()
		<-c.Request.Context().Done()
		close(stopped)
	})
	addr, cancel, done := startTestServer(t, srv, 50*time.Millisecond)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://" + addr + "/blocked")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	cancel()
	waitForShutdown(t, done, context.DeadlineExceeded)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("blocked request not cancelled after forced close")
	}
}
