package calendar

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lzqqdy/marketpulse/internal/marketdata/ingest/baidu"
)

func TestHeadlineIndicators(t *testing.T) {
	const date = "2026-12-10"
	sample := func(title string) row {
		return row{Date: date, Time: "21:30", Region: "美国", Title: "美国11月" + title, FormerVal: "0.000000", IndicateVal: "-0.1", PubVal: "未公布"}
	}
	monthly := sample("CPI:1982-1984年=100:季调:环比(%)")
	core := sample("核心CPI:1982-1984年=100:非季调:当期同比(%)")
	core.PubVal = "2.900000"
	early := row{Date: date, Time: "03:00", Region: "美国", Title: "美国12月联邦基金目标利率上限(%)", PubVal: "4.250000"}
	got, err := events([]row{monthly, core, monthly, early,
		sample("CPI:1982-1984年=100:能源:非季调:当期同比(%)"),
		sample("CPI:1982-1984年=100:非季调:环比(%)"),
		sample("初请失业金人数:4周移动平均:季调(万人)"),
		sample("私营企业非农就业人数变动(万)"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Time != time.Date(2026, 12, 9, 19, 0, 0, 0, time.UTC).Unix() || got[0].Indicators[0].Actual != "4.25%" {
		t.Fatalf("wrong date or indicator selection: %+v", got)
	}
	cpi := got[1]
	if cpi.Importance != 3 || len(cpi.Indicators) != 2 || cpi.Indicators[0] != (Indicator{"CPI 环比", "0%", "-0.1%", ""}) || cpi.Indicators[1].Actual != "2.9%" {
		t.Fatalf("unexpected CPI data: %+v", cpi)
	}
}

func TestCPIAdjustmentIsIndependentOfOrder(t *testing.T) {
	// Baidu, 2026-09-11: the non-adjusted monthly rate arrived first.
	raw := row{Date: "2026-09-11", Time: "20:30", Region: "美国", Title: "美国8月CPI月率未季调(%)", FormerVal: "-0.01", PubVal: "0.32"}
	adjusted := row{Date: raw.Date, Time: raw.Time, Region: raw.Region, Title: "美国8月CPI月率季调后(%)", FormerVal: "0.1", IndicateVal: "0.4", PubVal: "0.4"}
	for _, actual := range []string{"0.4%", ""} {
		if actual == "" {
			adjusted.PubVal = "未公布"
		}
		for _, input := range [][]row{{raw, adjusted}, {adjusted, raw}} {
			got, err := events(input)
			want := Indicator{"CPI 环比", "0.1%", "0.4%", actual}
			if err != nil || len(got) != 1 || len(got[0].Indicators) != 1 || got[0].Indicators[0] != want {
				t.Fatalf("mixed CPI series: %+v, %v", got, err)
			}
		}
	}
}

func TestBaiduGDPAndPCE(t *testing.T) {
	sample := func(title string) row {
		return row{Date: "2026-11-25", Time: "21:30", Region: "美国", Title: "美国" + title + "(%)", PubVal: "0.3"}
	}
	got, err := events([]row{
		sample("第三季度实际GDP:修正值:环比折年率"),
		sample("第三季度GDP价格指数季率修正值"),
		sample("第三季度GDP隐性平减指数季率-季调后修正值"),
		sample("10月核心个人消费支出物价指数:当期同比"),
		sample("10月核心个人消费支出物价指数:环比"),
		sample("10月个人消费支出物价指数:环比"),
		sample("10月PCE物价指数年率"),
		sample("10月达拉斯联储PCE指数"),
	})
	if err != nil || len(got) != 2 || got[0].Title != "美国 10月 PCE" || len(got[0].Indicators) != 4 ||
		got[1].Title != "美国 第三季度 GDP" || len(got[1].Indicators) != 1 {
		t.Fatalf("unexpected calendar: %+v %v", got, err)
	}
	for i, name := range []string{"核心PCE 同比", "核心PCE 环比", "PCE 环比", "PCE 同比"} {
		if item := got[0].Indicators[i]; item.Name != name || item.Actual != "0.3%" {
			t.Fatalf("expected %s, got %+v", name, item)
		}
	}
	for _, title := range []string{"实际GDP:初值:环比折年率", "实际GDP:终值:环比折年率", "实际GDP年化季率终值", "GDP年率-单季度"} {
		if group, _, _, _ := classify("美国", title); group != "GDP" {
			t.Errorf("missed %s", title)
		}
	}
}

type healthLog struct {
	successes, failures int
	used                bool
}

func (h *healthLog) ReportSuccess(_ string, _ time.Duration) { h.successes++ }
func (h *healthLog) ReportFailure(_ string, _ error)         { h.failures++ }
func (h *healthLog) ReportUsed(name string, used bool)       { h.used = name == "baidu_calendar" && used }
func (h *healthLog) ReportDisabled(string)                   {}

func sampleDay(date string, rows ...row) day {
	total := len(rows)
	return day{Date: date, List: rows, Total: &total}
}

func TestRefreshCalendar(t *testing.T) {
	now := time.Now().In(beijing).Truncate(time.Second)
	today := midnight(now)
	date := today.Format(time.DateOnly)
	firstDate := today.AddDate(0, 0, -7).Format(time.DateOnly)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		full := q.Get("start_date") == firstDate && q.Get("end_date") == today.AddDate(0, 0, 7).Format(time.DateOnly)
		if r.URL.Path != "/sapi/v1/financecalendar" || q.Get("cate") != "economic_data" || (!full && (q.Get("start_date") != date || q.Get("end_date") != date)) {
			t.Errorf("bad query %s", r.URL)
		}
		china := row{Region: "中国", Title: "中国12月官方制造业PMI", Date: date, Time: "09:30", FormerVal: "49.4", PubVal: "未公布"}
		days := []day{sampleDay(date, china)}
		switch {
		case full:
			days = nil
			for i := -7; i <= 7; i++ {
				d := today.AddDate(0, 0, i).Format(time.DateOnly)
				item := china
				item.Date = d
				days = append(days, sampleDay(d, item))
			}
			days[7].HasMore = "1"
			*days[7].Total = 2
		case q.Get("pn") == "1":
			days[0].List[0].Title = "中国12月官方非制造业PMI"
		default:
			days[0].List[0].PubVal = "50"
		}
		payload, _ := json.Marshal(days)
		fmt.Fprintf(w, `{"ResultCode":"0","Result":{"calendarInfo":%s}}`, payload)
	}))
	defer server.Close()
	h := &healthLog{}
	c := NewClient(baidu.Config{Enabled: true, BaseURL: server.URL}, h)
	if _, err := c.Snapshot(); err != ErrUnavailable {
		t.Fatalf("cold cache: %v", err)
	}
	ctx := context.Background()
	c.refresh(ctx, now)
	first, err := c.Snapshot()
	if err != nil || len(first.Events) != 15 || len(first.Events[7].Indicators) != 2 || !h.used || h.successes != 1 {
		t.Fatalf("week: %+v %v %+v", first, err, h)
	}
	c.refresh(ctx, now)
	second, _ := c.Snapshot()
	if len(second.Events) != 15 || second.Events[7].Indicators[0].Actual != "50" || first.Events[7].Indicators[0].Actual != "" {
		t.Fatalf("snapshot replacement: %+v", second)
	}
	for i, e := range second.Events {
		if e.Time != today.AddDate(0, 0, i-7).Add(9*time.Hour+30*time.Minute).Unix() {
			t.Fatalf("wrong event on day %d: %+v", i, e)
		}
	}
	server.Close()
	c.refresh(ctx, now)
	last, _ := c.Snapshot()
	if !last.Stale || last.FetchedAt != second.FetchedAt || len(last.Events) != 15 || h.failures != 1 || h.successes != 2 {
		t.Fatalf("stale cache/health: %+v %+v", last, h)
	}
	disabled := NewClient(baidu.Config{}, nil)
	if _, err := disabled.Snapshot(); err != ErrDisabled || disabled.Status() != "disabled" {
		t.Fatal("disabled calendar")
	}
}

