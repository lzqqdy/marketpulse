package briefing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lzqqdy/marketpulse/internal/alerts/channels"
	"github.com/lzqqdy/marketpulse/internal/portfolio"
)

type Subscription struct {
	Morning         bool `json:"morning"`
	Evening         bool `json:"evening"`
	InApp           bool `json:"inApp"`
	PushPlus        bool `json:"pushPlus"`
	IncludeHoldings bool `json:"includeHoldings"`
	PushAmounts     bool `json:"pushAmounts"`
	updated         int64
	amountTokenHash []byte
}

var (
	ErrChannel   = errors.New("请至少选择一个接收渠道")
	ErrPushToken = errors.New("请先在账户资料中绑定 PushPlus Token")
	ErrPortfolio = errors.New("资产中心未启用")
)

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return sum[:]
}

// Revoke the old grant on a profile change. The sender also checks the actual
// recipient at send time, even when the profile was updated outside this API.
func (s *Service) RevokeChangedToken(ctx context.Context, uid int64, token string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE report_subscriptions SET push_amounts=0, amount_token_hash=NULL
 WHERE user_id=? AND push_amounts AND (amount_token_hash IS NULL OR amount_token_hash<>?)`, uid, tokenHash(token))
	return err
}

func (s *Service) Subscription(ctx context.Context, uid int64) (Subscription, error) {
	var sub Subscription
	err := s.db.QueryRowContext(ctx, `SELECT morning,evening,in_app,pushplus,include_holdings,push_amounts,amount_token_hash,updated_at FROM report_subscriptions WHERE user_id=?`, uid).
		Scan(&sub.Morning, &sub.Evening, &sub.InApp, &sub.PushPlus, &sub.IncludeHoldings, &sub.PushAmounts, &sub.amountTokenHash, &sub.updated)
	if errors.Is(err, sql.ErrNoRows) {
		return Subscription{InApp: true}, nil
	}
	if err == nil && sub.PushAmounts {
		user, profileErr := s.users.ProfileByID(ctx, uid)
		if profileErr != nil {
			return Subscription{}, profileErr
		}
		sub.PushAmounts = bytes.Equal(sub.amountTokenHash, tokenHash(user.WechatPushToken))
	}
	return sub, err
}

func (s *Service) Save(ctx context.Context, uid int64, sub Subscription) (Subscription, error) {
	sub.amountTokenHash = nil
	sub.PushAmounts = sub.PushAmounts && sub.IncludeHoldings && sub.PushPlus && (sub.Morning || sub.Evening)
	if sub.Morning || sub.Evening {
		if !sub.InApp && !sub.PushPlus {
			return sub, ErrChannel
		}
		if sub.PushPlus {
			user, err := s.users.ProfileByID(ctx, uid)
			if err != nil {
				return sub, err
			}
			if strings.TrimSpace(user.WechatPushToken) == "" {
				return sub, ErrPushToken
			}
			if sub.PushAmounts {
				sub.amountTokenHash = tokenHash(user.WechatPushToken)
			}
		}
		if sub.IncludeHoldings && s.portfolio == nil {
			return sub, ErrPortfolio
		}
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO report_subscriptions
 (user_id,morning,evening,in_app,pushplus,include_holdings,push_amounts,amount_token_hash,updated_at) VALUES (?,?,?,?,?,?,?,?,?)
 ON DUPLICATE KEY UPDATE morning=VALUES(morning), evening=VALUES(evening), in_app=VALUES(in_app),
 pushplus=VALUES(pushplus), include_holdings=VALUES(include_holdings), push_amounts=VALUES(push_amounts),
 amount_token_hash=VALUES(amount_token_hash), updated_at=VALUES(updated_at)`,
		uid, sub.Morning, sub.Evening, sub.InApp, sub.PushPlus, sub.IncludeHoldings, sub.PushAmounts, sub.amountTokenHash, time.Now().UnixMilli())
	return sub, err
}

