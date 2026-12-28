package calendar

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest"
	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest/baidu"
)

const (
	weekInterval = 6 * time.Hour
	weekDays     = 7
)

var ErrDisabled = errors.New("calendar disabled")
var ErrUnavailable = errors.New("calendar unavailable")
var ErrInvalidDate = errors.New("invalid calendar start date")

type Response struct {
	Events        []Event `json:"events"`
	FetchedAt     int64   `json:"fetchedAt"`
	WeekFetchedAt int64   `json:"weekFetchedAt"`
	Stale         bool    `json:"stale"`     // Today, Beijing time.
	WeekStale     bool    `json:"weekStale"` // The seven days on each side.
}

func (r Response) withAge(now time.Time) Response {
	if r.FetchedAt != 0 && now.Sub(time.Unix(r.FetchedAt, 0)) > ingest.CalendarStaleAfter {
		r.Stale = true
	}
	if r.WeekFetchedAt != 0 && now.Sub(time.Unix(r.WeekFetchedAt, 0)) > weekInterval+ingest.CalendarStaleAfter {
		r.WeekStale = true
	}
	return r
}

type Client struct {
	cfg    baidu.Config
	http   *http.Client
	health ingest.ProviderReporter
	mu     sync.RWMutex
	data   Response
	pageMu sync.Mutex
	weeks  map[string]Response
}

func NewClient(cfg baidu.Config, health ingest.ProviderReporter) *Client {
	return &Client{cfg: cfg, health: health, http: &http.Client{Timeout: 10 * time.Second}, weeks: make(map[string]Response)}
}

// Snapshot never calls the upstream or records a successful poll. Published
// slices are immutable, including when today's data is replaced.
func (c *Client) Snapshot() (Response, error) {
	if !c.cfg.Enabled {
		return Response{}, ErrDisabled
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.data.FetchedAt == 0 {
		return Response{}, ErrUnavailable
	}
	return c.data.withAge(time.Now()), nil
}

// Week serves scroll requests independently of the live snapshot and its health.
// Serialize cache misses without holding the lock used by briefings and polling.
func (c *Client) Week(ctx context.Context, from string) (Response, error) {
	if !c.cfg.Enabled {
		return Response{}, ErrDisabled
	}
	start, err := time.ParseInLocation(time.DateOnly, from, beijing)
	if err != nil || start.Year() == 0 || start.AddDate(0, 0, weekDays-1).Year() > 9999 {
		return Response{}, ErrInvalidDate
	}
	c.pageMu.Lock()
	defer c.pageMu.Unlock()
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if data, ok := c.weeks[from]; ok && time.Since(time.Unix(data.FetchedAt, 0)) < weekInterval {
		return data, nil
	}
	items, err := c.fetch(ctx, start, weekDays)
	if err != nil {
		return Response{}, err
	}
	now := time.Now().Unix()
	data := Response{Events: items, FetchedAt: now, WeekFetchedAt: now}
	if _, exists := c.weeks[from]; !exists && len(c.weeks) >= 32 {
		oldest := ""
		for key, page := range c.weeks {
			if oldest == "" || page.FetchedAt < c.weeks[oldest].FetchedAt {
				oldest = key
			}
		}
		delete(c.weeks, oldest)
	}
	c.weeks[from] = data
	return data, nil
}

func (c *Client) Status() string {
	if !c.cfg.Enabled {
		return "disabled"
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	data := c.data.withAge(time.Now())
	if data.Stale || data.WeekStale {
		return "error"
	}
	if data.FetchedAt == 0 {
		return "starting"
	}
	return "ok"
}

func (c *Client) Start(ctx context.Context) {
	if !c.cfg.Enabled {
		return
	}
	go func() {
		timer := time.NewTimer(0)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				timer.Reset(c.refresh(ctx, time.Now().In(beijing)))
			}
		}
	}()
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, beijing)
}

