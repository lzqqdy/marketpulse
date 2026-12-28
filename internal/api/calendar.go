package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/lzqqdy/marketpulse/internal/marketdata/calendar"
)

func (h *Handler) Calendar(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var data calendar.Response
	var err error
	if start, ok := c.GetQuery("start"); ok {
		data, err = h.MarketData.CalendarWeek(c.Request.Context(), start)
	} else {
		data, err = h.MarketData.Calendar()
	}
	switch {
	case errors.Is(err, calendar.ErrInvalidDate):
		c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{"code": "INVALID_DATE", "message": "请使用 YYYY-MM-DD 格式的开始日期"}})
	case errors.Is(err, calendar.ErrDisabled):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"code": "DISABLED", "message": "百度财经已关闭"}})
	case err != nil:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": gin.H{"code": "UNAVAILABLE", "message": "财经日历暂不可用"}})
	default:
		c.JSON(http.StatusOK, data)
	}
}
