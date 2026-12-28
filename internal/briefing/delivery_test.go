package briefing

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lzqqdy/marketpulse/internal/alerts/channels"
	"github.com/lzqqdy/marketpulse/internal/users"
)

type pushFunc func(string, string, string) error

func (fn pushFunc) Send(token, title, body string) error { return fn(token, title, body) }

type recipient struct {
	users.Service
	token string
}

func (p *recipient) ProfileByID(context.Context, int64) (users.User, error) {
	return users.User{WechatPushToken: p.token}, nil
}

func subscribed(t *testing.T, n int) (*Service, Report, *recipient) {
	t.Helper()
	p := &recipient{token: "original"}
	s := &Service{db: testDB(t), users: p, portfolio: testPortfolio{baseline: true}}
	r := Report{Issue: Issue{ID: 1, Edition: "morning", Cutoff: time.Now().Unix()}}
	if _, err := s.db.Exec("INSERT INTO daily_reports(id,report_date,edition,cutoff,claimed_at) VALUES (1,CURRENT_DATE(),'morning',?,?)", r.Cutoff, r.Cutoff); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		sub := Subscription{Morning: true, InApp: true, PushPlus: true, IncludeHoldings: true, PushAmounts: true}
		if _, err := s.Save(context.Background(), int64(i), sub); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("UPDATE report_subscriptions SET updated_at=?", r.Cutoff*1000-1); err != nil {
		t.Fatal(err)
	}
	return s, r, p
}

func TestMySQLAmountConsentBoundToRecipient(t *testing.T) {
	s, r, p := subscribed(t, 1)
	ctx := context.Background()
	if err := s.RevokeChangedToken(ctx, 1, p.token); err != nil {
		t.Fatal(err)
	}
	sub, err := s.Subscription(ctx, 1)
	if err != nil || !sub.PushAmounts {
		t.Fatalf("unchanged token lost grant %+v %v", sub, err)
	}
	p.token = "replacement"
	var body string
	s.push = pushFunc(func(token, _, msg string) error {
		if token != p.token {
			t.Error("unexpected recipient")
		}
		body = msg
		return nil
	})
	// The final send must be safe even if the profile update hook was missed.
	if err := s.deliver(ctx, r); err != nil {
		t.Fatal(err)
	}
	if body == "" || strings.Contains(body, "123456") || strings.Contains(body, "23456") {
		t.Fatalf("amount leak: %s", body)
	}
	if got, err := s.Subscription(ctx, 1); err != nil || got.PushAmounts {
		t.Fatalf("stale grant: %+v %v", got, err)
	}
	if err := s.RevokeChangedToken(ctx, 1, p.token); err != nil {
		t.Fatal(err)
	}
	p.token = "original"
	if got, err := s.Subscription(ctx, 1); err != nil || got.PushAmounts {
		t.Fatalf("old grant restored: %+v %v", got, err)
	}
	p.token = "replacement"
	if _, err := s.Save(ctx, 1, sub); err != nil {
		t.Fatal(err)
	}
	r.ID++
	r.Cutoff = time.Now().Unix() + 1
	if err := s.deliver(ctx, r); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "123456.00") {
		t.Fatal("new grant not used")
	}
}

func TestMySQLPushRetriesAndUncertainResults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sendErr error
		recover bool
		status  string
		calls   int
	}{
		{"success after rejection", channels.ErrPushRejected, true, "sent", 2},
		{"retry limit", channels.ErrPushRejected, false, "failed", 3},
		{"permanent failure", channels.ErrPushInvalid, false, "failed", 1},
		{"lost reply", errors.New("timeout"), false, "unknown", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, r, _ := subscribed(t, 1)
			ctx := context.Background()
			calls := 0
			s.push = pushFunc(func(_, _, _ string) error {
				calls++
				if tc.recover && calls > 1 {
					return nil
				}
				return tc.sendErr
			})
			for i := 0; i < 4; i++ {
				if err := s.deliver(ctx, r); err != nil {
					t.Fatal(err)
				}
				if err := s.deliver(ctx, r); err != nil {
					t.Fatal(err)
				}
				pending, err := s.reconcilePushes(ctx)
				if err != nil || pending != (i+1 < tc.calls) || calls > i+1 {
					t.Fatalf("attempt %d pending=%v calls=%d err=%v", i+1, pending, calls, err)
				}
				if _, err := s.db.Exec("UPDATE report_deliveries SET last_attempt_at=last_attempt_at-61 WHERE channel='pushplus'"); err != nil {
					t.Fatal(err)
				}
			}
			var status string
			var attempts int
			if err := s.db.QueryRow("SELECT status,attempts FROM report_deliveries WHERE channel='pushplus'").Scan(&status, &attempts); err != nil {
				t.Fatal(err)
			}
			if calls != tc.calls || attempts != calls || status != tc.status {
				t.Fatalf("status %s attempts %d sent %d", status, attempts, calls)
			}
			if n, err := s.Unread(ctx, 1); err != nil || n != 1 {
				t.Fatalf("duplicate inbox %d %v", n, err)
			}
		})
	}
}

