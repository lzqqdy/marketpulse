package marketcenter

import (
	"testing"
	"time"
)

func TestSessionBoundaries(t *testing.T) {
	const layout = "2006-01-02 15:04"
	for _, tc := range []struct{ market, now, state, next, at string }{
		{MarketAB, "2026-12-29 09:15", "closed", "open", "2026-12-29 09:30"},
		{MarketAB, "2026-12-29 09:30", "open", "pause", "2026-12-29 11:30"},
		{MarketAB, "2026-12-29 11:30", "break", "resume", "2026-12-29 13:00"},
		{MarketAB, "2026-12-29 13:00", "open", "close", "2026-12-29 15:00"},
		{MarketAB, "2026-12-31 15:00", "closed", "open", "2027-01-04 09:30"},
		{MarketAB, "2027-02-04 15:00", "closed", "open", "2027-02-15 09:30"},
		{MarketHK, "2026-12-29 11:30", "open", "pause", "2026-12-29 12:00"},
		{MarketHK, "2026-12-29 12:00", "break", "resume", "2026-12-29 13:00"},
		{MarketHK, "2026-12-31 11:30", "open", "close", "2026-12-31 12:00"},
		{MarketHK, "2026-12-31 12:00", "closed", "open", "2027-01-04 09:30"},
		{MarketUS, "2026-12-29 21:30", "closed", "open", "2026-12-29 22:30"},
		{MarketUS, "2026-12-30 01:15", "open", "close", "2026-12-30 05:00"},
		{MarketUS, "2026-07-04 00:00", "closed", "open", "2026-07-06 21:30"},
		{MarketUS, "2026-07-07 02:00", "open", "close", "2026-07-07 04:00"},
		{MarketUS, "2026-03-07 05:00", "closed", "open", "2026-03-09 21:30"},
		{MarketUS, "2026-10-31 04:00", "closed", "open", "2026-11-02 22:30"},
		{MarketUS, "2026-11-28 01:00", "open", "close", "2026-11-28 02:00"},
	} {
		t.Run(tc.market+tc.now, func(t *testing.T) {
			now, err := time.ParseInLocation(layout, tc.now, eastAsia)
			if err != nil {
				t.Fatal(err)
			}
			s := SessionAt(tc.market, now.UTC())
			at := time.UnixMilli(s.At).In(eastAsia).Format(layout)
			if s.State != tc.state || s.Next != tc.next || at != tc.at {
				t.Fatalf("got %s %s %s, want %s %s %s", s.State, s.Next, at, tc.state, tc.next, tc.at)
			}
			if MarketActiveForMarket(tc.market, now) != (tc.state == "open") {
				t.Fatal("market center status disagrees with clock")
			}
		})
	}
}

func TestNoProjectedOpenOutsideCalendar(t *testing.T) {
	if s := SessionAt(MarketAB, time.Date(2099, 1, 5, 10, 0, 0, 0, eastAsia)); s.State != "unknown" || s.At != 0 {
		t.Fatalf("unverified countdown: %+v", s)
	}
}
