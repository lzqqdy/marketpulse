package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lzqqdy/marketpulse/internal/marketdata/marketcenter"
)

func TestMarketSessionsWithoutQuoteProvider(t *testing.T) {
	router := gin.New()
	RegisterMarketRoutes(router, &Handler{})
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, httptest.NewRequest(http.MethodGet, "/api/v1/market/sessions", nil))
	if resp.Code != http.StatusOK || resp.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected response: %d %v", resp.Code, resp.Header())
	}
	var body struct {
		ServerTime int64                           `json:"serverTime"`
		Sessions   map[string]marketcenter.Session `json:"sessions"`
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ServerTime == 0 || len(body.Sessions) != 3 {
		t.Fatal(resp.Body.String())
	}
	for _, key := range []string{"ab", "hk", "us"} {
		if body.Sessions[key] != marketcenter.SessionAt(key, time.UnixMilli(body.ServerTime)) {
			t.Errorf("inconsistent session for %s", key)
		}
	}
}
