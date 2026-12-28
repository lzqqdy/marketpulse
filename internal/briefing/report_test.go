package briefing

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lzqqdy/marketpulse/internal/ai/llm"
	"github.com/lzqqdy/marketpulse/internal/event"
	"github.com/lzqqdy/marketpulse/internal/marketdata"
	"github.com/lzqqdy/marketpulse/internal/marketdata/binance"
	"github.com/lzqqdy/marketpulse/internal/marketdata/calendar"
	"github.com/lzqqdy/marketpulse/internal/marketdata/expressnews"
	"github.com/lzqqdy/marketpulse/internal/marketdata/marketcenter"
	"github.com/lzqqdy/marketpulse/internal/portfolio"
)

func TestBeijingCutoffs(t *testing.T) {
	for input, want := range map[string]string{
		"2026-12-27T23:59:59Z": "2026-12-27 20:00",
		"2026-12-28T00:00:00Z": "2026-12-28 08:00",
		"2026-12-28T11:59:59Z": "2026-12-28 08:00",
		"2026-12-28T12:00:00Z": "2026-12-28 20:00",
	} {
		now, _ := time.Parse(time.RFC3339, input)
		if got := latestCutoff(now).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%s: got %s", input, got)
		}
	}
}

type testMarket struct {
	marketdata.MarketDataService
	end time.Time
}

func (m testMarket) KlinesContext(_ context.Context, _ string, _ string, _ int) (marketdata.KlineResponse, error) {
	var bars []binance.Candle
	for i := 13; i >= 0; i-- {
		bars = append(bars, binance.Candle{Time: m.end.Add(-time.Duration(i) * time.Hour).Unix(), Open: 100, Close: float64(126 - i), Closed: i != 0})
	}
	bars[0].Open = 500
	return marketdata.KlineResponse{Candles: bars}, nil
}
func (m testMarket) IndexKlinesContext(_ context.Context, _ string, _ string, _ int) (marketdata.KlineResponse, error) {
	return marketdata.KlineResponse{Candles: []binance.Candle{
		{Time: m.end.AddDate(0, 0, -1).Unix(), Close: 200, Closed: true},
		{Time: m.end.Unix(), Close: 210, Closed: true},
	}}, nil
}
func (m testMarket) ExpressNews(string, int, int, int) (expressnews.Response, error) {
	return expressnews.Response{}, nil
}
func (m testMarket) Calendar() (calendar.Response, error) {
	return calendar.Response{}, calendar.ErrUnavailable
}

func (m testMarket) MarketCenter(string) (marketcenter.CenterResponse, error) {
	return marketcenter.CenterResponse{FetchedAt: m.end.Unix(), ChgDiagram: marketcenter.ChgDiagram{Up: 100, Down: 400}}, nil
}

type staleMarket struct{ testMarket }

type calendarMarket struct {
	testMarket
	data calendar.Response
}

func (m calendarMarket) Calendar() (calendar.Response, error) { return m.data, nil }

func TestCalendarInBriefing(t *testing.T) {
	end := time.Date(2026, 12, 31, 20, 0, 0, 0, beijing)
	at := func(h int) int64 { return end.Add(time.Duration(h) * time.Hour).Unix() }
	source := calendarMarket{data: calendar.Response{FetchedAt: at(0), Events: []calendar.Event{
		{Time: at(-1), Title: "已过期", Importance: 3},
		{Time: at(0), Title: "PMI", Importance: 2},
		{Time: at(1), Title: "PPI", Importance: 2},
		{Time: at(2), Title: "GDP", Importance: 2},
		{Time: at(6), Title: "美联储利率决议", Importance: 3},
		{Time: at(12), Title: "下一期", Importance: 3},
	}}}
	s := Service{market: &source}
	items := s.upcoming(end)
	if len(items) != 3 || items[0].Title != "PMI" || items[1].Title != "PPI" || items[2].Title != "美联储利率决议" {
		t.Fatalf("wrong priority or window: %+v", items)
	}
	_, body := digest(Report{Issue: Issue{Edition: "evening", Cutoff: end.Unix()}, Calendar: items}, nil, false)
	if !strings.Contains(body, "今晚关注") || !strings.Contains(body, "次日 02:00 美联储利率决议") {
		t.Fatal(body)
	}
	source.data.WeekStale = true
	if got := s.upcoming(end); len(got) != 3 || got[2].Title != "GDP" {
		t.Fatalf("expected only fresh same-day events: %+v", got)
	}
	source.data.Stale = true
	if len(s.upcoming(end)) != 0 {
		t.Fatal("stale events in report")
	}
	source.data.WeekStale = false
	if got := s.upcoming(end); len(got) != 1 || got[0].Title != "美联储利率决议" {
		t.Fatalf("expected only the fresh next-day event: %+v", got)
	}
	source.data.Stale = false
	source.data.FetchedAt = at(12)
	if len(s.upcoming(end)) != 0 {
		t.Fatal("backfilled a past report with a later calendar")
	}
	if got := s.upcoming(end.Add(12 * time.Hour)); len(got) != 1 || got[0].Title != "下一期" {
		t.Fatalf("morning: %+v", got)
	}
}

