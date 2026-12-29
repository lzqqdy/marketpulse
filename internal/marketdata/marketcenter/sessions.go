package marketcenter

import (
	"slices"
	"time"
	_ "time/tzdata" // Include New York DST rules in minimal deployment images.
)

// Regular equity sessions, independent of the wider quote polling windows.
// At is the next trading boundary in Unix milliseconds, or zero outside calendar coverage.
type Session struct {
	State string `json:"state"`
	Next  string `json:"next,omitempty"`
	At    int64  `json:"at,omitempty"`
}

type calendar struct {
	closed []int // MMDD, weekends excluded
	short  []int
}

// Update from the annual exchange notices before the last covered trading day.
var calendars = map[string]map[int]calendar{
	// SSE 2025-12-22 and 2026-12-23: https://www.sse.com.cn/disclosure/dealinstruc/closed/
	MarketAB: {
		2026: {closed: []int{101, 102, 216, 217, 218, 219, 220, 223, 406, 501, 504, 505, 619, 925, 1001, 1002, 1005, 1006, 1007}},
		2027: {closed: []int{101, 205, 208, 209, 210, 211, 212, 405, 503, 504, 505, 609, 915, 1001, 1004, 1005, 1006, 1007}},
	},
	// SEHK CT/075/25 and CT/077/26, securities market (not Stock Connect).
	MarketHK: {
		2026: {closed: []int{101, 217, 218, 219, 403, 406, 407, 501, 525, 619, 701, 1001, 1019, 1225}, short: []int{216, 1224, 1231}},
		2027: {closed: []int{101, 208, 209, 326, 329, 405, 513, 609, 701, 916, 1001, 1008, 1227}, short: []int{205, 1224, 1231}},
	},
	// NYSE core trading: https://www.nyse.com/trade/hours-calendars
	MarketUS: {
		2026: {closed: []int{101, 119, 216, 403, 525, 619, 703, 907, 1126, 1225}, short: []int{1127, 1224}},
		2027: {closed: []int{101, 118, 215, 326, 531, 618, 705, 906, 1125, 1224}, short: []int{1126}},
	},
}

var (
	eastAsia   = time.FixedZone("UTC+8", 8*3600)
	newYork, _ = time.LoadLocation("America/New_York")
)

// SessionAt works in exchange-local dates, including when the US session
// straddles Beijing midnight or the next opening has a different UTC offset.
func SessionAt(market string, now time.Time) Session {
	zone := eastAsia
	if market == MarketUS {
		zone = newYork
	}
	unknown := Session{State: "unknown"}
	if zone == nil {
		return unknown
	}
	for day := now.In(zone); ; day = day.AddDate(0, 0, 1) {
		y, m, d := day.Date()
		cal, ok := calendars[market][y]
		if !ok {
			return unknown
		}
		date := int(m)*100 + d
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday || slices.Contains(cal.closed, date) {
			continue
		}
		at := func(hour, minute int) time.Time { return time.Date(y, m, d, hour, minute, 0, 0, zone) }
		open := at(9, 30)
		if now.Before(open) {
			return Session{State: "closed", Next: "open", At: open.UnixMilli()}
		}
		closeAt := at(16, 0)
		short := slices.Contains(cal.short, date)
		if market == MarketUS {
			if short {
				closeAt = at(13, 0)
			}
		} else if short {
			closeAt = at(12, 0)
		} else {
			pause := at(12, 0)
			if market == MarketAB {
				pause, closeAt = at(11, 30), at(15, 0)
			}
			if now.Before(pause) {
				return Session{State: "open", Next: "pause", At: pause.UnixMilli()}
			}
			if resume := at(13, 0); now.Before(resume) {
				return Session{State: "break", Next: "resume", At: resume.UnixMilli()}
			}
		}
		if now.Before(closeAt) {
			return Session{State: "open", Next: "close", At: closeAt.UnixMilli()}
		}
	}
}