func TestMySQLInterruptedPushAndExpiredWindow(t *testing.T) {
	s, r, _ := subscribed(t, 1)
	ctx := context.Background()
	s.push = pushFunc(func(_, _, _ string) error { t.Error("unexpected external send"); return nil })
	if _, err := s.db.Exec("INSERT INTO report_deliveries(report_id,user_id,channel,status,created_at,attempts) VALUES(1,1,'pushplus','sending',?,1)", time.Now().Unix()-120); err != nil {
		t.Fatal(err)
	}
	pending, err := s.reconcilePushes(ctx)
	if err != nil || pending {
		t.Fatalf("stuck delivery %v %v", pending, err)
	}
	if err = s.deliver(ctx, r); err != nil {
		t.Fatal(err)
	}
	var status string
	if err = s.db.QueryRow("SELECT status FROM report_deliveries WHERE channel='pushplus'").Scan(&status); err != nil || status != "unknown" {
		t.Fatalf("status %s %v", status, err)
	}
	r.ID = 2
	// A queued job can expire after the previous batch.
	if err = s.sendDigest(ctx, r, deliveryJob{uid: 1, sub: Subscription{updated: r.Cutoff*1000 - 1}}, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = s.db.QueryRow("SELECT COUNT(*) FROM report_deliveries WHERE report_id=2").Scan(&n); err != nil || n != 0 {
		t.Fatalf("expired claim written %d %v", n, err)
	}
}

func TestMySQLConcurrentRetryHasOneSender(t *testing.T) {
	s, r, _ := subscribed(t, 1)
	ctx := context.Background()
	var calls atomic.Int32
	s.push = pushFunc(func(_, _, _ string) error {
		calls.Add(1)
		return nil
	})
	if _, err := s.db.Exec(`INSERT INTO report_deliveries
 (report_id,user_id,channel,status,created_at,attempts,last_attempt_at) VALUES(1,1,'pushplus','retry',?,1,?)`,
		r.Cutoff-90, r.Cutoff-90); err != nil {
		t.Fatal(err)
	}
	// Simulate two schedulers having already read the same retry candidate.
	job := deliveryJob{uid: 1, sub: Subscription{updated: r.Cutoff*1000 - 1}, attempts: 1}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- s.sendDigest(ctx, r, job, time.Now().Add(time.Minute)) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("retry sent %d times", calls.Load())
	}
}

func TestMySQLBoundedPushAfterInbox(t *testing.T) {
	const count = pushWorkers + 3
	s, r, _ := subscribed(t, count)
	ctx := context.Background()
	active, peak, calls := atomic.Int32{}, atomic.Int32{}, atomic.Int32{}
	started := make(chan struct{}, count)
	release := make(chan struct{})
	s.push = pushFunc(func(_, _, _ string) error {
		calls.Add(1)
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		started <- struct{}{}
		<-release
		return nil
	})
	done := make(chan error, 1)
	go func() { done <- s.deliver(ctx, r) }()
	var unblock sync.Once
	defer unblock.Do(func() { close(release) })
	for range pushWorkers {
		select {
		case <-started:
		case <-time.After(4 * time.Second):
			t.Fatal("pushes are serialized")
		}
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM report_deliveries WHERE channel='in_app'").Scan(&n); err != nil || n != count {
		t.Fatalf("inbox stalled %d %v", n, err)
	}
	unblock.Do(func() { close(release) })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if peak.Load() != pushWorkers || calls.Load() != count {
		t.Fatalf("peak=%d calls=%d", peak.Load(), calls.Load())
	}
}