func (m staleMarket) IndexKlinesContext(ctx context.Context, id, interval string, limit int) (marketdata.KlineResponse, error) {
	rows, err := m.testMarket.IndexKlinesContext(ctx, id, interval, limit)
	rows.Source = "eastmoney_cache_stale"
	return rows, err
}

func TestStaleDailyBarNeverBecomesClosingPrice(t *testing.T) {
	end := time.Date(2026, 12, 28, 20, 0, 0, 0, beijing)
	s := Service{market: staleMarket{testMarket{end: end}}}
	got := s.collect(context.Background(), end)
	if len(got.Quotes) != 2 || got.Breadth != nil || got.Quotes[0].ID != "BTC" || got.Quotes[1].ID != "ETH" {
		t.Fatalf("unexpected stale closing data: %+v", got)
	}
}

func TestWindowsAndClosedSessions(t *testing.T) {
	end := time.Date(2026, 12, 28, 20, 0, 0, 0, beijing)
	m := testMarket{end: end}
	s := Service{market: m}
	f := s.collect(context.Background(), end)
	if len(f.Quotes) != 5 || f.Quotes[0].Change != 25 || f.Quotes[2].Session != "2026-12-28" || f.Breadth == nil || f.Breadth.Down != 400 {
		t.Fatalf("bad evening: %+v", f)
	}
	morning := s.collect(context.Background(), end.Add(-12*time.Hour))
	if morning.Breadth != nil || len(morning.Quotes) != 0 {
		t.Fatalf("weekend or incomplete series incorrectly included: %+v", morning)
	}
	stock, _ := m.IndexKlinesContext(context.Background(), "", "", 0)
	if q := sessionQuote("ixic", stock.Candles, end.Add(36*time.Hour)); q.ID != "" {
		t.Fatal("repeated a stale close")
	}
	if q := sessionQuote("ixic", stock.Candles, end.Add(12*time.Hour)); q.Session != "2026-12-28" {
		t.Fatal("missing previous US session")
	}
	data, _ := m.KlinesContext(context.Background(), "BTC", "1h", 30)
	data.Candles[12].Closed = false
	if q := cryptoQuote("BTC", data.Candles, end); q.ID != "" {
		t.Fatal("included unclosed bar")
	}
	if q := cryptoQuote("BTC", data.Candles[2:], end); q.ID != "" {
		t.Fatal("included incomplete window")
	}
}

type testEvents struct{ event.Service }

func (testEvents) Get(context.Context, string) (*event.MarketEvent, error) {
	return &event.MarketEvent{}, nil
}

func (testEvents) List(_ context.Context, f event.ListFilter) (event.ListResult, error) {
	return event.ListResult{Items: []event.MarketEvent{
		{ID: "start", StartTime: *f.Start, Symbols: []string{"ETH"}, PeakScore: 1},
		{ID: "late", StartTime: *f.End, PeakScore: 99},
		{ID: "changed", StartTime: *f.Start, UpdatedAt: f.End.Add(time.Second), PeakScore: 100},
		{ID: "peak", StartTime: f.Start.Add(time.Hour), PeakScore: 80},
	}}, nil
}

func TestMomentsRespectCutoffAndRank(t *testing.T) {
	end := latestCutoff(time.Now())
	s := Service{market: testMarket{end: end}, events: testEvents{}}
	events := s.collect(context.Background(), end).Events
	if len(events) != 2 || events[0].ID != "peak" || events[1].Symbol != "ETH" {
		t.Fatalf("%+v", events)
	}
}

type crossingEvent struct {
	event.Service
	cutoff time.Time
}

func (e crossingEvent) List(context.Context, event.ListFilter) (event.ListResult, error) {
	return event.ListResult{Items: []event.MarketEvent{
		{ID: "crossing", StartTime: e.cutoff.Add(-2 * time.Minute), UpdatedAt: e.cutoff.Add(2 * time.Second), Title: "post-cutoff", Description: "post-cutoff", PeakScore: 100, Symbols: []string{"ETH"}},
		{ID: "stronger", StartTime: e.cutoff.Add(-1 * time.Hour), PeakScore: 90},
	}}, nil
}

func (e crossingEvent) Get(context.Context, string) (*event.MarketEvent, error) {
	return &event.MarketEvent{Signals: []event.EventSignal{
		{SignalType: event.SignalPriceSpike, Timestamp: e.cutoff.Add(-2 * time.Minute), Symbol: "ETH", ChangePct: 2, Window: "5m"},
		{SignalType: event.SignalVolumeSpike, Timestamp: e.cutoff, Symbol: "ETH", Ratio: 9},
		{SignalType: event.SignalPriceDrop, Timestamp: e.cutoff.Add(2 * time.Second), Symbol: "ETH", ChangePct: -10},
	}}, nil
}

