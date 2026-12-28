package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/lzqqdy/marketpulse/internal/briefing"
	"github.com/lzqqdy/marketpulse/internal/users"
)

type briefingUsers struct{ users.Service }

func (briefingUsers) Enabled() bool { return true }
func (briefingUsers) UserIDFromToken(_ context.Context, token string) (int64, error) {
	switch token {
	case "valid":
		return 42, nil
	case "unavailable":
		return 0, errors.New("session store unavailable")
	default:
		return 0, users.ErrUnauthorized
	}
}

func TestBriefingExpiredSessionCanOnlyReadPublicData(t *testing.T) {
	h := Handler{Users: briefingUsers{}, Briefing: &briefing.Service{}}
	r := gin.New()
	RegisterBriefingRoutes(r, &h)
	r.GET("/public", h.briefingEndpoint(false, func(_ *gin.Context, id int64) (any, error) { return id, nil }))
	for _, tc := range []struct {
		method, path, token string
		status              int
		body                string
	}{
		{"GET", "/public", "expired", 200, "0"},
		{"GET", "/public", "valid", 200, "42"},
		{"GET", "/public", "unavailable", 500, ""},
		{"GET", "/api/v1/briefings/subscription", "expired", 401, ""},
		{"PUT", "/api/v1/briefings/subscription", "expired", 401, ""},
		{"GET", "/api/v1/briefings/preview", "expired", 401, ""},
		{"GET", "/api/v1/briefings/unread", "expired", 401, ""},
		{"POST", "/api/v1/briefings/1/read", "expired", 401, ""},
		{"GET", "/api/v1/briefings?edition=invalid", "valid", http.StatusBadRequest, ""},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != tc.status || tc.body != "" && w.Body.String() != tc.body {
			t.Errorf("%s %s %s: %d %s", tc.method, tc.path, tc.token, w.Code, w.Body)
		}
	}
}
