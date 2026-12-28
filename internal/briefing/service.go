package briefing

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/lzqqdy/marketpulse/internal/ai/llm"
	"github.com/lzqqdy/marketpulse/internal/alerts/channels"
	"github.com/lzqqdy/marketpulse/internal/config"
	"github.com/lzqqdy/marketpulse/internal/event"
	"github.com/lzqqdy/marketpulse/internal/marketdata"
	"github.com/lzqqdy/marketpulse/internal/portfolio"
	"github.com/lzqqdy/marketpulse/internal/users"
)

//go:embed schema.sql
var schema string

type Service struct {
	db        *sql.DB
	market    marketdata.MarketDataService
	events    event.Service
	portfolio portfolio.Service
	users     users.Service
	ai        *llm.Client
	push      interface {
		Send(token, title, content string) error
	}
}

func Bootstrap(ctx context.Context, cfg *config.Config, db *sql.DB, market marketdata.MarketDataService, events event.Service, assets portfolio.Service, profiles users.Service) (*Service, error) {
	if !cfg.Briefing.Enabled || db == nil || profiles == nil || !profiles.Enabled() {
		return nil, nil
	}
	if cfg.Briefing.AutoMigrate == nil || *cfg.Briefing.AutoMigrate {
		// This feature owns only its three tables. Do not update the shared migration log.
		for _, stmt := range strings.Split(schema, ";") {
			if strings.TrimSpace(stmt) == "" {
				continue
			}
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				return nil, err
			}
		}
	}
	s := &Service{db: db, market: market, events: events, portfolio: assets, users: profiles, push: channels.NewPushPlus()}
	if cfg.AI.Enabled && strings.TrimSpace(cfg.AI.APIKey) != "" {
		s.ai = llm.New(cfg.AI.BaseURL, cfg.AI.APIKey, cfg.AI.Model, cfg.AI.Timeout)
	}
	go s.run(ctx)
	return s, nil
}

const deliveryWindow = 30 * time.Minute

func (s *Service) run(ctx context.Context) {
	// Allow the market cache to warm up. On restart restore only the latest public issue.
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-timer.C:
			end := latestCutoff(now)
			err := s.publish(ctx, end)
			pending, reconcileErr := s.reconcilePushes(ctx)
			err = errors.Join(err, reconcileErr)
			if err != nil && ctx.Err() == nil {
				slog.Warn("briefing publication incomplete", "cutoff", end, "err", err)
			}
			next := end.Add(12*time.Hour + 5*time.Second)
			if (err != nil || pending) && time.Until(next) > retryDelay {
				next = time.Now().Add(retryDelay)
			}
			timer.Reset(time.Until(next))
		}
	}
}

func duplicate(err error) bool {
	var e *mysql.MySQLError
	return errors.As(err, &e) && e.Number == 1062
}

func (s *Service) publish(ctx context.Context, end time.Time) error {
	issue := Issue{Edition: edition(end), Cutoff: end.Unix()}
	var raw []byte
	var claimed int64
	err := s.db.QueryRowContext(ctx, "SELECT id,claimed_at,payload FROM daily_reports WHERE cutoff=?", issue.Cutoff).Scan(&issue.ID, &claimed, &raw)
	now := time.Now().Unix()
	switch {
	case errors.Is(err, sql.ErrNoRows):
		result, err := s.db.ExecContext(ctx, `INSERT INTO daily_reports (report_date,edition,cutoff,claimed_at) VALUES (?,?,?,?)`, end.Format(time.DateOnly), issue.Edition, issue.Cutoff, now)
		if duplicate(err) {
			return nil
		}
		if err != nil {
			return err
		}
		issue.ID, err = result.LastInsertId()
		if err != nil {
			return err
		}
	case err != nil:
		return err
	case raw != nil:
		if time.Since(end) > deliveryWindow {
			return nil
		}
		var report Report
		if err := json.Unmarshal(raw, &report); err != nil {
			return err
		}
		return s.deliver(ctx, report)
	default:
		// Recover interrupted builds. Only the lease holder can publish.
		if now-claimed < 180 {
			return errors.New("edition still building")
		}
		result, err := s.db.ExecContext(ctx, "UPDATE daily_reports SET claimed_at=? WHERE id=? AND claimed_at=? AND payload IS NULL", now, issue.ID, claimed)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return nil
		}
	}

	collectCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	facts := s.collect(collectCtx, end)
	cancel()
	if len(facts.Quotes)+len(facts.Events)+len(facts.News) == 0 {
		return errors.New("no public data for edition")
	}
	aiCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	report := Report{Issue: issue, Facts: facts, Calendar: s.upcoming(end), Summary: summarize(aiCtx, s.ai, issue, facts)}
	cancel()
	payload, err := json.Marshal(report)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, "UPDATE daily_reports SET payload=? WHERE id=? AND claimed_at=? AND payload IS NULL", payload, issue.ID, now)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 || time.Since(end) > deliveryWindow {
		return nil
	}
	return s.deliver(ctx, report)
}

func (s *Service) List(ctx context.Context, uid, before int64, edition string) ([]Issue, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.id,r.edition,r.cutoff,d.report_id IS NOT NULL AND d.read_at IS NULL
 FROM daily_reports r LEFT JOIN report_deliveries d ON d.report_id=r.id AND d.user_id=? AND d.channel='in_app'
 WHERE r.payload IS NOT NULL AND (?=0 OR r.cutoff<?) AND (?='' OR r.edition=?)
 ORDER BY r.cutoff DESC LIMIT 30`, uid, before, before, edition, edition)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Issue{}
	for rows.Next() {
		var item Issue
		if err := rows.Scan(&item.ID, &item.Edition, &item.Cutoff, &item.Unread); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) Get(ctx context.Context, uid, id int64) (Report, error) {
	var report Report
	var raw, personal []byte
	err := s.db.QueryRowContext(ctx, `SELECT r.payload,d.personal FROM daily_reports r
 LEFT JOIN report_deliveries d ON d.report_id=r.id AND d.user_id=? AND d.channel='in_app'
 WHERE r.id=? AND r.payload IS NOT NULL`, uid, id).Scan(&raw, &personal)
	if err != nil {
		return report, err
	}
	if err = json.Unmarshal(raw, &report); err != nil {
		return report, err
	}
	if personal != nil && uid > 0 {
		err = json.Unmarshal(personal, &report.Personal)
	}
	return report, err
}

func (s *Service) Unread(ctx context.Context, uid int64) (int, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM report_deliveries WHERE user_id=? AND channel='in_app' AND read_at IS NULL`, uid).Scan(&count)
	return count, err
}

func (s *Service) Read(ctx context.Context, uid, id int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE report_deliveries SET read_at=? WHERE user_id=? AND report_id=? AND channel='in_app' AND read_at IS NULL`, time.Now().Unix(), uid, id)
	return err
}