type Personal struct {
	AsOf    int64    `json:"asOf"`
	Total   float64  `json:"total"`
	Delta   *float64 `json:"delta,omitempty"`
	Percent *float64 `json:"percent,omitempty"`
	Movers  []Mover  `json:"movers"`
}

type Mover struct {
	Symbol string  `json:"symbol"`
	Change float64 `json:"change"`
	Period string  `json:"period"`
}

// PersonalSnapshot only reads the requesting user's portfolio. Missing prices
// must not turn into a zero valuation or apparent loss.
func (s *Service) PersonalSnapshot(ctx context.Context, uid int64) (*Personal, error) {
	if s.portfolio == nil {
		return nil, nil
	}
	h, err := s.portfolio.GetHoldings(ctx, uid)
	if err != nil {
		return nil, err
	}
	if len(h.Holdings) == 0 || h.RateFallback || len(h.MissingSymbols)+len(h.StaleSymbols) > 0 {
		return nil, nil
	}
	now := time.Now().In(beijing)
	p := &Personal{AsOf: now.Unix(), Movers: []Mover{}}
	for _, v := range h.Holdings {
		if v.Stale || v.Missing {
			return nil, nil
		}
		p.Total += v.ValueCny
		if v.ValueCny > 0 && v.Symbol != "USDT" {
			period := "day"
			if v.AssetType == portfolio.AssetTypeAlpha {
				period = "24h"
			}
			p.Movers = append(p.Movers, Mover{Symbol: v.Symbol, Change: v.ChangeCny / v.ValueCny * 100, Period: period})
		}
	}
	sort.SliceStable(p.Movers, func(i, j int) bool { return math.Abs(p.Movers[i].Change) > math.Abs(p.Movers[j].Change) })
	if len(p.Movers) > 3 {
		p.Movers = p.Movers[:3]
	}
	yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)
	rows, err := s.portfolio.ListSnapshots(ctx, uid, portfolio.ListSnapshotsQuery{From: yesterday, To: yesterday, PageSize: 1})
	if err != nil {
		return nil, err
	}
	if len(rows.Items) > 0 && rows.Items[0].Date == yesterday {
		baseline := rows.Items[0].TotalValueCny
		delta := p.Total - baseline
		p.Delta = &delta
		if baseline > 0 {
			pct := delta / baseline * 100
			p.Percent = &pct
		}
	}
	return p, nil
}

const (
	pushWorkers     = 4
	maxPushAttempts = 3
	retryDelay      = time.Minute
)

type deliveryJob struct {
	uid      int64
	sub      Subscription
	attempts int
	personal *Personal
}