func (c *Client) refresh(ctx context.Context, now time.Time) time.Duration {
	c.mu.RLock()
	prev := c.data
	c.mu.RUnlock()
	start := midnight(now)
	weekAt := time.Unix(prev.WeekFetchedAt, 0)
	full := weekAt.Before(start) || now.Sub(weekAt) >= weekInterval
	from, days := start, 1
	if full {
		from, days = start.AddDate(0, 0, -weekDays), 2*weekDays+1
	}
	begin := time.Now()
	items, err := c.fetch(ctx, from, days)
	var weekErr error
	if full && err != nil && ctx.Err() == nil {
		// A missing adjacent date or page must not block today's releases.
		weekErr = err
		items, err = c.fetch(ctx, start, 1)
	}
	if ctx.Err() != nil {
		return time.Minute
	}
	if err != nil {
		c.mu.Lock()
		c.data.Stale = true
		if full {
			c.data.WeekStale = true
		}
		c.mu.Unlock()
		if c.health != nil {
			c.health.ReportFailure(ingest.CalendarProvider, err)
		}
		return time.Minute
	}
	data := Response{Events: items, FetchedAt: now.Unix(), WeekFetchedAt: prev.WeekFetchedAt, WeekStale: weekErr != nil}
	if full && weekErr == nil {
		data.WeekFetchedAt = data.FetchedAt
	} else {
		// The old snapshot may cover yesterday's window at Beijing midnight.
		first := start.AddDate(0, 0, -weekDays).Unix()
		last := start.AddDate(0, 0, weekDays+1).Unix()
		tomorrow := start.AddDate(0, 0, 1).Unix()
		data.Events = make([]Event, 0, len(prev.Events)+len(items))
		for _, e := range prev.Events {
			if e.Time >= first && e.Time < start.Unix() {
				data.Events = append(data.Events, e)
			}
		}
		data.Events = append(data.Events, items...)
		for _, e := range prev.Events {
			if e.Time >= tomorrow && e.Time < last {
				data.Events = append(data.Events, e)
			}
		}
	}
	c.mu.Lock()
	c.data = data
	c.mu.Unlock()
	if c.health != nil {
		c.health.ReportUsed(ingest.CalendarProvider, true)
		if weekErr != nil {
			c.health.ReportFailure(ingest.CalendarProvider, weekErr)
		} else {
			c.health.ReportSuccess(ingest.CalendarProvider, time.Since(begin))
		}
	}
	finished := time.Now().In(beijing)
	if finished.Day() != start.Day() {
		return 0
	}
	wait := nextRefresh(finished, data.Events)
	if weekErr != nil {
		return min(wait, time.Minute)
	}
	return wait
}

func nextRefresh(now time.Time, rows []Event) time.Duration {
	wait := min(15*time.Minute, midnight(now).AddDate(0, 0, 1).Sub(now))
	for _, e := range rows {
		until := time.Unix(e.Time, 0).Sub(now)
		if until < -10*time.Minute {
			continue
		}
		if until <= 5*time.Minute {
			return min(wait, 30*time.Second)
		}
		return min(wait, until-5*time.Minute)
	}
	return wait
}

type day struct {
	Date    string `json:"date"`
	HasMore string `json:"hasMore"`
	List    []row  `json:"list"`
	Total   *int   `json:"total"`
}

func (c *Client) page(from, to string, pn int) ([]day, error) {
	q := url.Values{
		"start_date": {from}, "end_date": {to}, "cate": {"economic_data"},
		"pn": {strconv.Itoa(pn)}, "rn": {"100"}, "finClientType": {"pc"},
	}
	res, err := baidu.GetAPI(c.http, c.cfg, "/sapi/v1/financecalendar", q)
	if err != nil {
		return nil, err
	}
	var data struct {
		Days []day `json:"calendarInfo"`
	}
	if err := json.Unmarshal(res.Result, &data); err != nil {
		return nil, err
	}
	return data.Days, nil
}

// Baidu paginates each date separately, using a zero-based page number.
func (c *Client) fetch(ctx context.Context, start time.Time, count int) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	days, err := c.page(start.Format(time.DateOnly), start.AddDate(0, 0, count-1).Format(time.DateOnly), 0)
	if err != nil {
		return nil, err
	}
	if len(days) != count {
		return nil, errors.New("incomplete calendar dates")
	}
	var rows []row
	for i, d := range days {
		if d.Date != start.AddDate(0, 0, i).Format(time.DateOnly) {
			return nil, errors.New("unexpected calendar date")
		}
		for pn := 1; d.HasMore == "1"; pn++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if pn > 10 {
				return nil, errors.New("too many calendar pages")
			}
			more, err := c.page(d.Date, d.Date, pn)
			if err != nil {
				return nil, err
			}
			if len(more) != 1 || more[0].Date != d.Date || len(more[0].List) == 0 {
				return nil, errors.New("incomplete calendar page")
			}
			d.List = append(d.List, more[0].List...)
			d.HasMore = more[0].HasMore
		}
		// Empty days may have a null list, but Baidu explicitly sends total=0.
		if (d.Total == nil && d.List == nil) || (d.Total != nil && len(d.List) < *d.Total) {
			return nil, errors.New("missing calendar rows")
		}
		for _, item := range d.List {
			if item.Date != d.Date || strings.TrimSpace(item.Title) == "" || strings.TrimSpace(item.Region) == "" {
				return nil, errors.New("invalid calendar row")
			}
		}
		rows = append(rows, d.List...)
	}
	return events(rows)
}
