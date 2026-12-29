package api

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/lzqqdy/marketpulse/internal/marketdata"
	"github.com/lzqqdy/marketpulse/internal/marketdata/marketcenter"
)

func (h *Handler) MarketSessions(c *gin.Context) {
	now := time.Now()
	sessions := make(map[string]marketcenter.Session, 3)
	for _, market := range []string{marketcenter.MarketAB, marketcenter.MarketHK, marketcenter.MarketUS} {
		sessions[market] = marketcenter.SessionAt(market, now)
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"serverTime": now.UnixMilli(), "sessions": sessions})
}

func (h *Handler) MarketCenter(c *gin.Context) {
	market := strings.ToLower(strings.TrimSpace(c.DefaultQuery("market", marketcenter.MarketAB)))
	resp, err := h.MarketData.MarketCenter(market)
	if err != nil {
		writeMarketCenterError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (h *Handler) MarketCenterHeatmap(c *gin.Context) {
	market := strings.ToLower(strings.TrimSpace(c.DefaultQuery("market", marketcenter.MarketAB)))
	sortKey := strings.TrimSpace(c.Query("sortKey"))
	resp, err := h.MarketData.MarketCenterHeatmap(market, sortKey)
	if err != nil {
		writeMarketCenterError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func writeMarketCenterError(c *gin.Context, err error) {
	if errors.Is(err, marketdata.ErrInvalidMarket) {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{"code": "INVALID_MARKET", "message": "market must be ab, hk, or us"},
		})
		return
	}
	c.JSON(http.StatusBadGateway, gin.H{
		"error": gin.H{"code": "UPSTREAM_ERROR", "message": err.Error()},
	})
}
