package bitget

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestStreamCancellationInterruptsBlockedRead(t *testing.T) {
	subscribed := make(chan struct{})
	releasePeer := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var upgrader websocket.Upgrader
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		if _, _, err := conn.ReadMessage(); err != nil {
			t.Error(err)
			return
		}
		close(subscribed)
		<-releasePeer // Do not read or reply to a close frame.
	}))
	defer srv.Close()
	defer close(releasePeer)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- stream(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), []wsArg{{Channel: "ticker"}}, func(wsMessage) {})
	}()
	select {
	case <-subscribed:
	case err := <-done:
		t.Fatalf("subscription ended early: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("subscription not received")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stream blocked after cancellation")
	}
}
