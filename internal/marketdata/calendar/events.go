// Package calendar keeps a shared, read-only view of Baidu's economic calendar.
package calendar

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

var beijing = time.FixedZone("Asia/Shanghai", 8*3600)

type Event struct {
	Time       int64       `json:"time"`
	Title      string      `json:"title"`
	Importance int         `json:"importance"`
	Indicators []Indicator `json:"indicators"`
}

type Indicator struct {
	Name     string `json:"name"`
	Previous string `json:"previous"`
	Forecast string `json:"forecast"`
	Actual   string `json:"actual"`
}

type row struct {
	Date, Time, Region, Title      string
	FormerVal, IndicateVal, PubVal string
}

// Match the complete indicator after the reporting period, so e.g. services
// CPI, private payrolls and four-week averages cannot replace headline data.
var period = regexp.MustCompile(`^(?:截至)?((?:[0-9]{4}年)?(?:[0-9]{1,2}月(?:[0-9]{1,2}日)?|第[一二三四1-4]季度))(?:当周)?`)
var inflation = regexp.MustCompile(`^(核心)?(CPI|PPI|PCE)(?:物价指数)?(?::[0-9年=-]+)?(?::(?:非季调|季调))?:?(当期同比|同比|环比|年率|月率)(?:未季调|季调后)?$`)
var gdpRate = regexp.MustCompile(`^(?:实际)?GDP(?:(?:年化季率|季率|年率|同比|环比|增长率)(?:初值|修正值|终值|-单季度|-年初至今)?|:(?:初值|修正值|终值):环比折年率)$`)
var punctuation = strings.NewReplacer("：", ":", "（", "(")

func classify(region, name string) (group, label, unit string, stars int) {
	name = strings.Replace(name, "个人消费支出物价指数", "PCE", 1)
	if m := inflation.FindStringSubmatch(name); m != nil {
		monthly := m[3] == "环比" || m[3] == "月率"
		// Baidu publishes both 月率未季调 and 月率季调后 for the same US CPI release.
		unadjustedCPI := region == "美国" && m[2] == "CPI" && strings.HasSuffix(name, "未季调")
		if monthly && (strings.Contains(name, ":非季调:") || unadjustedCPI) {
			return
		}
		if region == "中国" && m[2] == "PCE" {
			return
		}
		group, stars = m[2], 2
		if region == "美国" && group != "PPI" {
			stars = 3
		}
		label = m[1] + group + " 同比"
		if monthly {
			label = m[1] + group + " 环比"
		}
		return group, label, "%", stars
	}
	if strings.HasSuffix(name, "PMI") && !strings.ContainsAny(name, ":：") {
		label = strings.TrimSuffix(name, "PMI")
		group = "PMI"
		for _, source := range []string{"官方", "RatingDog", "ISM", "标普全球", "芝加哥"} {
			if strings.HasPrefix(label, source) {
				group = source + " PMI"
				label = strings.TrimPrefix(label, source)
				break
			}
		}
		if label == "" {
			label = "PMI"
		}
		return group, label, "", 2
	}
	if gdpRate.MatchString(name) {
		return "GDP", name, "%", 2
	}
	if region == "中国" {
		switch name {
		case "一年期贷款市场报价利率LPR", "1年期贷款市场报价利率LPR":
			return "LPR", "1 年期", "%", 2
		case "五年期贷款市场报价利率LPR", "5年期贷款市场报价利率LPR", "五年期以上贷款市场报价利率LPR":
			return "LPR", "5 年期以上", "%", 2
		}
		return
	}
	switch name {
	case "非农就业人口变动季调后", "季调后非农就业人口变动", "非农就业人数变动", "非农就业人口变动":
		return "非农就业报告", "新增非农就业", "万", 3
	case "失业率:U3:季调", "失业率":
		return "非农就业报告", "失业率", "%", 3
	case "初请失业金人数:季调", "初请失业金人数", "初次申请失业金人数":
		return "初请失业金人数", "当周", "万", 2
	case "联邦基金目标利率上限", "联邦基金利率目标上限":
		return "美联储利率决议", "目标利率上限", "%", 3
	case "联邦基金目标利率下限", "联邦基金利率目标下限":
		return "美联储利率决议", "目标利率下限", "%", 3
	case "零售销售月率", "核心零售销售月率", "零售销售年率":
		return "零售销售", name, "%", 2
	}
	return
}

func value(raw, unit string) string {
	v, err := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(raw), unit), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return ""
	}
	return strconv.FormatFloat(v, 'f', -1, 64) + unit
}

func events(rows []row) ([]Event, error) {
	type key struct {
		at    int64
		title string
	}
	index := make(map[key]int)
	out := make([]Event, 0)
	for _, r := range rows {
		if r.Region != "美国" && r.Region != "中国" {
			continue
		}
		name := strings.TrimPrefix(strings.TrimSpace(r.Title), r.Region)
		var when string
		if m := period.FindStringSubmatch(name); m != nil {
			when = m[1] + " "
			name = strings.TrimPrefix(name, m[0])
		}
		name = punctuation.Replace(name)
		name, _, _ = strings.Cut(name, "(")
		group, label, unit, stars := classify(r.Region, strings.TrimSpace(name))
		if group == "" {
			continue
		}
		clock := strings.TrimSpace(r.Time)
		layout := "2006-01-02 15:04"
		if strings.Count(clock, ":") == 2 {
			layout = time.DateTime
		}
		at, err := time.ParseInLocation(layout, r.Date+" "+clock, beijing)
		if err != nil {
			return nil, fmt.Errorf("invalid calendar time for %s: %w", r.Title, err)
		}
		title := r.Region + " " + when + group
		if group == "美联储利率决议" {
			title = when + group
		}
		if group == "初请失业金人数" && when != "" {
			title = "美国截至" + when + "当周初请失业金人数"
		}
		k := key{at.Unix(), title}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, Event{Time: k.at, Title: k.title, Importance: stars})
		}
		item := Indicator{label, value(r.FormerVal, unit), value(r.IndicateVal, unit), value(r.PubVal, unit)}
		e := &out[i]
		j := slices.IndexFunc(e.Indicators, func(prev Indicator) bool { return prev.Name == label })
		if j < 0 {
			e.Indicators = append(e.Indicators, item)
		} else if e.Indicators[j].Actual == "" && item.Actual != "" {
			// Never take a forecast and an actual from different rows.
			e.Indicators[j] = item
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Time == out[j].Time {
			return out[i].Importance > out[j].Importance
		}
		return out[i].Time < out[j].Time
	})
	return out, nil
}