func TestFutureFailureKeepsTodayLive(t *testing.T) {
	now := time.Now().In(beijing).Truncate(time.Second)
	start := midnight(now)
	date := start.Format(time.DateOnly)
	var weekly, daily atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		pmi := row{Date: date, Time: "09:30:00", Region: "中国", Title: "中国12月官方制造业PMI", PubVal: "51"}
		days := []day{sampleDay(date, pmi)}
		if q.Get("start_date") == q.Get("end_date") {
			daily.Add(1)
		} else {
			days = nil
			for i := -7; i <= 7; i++ {
				days = append(days, sampleDay(start.AddDate(0, 0, i).Format(time.DateOnly)))
			}
			days[7] = sampleDay(date, pmi)
			if weekly.Add(1) <= 2 {
				*days[14].Total = 1 // The last day's rows are missing.
			}
		}
		payload, _ := json.Marshal(days)
		fmt.Fprintf(w, `{"ResultCode":"0","Result":{"calendarInfo":%s}}`, payload)
	}))
	defer server.Close()
	h := &healthLog{}
	c := NewClient(baidu.Config{Enabled: true, BaseURL: server.URL}, h)
	ctx := context.Background()
	c.refresh(ctx, now)
	cold, err := c.Snapshot()
	if err != nil || cold.Stale || !cold.WeekStale || cold.WeekFetchedAt != 0 || len(cold.Events) != 1 {
		t.Fatalf("cold fallback: %+v %v", cold, err)
	}
	previous := now.Add(-7 * time.Hour).Unix()
	c.data.FetchedAt = now.Add(-time.Minute).Unix()
	c.data.WeekFetchedAt = previous
	c.data.Events = []Event{{Time: now.Unix(), Title: "old"}, {Time: start.Add(26 * time.Hour).Unix(), Title: "tomorrow"}}
	c.refresh(ctx, now)
	got, _ := c.Snapshot()
	if got.Stale || !got.WeekStale || got.WeekFetchedAt != previous || got.FetchedAt != now.Unix() ||
		len(got.Events) != 2 || got.Events[0].Time != start.Add(9*time.Hour+30*time.Minute).Unix() ||
		got.Events[0].Indicators[0].Actual != "51" || got.Events[1].Title != "tomorrow" {
		t.Fatalf("unexpected fallback: %+v", got)
	}
	if daily.Load() != 2 || c.Status() != "error" || h.failures != 2 || h.successes != 0 || !h.used {
		t.Fatalf("daily requests=%d, health=%+v", daily.Load(), h)
	}
	c.refresh(ctx, now)
	got, _ = c.Snapshot()
	if got.Stale || got.WeekStale || got.WeekFetchedAt != got.FetchedAt || len(got.Events) != 1 || c.Status() != "ok" || h.successes != 1 {
		t.Fatalf("recovery: %+v %+v", got, h)
	}
}