func TestCrossingEventUsesOnlyPriorSignalsOnce(t *testing.T) {
	end := time.Date(2026, 12, 28, 8, 0, 0, 0, beijing)
	s := Service{market: testMarket{end: end}, events: crossingEvent{cutoff: end}}
	got := s.collect(context.Background(), end).Events
	if len(got) != 2 || got[0].ID != "stronger" || got[1].ID != "crossing" || got[1].Title != "加密价格快速上涨" ||
		got[1].Description != "ETH 5m 2.0%" || got[1].Time != end.Add(-2*time.Minute).Unix() {
		t.Fatalf("wrong event or later data included: %+v", got)
	}
	if next := s.collect(context.Background(), end.Add(12*time.Hour)).Events; len(next) != 0 {
		t.Fatalf("repeated events: %+v", next)
	}
}

func TestHeadlines(t *testing.T) {
	items := []expressnews.NewsItem{
		{Title: "after", PublishTime: 100}, {Title: "before", PublishTime: 49},
		{Title: "测  试！", PublishTime: 98}, {Title: "测试", PublishTime: 60, Important: true, ThirdURL: "javascript:alert(1)"},
		{Title: "another", PublishTime: 50, Provider: "source", ThirdURL: "https://example.com/1"},
	}
	got := headlines(items, 50, 100)
	if len(got) != 2 || got[0].Title != "测试" || got[0].URL != "" || got[1].URL == "" {
		t.Fatalf("%+v", got)
	}
}

func TestSummaryOnlyReceivesPublicFacts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "BTC") || strings.Contains(string(raw), "123456") || strings.Contains(string(raw), "personal") {
			t.Errorf("unexpected summary input %s", raw)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"市场摘要"}}]}`)
	}))
	defer server.Close()
	client := llm.New(server.URL, "test", "test", time.Second)
	r := Report{Facts: Facts{Quotes: []Quote{{ID: "BTC"}}}, Personal: &Personal{Total: 123456}}
	if got := summarize(context.Background(), client, r.Issue, r.Facts); got != "市场摘要" {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if summarize(ctx, client, r.Issue, r.Facts) != "" || summarize(ctx, nil, r.Issue, r.Facts) != "" {
		t.Fatal("expected data-only fallback")
	}
}

type testPortfolio struct {
	portfolio.Service
	missing, baseline bool
}

func (a testPortfolio) GetHoldings(context.Context, int64) (portfolio.HoldingsResult, error) {
	return portfolio.HoldingsResult{Holdings: []portfolio.HoldingView{{Symbol: "ETH", ValueCny: 123456, ChangeCny: 1234.56, Missing: a.missing}}}, nil
}
func (a testPortfolio) ListSnapshots(_ context.Context, _ int64, q portfolio.ListSnapshotsQuery) (portfolio.ListSnapshotsResult, error) {
	if !a.baseline {
		return portfolio.ListSnapshotsResult{}, nil
	}
	return portfolio.ListSnapshotsResult{Items: []portfolio.Snapshot{{Date: q.From, TotalValueCny: 100000}}}, nil
}

type mixedPortfolio struct{ testPortfolio }

func (mixedPortfolio) GetHoldings(context.Context, int64) (portfolio.HoldingsResult, error) {
	return portfolio.HoldingsResult{Holdings: []portfolio.HoldingView{
		{Symbol: "ETH", AssetType: portfolio.AssetTypeCrypto, ValueCny: 100, ChangeCny: 2},
		{Symbol: "AAPL", AssetType: portfolio.AssetTypeAlpha, ValueCny: 100, ChangeCny: -3},
	}}, nil
}

func TestHoldingPeriods(t *testing.T) {
	s := Service{portfolio: mixedPortfolio{}}
	got, err := s.PersonalSnapshot(context.Background(), 1)
	if err != nil || got == nil || len(got.Movers) != 2 || got.Movers[0].Period != "24h" || got.Movers[1].Period != "day" {
		t.Fatalf("%+v %v", got, err)
	}
	_, body := digest(Report{}, got, false)
	if !strings.Contains(body, "AAPL 24 小时 -3.00%") || !strings.Contains(body, "ETH 日内 +2.00%") {
		t.Fatal(body)
	}
}

func TestPrivateValuationAndDigest(t *testing.T) {
	s := Service{portfolio: testPortfolio{}}
	p, err := s.PersonalSnapshot(context.Background(), 1)
	if err != nil || p == nil || p.Delta != nil || p.Percent != nil {
		t.Fatalf("absent baseline %+v", p)
	}
	s.portfolio = testPortfolio{missing: true}
	if p, _ := s.PersonalSnapshot(context.Background(), 1); p != nil {
		t.Fatal("used partial valuation")
	}
	s.portfolio = testPortfolio{baseline: true}
	p, err = s.PersonalSnapshot(context.Background(), 1)
	if err != nil || p == nil || p.Delta == nil || *p.Delta != 23456 {
		t.Fatalf("delta %+v", p)
	}
	_, hidden := digest(Report{}, p, false)
	_, visible := digest(Report{}, p, true)
	if strings.Contains(hidden, "123456") || strings.Contains(hidden, "23456") || !strings.Contains(hidden, "23.46%") || !strings.Contains(visible, "123456.00") {
		t.Errorf("bad privacy: %s / %s", hidden, visible)
	}
}
