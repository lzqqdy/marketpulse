// Package ws manages the lifetime of upgraded client connections.
package ws

import (
	"context"
	"time"

	"github.com/gorilla/websocket"
)

// CloseOnCancel sends a bounded going-away notice and unblocks ReadMessage.
// Call the returned cleanup when the handler finishes normally.
func CloseOnCancel(ctx context.Context, conn *websocket.Conn) func() {
	stop := context.AfterFunc(ctx, func() {
		msg := websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down")
		_ = conn.WriteControl(websocket.CloseMessage, msg, time.Now().Add(time.Second))
		_ = conn.Close()
	})
	return func() {
		stop()
		_ = conn.Close()
	}
}