func TestWeekPagingIsCachedOutsideLiveSnapshot(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		q := r.URL.Query()
		start, err := time.Parse(time.DateOnly, q.Get("start_date"))
		if err != nil || q.Get("end_date") != start.AddDate(0, 0, 6).Format(time.DateOnly) {
			t.Errorf("expected exactly 7 days: %s", r.URL)
		}
		var days []day
		for i := 0; i < 7; i++ {
			d := start.AddDate(0, 0, i).Format(time.DateOnly)
			days = append(days, sampleDay(d, row{Date: d, Time: "09:30", Region: "中国", Title: "中国官方制造业PMI"}))
		}
		payload, _ := json.Marshal(days)
		fmt.Fprintf(w, `{"ResultCode":"0","Result":{"calendarInfo":%s}}`, payload)
	}))
	defer server.Close()
	h := &healthLog{}
	c := NewClient(baidu.Config{Enabled: true, BaseURL: server.URL}, h)
	ctx := context.Background()
	if _, err := c.Week(ctx, "2026-02-30"); err != ErrInvalidDate {
		t.Fatalf("bad date accepted: %v", err)
	}
	for _, start := range []string{"2026-12-28", "2027-01-04", "2026-12-28"} {
		page, err := c.Week(ctx, start)
		if err != nil || len(page.Events) != 7 || time.Unix(page.Events[0].Time, 0).In(beijing).Format(time.DateOnly) != start {
			t.Fatalf("bad page: %+v %v", page, err)
		}
	}
	if _, err := c.Snapshot(); err != ErrUnavailable || requests.Load() != 2 || h.successes != 0 {
		t.Fatalf("paging affected live polling: %v %d %+v", err, requests.Load(), h)
	}
}

