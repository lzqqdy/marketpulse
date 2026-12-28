package briefing

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lzqqdy/marketpulse/internal/users"
)

type testProfiles struct{ users.Service }

func (testProfiles) ProfileByID(_ context.Context, id int64) (users.User, error) {
	if id == 1 {
		return users.User{WechatPushToken: "fake"}, nil
	}
	return users.User{}, nil
}

type fakePush struct{ messages []string }

func (p *fakePush) Send(_, _, body string) error { p.messages = append(p.messages, body); return nil }

func TestSchemaOnlyCreatesBriefingTables(t *testing.T) {
	names := []string{"daily_reports", "report_subscriptions", "report_deliveries"}
	statements := strings.Split(strings.TrimSuffix(strings.TrimSpace(schema), ";"), ";")
	if len(statements) != len(names) {
		t.Fatal("unexpected DDL")
	}
	for i, q := range statements {
		if !strings.HasPrefix(strings.TrimSpace(q), "CREATE TABLE IF NOT EXISTS "+names[i]+" (") || strings.Contains(strings.ToUpper(q), "REFERENCES") {
			t.Fatal(q)
		}
	}
}

// Run with BRIEFING_TEST_DSN pointing to an isolated MySQL database. All tables
// here are temporary and live on the single test connection.
func testDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("BRIEFING_TEST_DSN")
	if dsn == "" {
		t.Skip("set BRIEFING_TEST_DSN for MySQL integration")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	for _, stmt := range strings.Split(schema, ";") {
		if strings.TrimSpace(stmt) == "" {
			continue
		}
		if _, err := db.Exec(strings.Replace(stmt, "CREATE TABLE IF NOT EXISTS", "CREATE TEMPORARY TABLE", 1)); err != nil {
			t.Fatal(err)
		}
	}
	return db
}

func TestMySQLPublishAndDelivery(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	push := &fakePush{}
	end := latestCutoff(time.Now()).Add(-24 * time.Hour)
	s := Service{db: db, portfolio: testPortfolio{baseline: true}, market: testMarket{end: end}, users: testProfiles{}, push: push}
	sub, err := s.Subscription(ctx, 1)
	if err != nil || sub.Morning || sub.Evening || sub.PushAmounts || !sub.InApp {
		t.Fatalf("bad defaults %+v %v", sub, err)
	}
	sub.Morning, sub.Evening, sub.PushPlus, sub.IncludeHoldings = true, true, true, true
	if _, err = s.Save(ctx, 1, sub); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(ctx, 2, sub); err != ErrPushToken {
		t.Fatalf("missing token %v", err)
	}
	if _, err = s.Save(ctx, 2, Subscription{Evening: true}); err != ErrChannel {
		t.Fatal("missing channel")
	}
	if _, err = db.Exec("UPDATE report_subscriptions SET updated_at=? WHERE user_id=1", end.UnixMilli()-1); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = s.publish(ctx, end); err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.List(ctx, 1, 0, "")
	if err != nil || len(items) != 1 || items[0].Unread || len(push.messages) != 0 {
		t.Fatalf("late publication %+v %v", items, err)
	}
	report, err := s.Get(ctx, 0, items[0].ID)
	if err != nil || len(report.Quotes) < 2 {
		t.Fatalf("public issue %+v %v", report, err)
	}
	other := "morning"
	if report.Edition == "morning" {
		other = "evening"
	}
	if got, err := s.List(ctx, 1, 0, other); err != nil || len(got) != 0 {
		t.Fatalf("wrong edition %+v %v", got, err)
	}
	if got, err := s.List(ctx, 1, 0, report.Edition); err != nil || len(got) != 1 {
		t.Fatalf("missing preview %+v %v", got, err)
	}
	// Exercise delivery within its window after checking late publication above.
	report.Cutoff = time.Now().Unix()
	for i := 0; i < 2; i++ {
		if err = s.deliver(ctx, report); err != nil {
			t.Fatal(err)
		}
	}
	if len(push.messages) != 1 || strings.Contains(push.messages[0], "123456") {
		t.Fatalf("unexpected push %+v", push.messages)
	}
	for _, uid := range []int64{0, 1, 2} {
		got, err := s.Get(ctx, uid, report.ID)
		if err != nil || (got.Personal != nil) != (uid == 1) {
			t.Fatalf("user %d personal %+v %v", uid, got.Personal, err)
		}
	}
	if err = s.Read(ctx, 2, report.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Unread(ctx, 1); err != nil || n != 1 {
		t.Fatalf("unread %d %v", n, err)
	}
	if err = s.Read(ctx, 1, report.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := s.Unread(ctx, 1); err != nil || n != 0 {
		t.Fatalf("read %d %v", n, err)
	}
}