func (s *Service) deliver(ctx context.Context, r Report) error {
	deadline := time.Unix(r.Cutoff, 0).Add(deliveryWindow)
	if !time.Now().Before(deadline) {
		return nil
	}
	// The app delivery precedes any PushPlus attempt. On a retry, skip users
	// whose last selected channel has already completed.
	rows, err := s.db.QueryContext(ctx, `SELECT s.user_id,s.in_app,s.pushplus,s.include_holdings,s.push_amounts,s.amount_token_hash,s.updated_at,COALESCE(d.attempts,0)
 FROM report_subscriptions s LEFT JOIN report_deliveries d ON d.user_id=s.user_id AND d.report_id=?
 AND d.channel=IF(s.pushplus,'pushplus','in_app')
 WHERE s.updated_at<=? AND ((?='morning' AND s.morning) OR (?='evening' AND s.evening))
 AND (d.report_id IS NULL OR (d.status='retry' AND d.attempts<? AND d.last_attempt_at<=?))`,
		r.ID, r.Cutoff*1000, r.Edition, r.Edition, maxPushAttempts, time.Now().Add(-retryDelay).Unix())
	if err != nil {
		return err
	}
	var jobs []deliveryJob
	for rows.Next() {
		var j deliveryJob
		sub := &j.sub
		if err := rows.Scan(&j.uid, &sub.InApp, &sub.PushPlus, &sub.IncludeHoldings, &sub.PushAmounts, &sub.amountTokenHash, &sub.updated, &j.attempts); err != nil {
			rows.Close()
			return err
		}
		jobs = append(jobs, j)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// Finish the inbox work before allowing a slow external channel to block.
	queue := make(chan deliveryJob, len(jobs))
	var firstErr error
	for _, j := range jobs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !time.Now().Before(deadline) {
			break
		}
		if j.sub.IncludeHoldings {
			j.personal, err = s.PersonalSnapshot(ctx, j.uid)
			if err != nil {
				slog.Warn("briefing personal data unavailable")
			}
		}
		if j.sub.InApp && j.attempts == 0 {
			if err := s.deliverInbox(ctx, r.ID, j); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
		}
		if j.sub.PushPlus {
			queue <- j
		}
	}
	close(queue)
	var wg sync.WaitGroup
	var lock sync.Mutex
	for range min(pushWorkers, len(queue)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range queue {
				if ctx.Err() != nil || !time.Now().Before(deadline) {
					return
				}
				if err := s.sendDigest(ctx, r, j, deadline); err != nil {
					lock.Lock()
					if firstErr == nil {
						firstErr = err
					}
					lock.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	return firstErr
}

func (s *Service) deliverInbox(ctx context.Context, reportID int64, j deliveryJob) error {
	var data any
	if j.personal != nil {
		raw, err := json.Marshal(j.personal)
		if err != nil {
			return err
		}
		data = raw
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO report_deliveries (report_id,user_id,channel,status,personal,created_at)
 SELECT ?,user_id,'in_app','sent',?,? FROM report_subscriptions WHERE user_id=? AND updated_at=? AND in_app`,
		reportID, data, time.Now().Unix(), j.uid, j.sub.updated)
	if duplicate(err) {
		return nil
	}
	return err
}

func (s *Service) sendDigest(ctx context.Context, r Report, j deliveryJob, deadline time.Time) error {
	profile, err := s.users.ProfileByID(ctx, j.uid)
	if err != nil {
		return err
	}
	token := strings.TrimSpace(profile.WechatPushToken)
	amounts := j.sub.PushAmounts && bytes.Equal(j.sub.amountTokenHash, tokenHash(token))
	title, body := digest(r, j.personal, amounts)
	now := time.Now()
	if !now.Before(deadline) {
		return nil
	}
	// Re-check the subscription and atomically claim this attempt. A second
	// process cannot acquire an already sending, sent or uncertain delivery.
	var result sql.Result
	if j.attempts == 0 {
		result, err = s.db.ExecContext(ctx, `INSERT INTO report_deliveries (report_id,user_id,channel,status,created_at,attempts,last_attempt_at)
 SELECT ?,user_id,'pushplus','sending',?,1,? FROM report_subscriptions WHERE user_id=? AND updated_at=? AND pushplus`,
			r.ID, now.Unix(), now.Unix(), j.uid, j.sub.updated)
		if duplicate(err) {
			return nil
		}
	} else {
		result, err = s.db.ExecContext(ctx, `UPDATE report_deliveries d JOIN report_subscriptions s ON d.user_id=s.user_id
 SET d.status='sending', d.attempts=d.attempts+1, d.last_attempt_at=?
 WHERE d.report_id=? AND d.user_id=? AND d.channel='pushplus' AND d.status='retry' AND d.attempts=?
 AND s.updated_at=? AND s.pushplus`, now.Unix(), r.ID, j.uid, j.attempts, j.sub.updated)
	}
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return nil
	}
	status := "failed"
	if token != "" && ctx.Err() == nil && time.Now().Before(deadline) {
		sendErr := s.push.Send(token, title, body)
		switch {
		case sendErr == nil:
			status = "sent"
		case errors.Is(sendErr, channels.ErrPushRejected):
			if j.attempts+1 < maxPushAttempts && time.Now().Add(retryDelay).Before(deadline) {
				status = "retry"
			}
		case !errors.Is(sendErr, channels.ErrPushInvalid):
			status = "unknown"
		}
	}
	if status != "sent" {
		slog.Warn("briefing pushplus delivery incomplete", "report", r.ID, "status", status)
	}
	_, err = s.db.ExecContext(ctx, `UPDATE report_deliveries SET status=? WHERE report_id=? AND user_id=? AND channel='pushplus' AND status='sending' AND attempts=?`, status, r.ID, j.uid, j.attempts+1)
	return err
}

// A lost reply (or a crash during Send) cannot safely be replayed. The HTTP
// timeout is 15s. Allow a full minute before retiring an interrupted claim.
func (s *Service) reconcilePushes(ctx context.Context) (bool, error) {
	now := time.Now()
	_, err := s.db.ExecContext(ctx, `UPDATE report_deliveries SET status='unknown' WHERE channel='pushplus'
 AND status='sending' AND COALESCE(last_attempt_at,created_at)<=?`, now.Add(-time.Minute).Unix())
	if err != nil {
		return false, err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE report_deliveries d JOIN daily_reports r ON r.id=d.report_id
 SET d.status='failed' WHERE d.channel='pushplus' AND d.status='retry' AND r.cutoff<=?`, now.Add(-deliveryWindow).Unix())
	if err != nil {
		return false, err
	}
	var pending bool
	err = s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM report_deliveries WHERE channel='pushplus' AND status IN ('sending','retry'))`).Scan(&pending)
	return pending, err
}

func digest(r Report, p *Personal, amounts bool) (string, string) {
	label := "观澜早报"
	if r.Edition == "evening" {
		label = "观澜晚报"
	}
	title := label + " · " + time.Unix(r.Cutoff, 0).In(beijing).Format("01 月 02 日")
	lines := []string{}
	if r.Summary != "" {
		lines = append(lines, r.Summary)
	}
	for _, q := range r.Quotes {
		period := "12h"
		if q.Session != "" {
			period = q.Session + " 收盘"
		}
		lines = append(lines, fmt.Sprintf("%s %s %+.2f%%", q.Name, period, q.Change))
	}
	if len(r.Events) > 0 {
		lines = append(lines, "异动 · "+r.Events[0].Title)
	}
	if len(r.Calendar) > 0 {
		heading := "今日关注"
		if r.Edition == "evening" {
			heading = "今晚关注"
		}
		lines = append(lines, heading+"（北京时间）")
		for _, item := range r.Calendar {
			at := time.Unix(item.Time, 0).In(beijing)
			stamp := at.Format("15:04")
			if at.Day() != time.Unix(r.Cutoff, 0).In(beijing).Day() {
				stamp = "次日 " + stamp
			}
			lines = append(lines, stamp+" "+item.Title)
		}
	}
	for _, h := range r.News[:min(3, len(r.News))] {
		lines = append(lines, h.Provider+" · "+h.Title)
	}
	if p != nil {
		if amounts {
			lines = append(lines, fmt.Sprintf("资产估值 ¥%.2f", p.Total))
		}
		if p.Delta == nil {
			lines = append(lines, "暂无昨日快照")
		} else {
			change := ""
			if p.Percent != nil {
				change = fmt.Sprintf("%+.2f%%", *p.Percent)
			}
			if amounts {
				change += fmt.Sprintf(" ¥%+.2f", *p.Delta)
			}
			if change != "" {
				lines = append(lines, "较昨日快照变化 "+change+"（含持仓变动）")
			}
		}
		for _, m := range p.Movers {
			label := "日内"
			if m.Period == "24h" {
				label = "24 小时"
			}
			lines = append(lines, fmt.Sprintf("持仓 · %s %s %+.2f%%", m.Symbol, label, m.Change))
		}
	}
	return title, html.EscapeString(strings.Join(lines, "\n"))
}