func TestInvalidCalendarPreservesSnapshotButEmptyDayClearsIt(t *testing.T) {
	now := time.Now().In(beijing).Truncate(time.Second)
	date := now.Format(time.DateOnly)
	for _, tt := range []struct {
		name  string
		day   day
		valid bool
	}{
		{"invalid time", sampleDay(date, row{Date: date, Time: "25:00", Region: "美国", Title: "美国8月CPI月率季调后(%)"}), false},
		{"missing region", sampleDay(date, row{Date: date, Time: "21:30", Title: "美国8月CPI月率季调后(%)"}), false},
		{"missing fields", day{Date: date}, false},
		{"empty weekend", sampleDay(date), true},
		{"unrelated row", sampleDay(date, row{Date: date, Region: "美国", Title: "其他指标", Time: "待定"}), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				payload, _ := json.Marshal(tt.day)
				fmt.Fprintf(w, `{"ResultCode":"0","Result":{"calendarInfo":[%s]}}`, payload)
			}))
			defer server.Close()
			h := &healthLog{}
			c := NewClient(baidu.Config{Enabled: true, BaseURL: server.URL}, h)
			old := now.Add(-time.Minute).Unix()
			c.data = Response{FetchedAt: old, WeekFetchedAt: now.Unix(), Events: []Event{{Time: now.Unix(), Title: "old"}}}
			c.refresh(context.Background(), now)
			got, err := c.Snapshot()
			if err != nil {
				t.Fatal(err)
			}
			if tt.valid {
				if got.Stale || len(got.Events) != 0 || h.successes != 1 || got.FetchedAt != now.Unix() {
					t.Fatalf("valid empty result: %+v %+v", got, h)
				}
			} else if !got.Stale || got.WeekStale || got.FetchedAt != old || len(got.Events) != 1 || got.Events[0].Title != "old" || h.failures != 1 {
				t.Fatalf("bad response replaced good data: %+v %+v", got, h)
			}
		})
	}
}

func TestCalendarStatusFollowsSnapshotAge(t *testing.T) {
	c := NewClient(baidu.Config{Enabled: true}, nil)
	c.data = Response{FetchedAt: time.Now().Add(-31 * time.Minute).Unix(), WeekFetchedAt: time.Now().Unix()}
	got, err := c.Snapshot()
	if err != nil || !got.Stale || got.WeekStale || c.Status() != "error" {
		t.Fatalf("expired snapshot: %+v %v %s", got, err, c.Status())
	}
}

func TestRefreshWindows(t *testing.T) {
	now := time.Date(2026, 12, 31, 21, 20, 0, 0, beijing)
	for delta, want := range map[time.Duration]time.Duration{time.Hour: 15 * time.Minute, 10 * time.Minute: 5 * time.Minute, time.Minute: 30 * time.Second, -time.Minute: 30 * time.Second, -11 * time.Minute: 15 * time.Minute} {
		if got := nextRefresh(now, []Event{{Time: now.Add(delta).Unix()}}); got != want {
			t.Errorf("until=%s got=%s want=%s", delta, got, want)
		}
	}
	if nextRefresh(now.Add(159*time.Minute), nil) != time.Minute {
		t.Fatal("missed Beijing midnight")
	}
}
