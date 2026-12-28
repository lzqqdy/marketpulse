package api

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/lzqqdy/marketpulse/internal/briefing"
	"github.com/lzqqdy/marketpulse/internal/users"
)

func RegisterBriefingRoutes(r *gin.Engine, h *Handler) {
	g := r.Group("/api/v1/briefings")
	g.GET("", h.briefingEndpoint(false, func(c *gin.Context, uid int64) (any, error) {
		before, err := strconv.ParseInt(c.DefaultQuery("before", "0"), 10, 64)
		edition := c.Query("edition")
		if err != nil || before < 0 || (edition != "" && edition != "morning" && edition != "evening") {
			return nil, errBriefingInput
		}
		return h.Briefing.List(c.Request.Context(), uid, before, edition)
	}))
	g.GET("/:id", h.briefingEndpoint(false, func(c *gin.Context, uid int64) (any, error) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			return nil, errBriefingInput
		}
		return h.Briefing.Get(c.Request.Context(), uid, id)
	}))
	g.GET("/subscription", h.briefingEndpoint(true, func(c *gin.Context, uid int64) (any, error) {
		return h.Briefing.Subscription(c.Request.Context(), uid)
	}))
	g.PUT("/subscription", h.briefingEndpoint(true, func(c *gin.Context, uid int64) (any, error) {
		var sub briefing.Subscription
		if err := c.ShouldBindJSON(&sub); err != nil {
			return nil, errBriefingInput
		}
		return h.Briefing.Save(c.Request.Context(), uid, sub)
	}))
	g.GET("/preview", h.briefingEndpoint(true, func(c *gin.Context, uid int64) (any, error) {
		return h.Briefing.PersonalSnapshot(c.Request.Context(), uid)
	}))
	g.GET("/unread", h.briefingEndpoint(true, func(c *gin.Context, uid int64) (any, error) {
		n, err := h.Briefing.Unread(c.Request.Context(), uid)
		return gin.H{"count": n}, err
	}))
	g.POST("/:id/read", h.briefingEndpoint(true, func(c *gin.Context, uid int64) (any, error) {
		id, err := strconv.ParseInt(c.Param("id"), 10, 64)
		if err != nil || id <= 0 {
			return nil, errBriefingInput
		}
		return gin.H{"ok": true}, h.Briefing.Read(c.Request.Context(), uid, id)
	}))
}

var errBriefingInput = errors.New("日报参数有误")

func (h *Handler) briefingEndpoint(required bool, handle func(*gin.Context, int64) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "private, no-store")
		fail := func(status int, code, msg string) {
			c.JSON(status, gin.H{"error": gin.H{"code": code, "message": msg}})
		}
		if h.Briefing == nil {
			fail(http.StatusServiceUnavailable, "briefing_disabled", "日报未启用")
			return
		}
		var uid int64
		var err error
		if token := bearerToken(c); required || token != "" {
			if !h.requireUsers(c) {
				return
			}
			uid, err = h.Users.UserIDFromToken(c.Request.Context(), token)
			if !required && errors.Is(err, users.ErrUnauthorized) {
				uid = 0
			} else if err != nil {
				writeUsersError(c, err)
				return
			}
		}
		data, err := handle(c, uid)
		switch err {
		case nil:
			c.JSON(http.StatusOK, data)
		case errBriefingInput, briefing.ErrChannel, briefing.ErrPushToken, briefing.ErrPortfolio:
			fail(http.StatusBadRequest, "bad_request", err.Error())
		case sql.ErrNoRows:
			fail(http.StatusNotFound, "not_found", "日报不存在")
		default:
			fail(http.StatusInternalServerError, "internal_error", "日报服务暂不可用")
		}
	}
}
