package store

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/ozor/payhook/internal/payment"
)

// These are integration tests against a real PostgreSQL. They are skipped
// unless PAYHOOK_TEST_DATABASE_URL is set (see `make test-integration`).
// Each test runs in its own schema, so tests never see each other's rows.
func newTestStore(t *testing.T) *Store {
	t.Helper()
	dsn := os.Getenv("PAYHOOK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("PAYHOOK_TEST_DATABASE_URL is not set; run `make db-up` and `make test-integration`")
	}
	ctx := context.Background()
	schemaName := fmt.Sprintf("test_%d", time.Now().UnixNano())

	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schemaName); err != nil {
		t.Fatalf("create schema: %v", err)
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse dsn: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schemaName
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("pool: %v", err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schemaName+" CASCADE")
		_ = admin.Close(ctx)
	})

	s := New(pool)
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("second migrate must be a no-op: %v", err)
	}
	return s
}

func event(id string, typ payment.EventType, paymentID string) Event {
	return Event{
		Provider:  "paybox",
		EventID:   id,
		Type:      typ,
		PaymentID: paymentID,
		Amount:    1999,
		Currency:  "USD",
		Payload:   []byte(fmt.Sprintf(`{"event_id":%q}`, id)),
	}
}

func mustSave(t *testing.T, s *Store, e Event) {
	t.Helper()
	if _, err := s.SaveEvent(context.Background(), e); err != nil {
		t.Fatalf("SaveEvent(%s): %v", e.EventID, err)
	}
}

type eventRow struct {
	Status    string
	Attempts  int
	LastError *string
	Due       bool
}

func readEvent(t *testing.T, s *Store, eventID string) eventRow {
	t.Helper()
	var r eventRow
	err := s.pool.QueryRow(context.Background(),
		`SELECT status, attempts, last_error, next_attempt_at <= now()
		   FROM webhook_events WHERE provider = 'paybox' AND event_id = $1`, eventID,
	).Scan(&r.Status, &r.Attempts, &r.LastError, &r.Due)
	if err != nil {
		t.Fatalf("read event %s: %v", eventID, err)
	}
	return r
}

// makeDue moves a scheduled retry to "now", instead of waiting for the backoff.
func makeDue(t *testing.T, s *Store, eventID string) {
	t.Helper()
	_, err := s.pool.Exec(context.Background(),
		`UPDATE webhook_events SET next_attempt_at = now() WHERE event_id = $1`, eventID)
	if err != nil {
		t.Fatal(err)
	}
}

var slowRetry = RetryPolicy{MaxAttempts: 3, Backoff: func(int) time.Duration { return time.Hour }}

func processAll(t *testing.T, s *Store) int {
	t.Helper()
	n := 0
	for {
		ok, err := s.ProcessNext(context.Background(), slowRetry)
		if err != nil {
			t.Fatalf("ProcessNext: %v", err)
		}
		if !ok {
			return n
		}
		n++
	}
}

func paymentStatus(t *testing.T, s *Store, paymentID string) payment.Status {
	t.Helper()
	p, err := s.GetPayment(context.Background(), "paybox", paymentID)
	if err != nil {
		t.Fatalf("GetPayment(%s): %v", paymentID, err)
	}
	return p.Status
}

// --- Step 3: SaveEvent ---

func TestSaveEvent_NewThenDuplicate(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	e := event("evt_1", payment.EventCreated, "pay_1")

	inserted, err := s.SaveEvent(ctx, e)
	if err != nil || !inserted {
		t.Fatalf("first save: inserted=%v err=%v, want true, nil", inserted, err)
	}
	inserted, err = s.SaveEvent(ctx, e)
	if err != nil || inserted {
		t.Fatalf("duplicate save: inserted=%v err=%v, want false, nil", inserted, err)
	}

	var n int
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM webhook_events`).Scan(&n)
	if n != 1 {
		t.Fatalf("rows = %d, want 1", n)
	}
}

func TestSaveEvent_SameIDFromAnotherProvider(t *testing.T) {
	s := newTestStore(t)
	a := event("evt_1", payment.EventCreated, "pay_1")
	b := a
	b.Provider = "acme"
	for _, e := range []Event{a, b} {
		inserted, err := s.SaveEvent(context.Background(), e)
		if err != nil || !inserted {
			t.Fatalf("save %s/%s: inserted=%v err=%v, want true, nil", e.Provider, e.EventID, inserted, err)
		}
	}
}

func TestSaveEvent_ConcurrentDuplicates(t *testing.T) {
	s := newTestStore(t)
	e := event("evt_race", payment.EventCreated, "pay_1")

	var (
		wg       sync.WaitGroup
		inserted atomic.Int32
		start    = make(chan struct{})
	)
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			ok, err := s.SaveEvent(context.Background(), e)
			if err != nil {
				t.Errorf("SaveEvent: %v", err)
			}
			if ok {
				inserted.Add(1)
			}
		}()
	}
	close(start) // release all goroutines at once
	wg.Wait()
	if got := inserted.Load(); got != 1 {
		t.Fatalf("%d of 20 concurrent saves returned inserted=true, want exactly 1", got)
	}
}

// --- Step 4: ProcessNext ---

func TestProcessNext_NothingToDo(t *testing.T) {
	s := newTestStore(t)
	ok, err := s.ProcessNext(context.Background(), slowRetry)
	if ok || err != nil {
		t.Fatalf("ProcessNext on empty queue = %v, %v; want false, nil", ok, err)
	}
}

func TestProcessNext_HappyPath(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, event("evt_1", payment.EventCreated, "pay_1"))
	mustSave(t, s, event("evt_2", payment.EventAuthorized, "pay_1"))
	mustSave(t, s, event("evt_3", payment.EventCaptured, "pay_1"))

	if n := processAll(t, s); n != 3 {
		t.Fatalf("processed %d events, want 3", n)
	}
	p, err := s.GetPayment(context.Background(), "paybox", "pay_1")
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != payment.StatusCaptured || p.Amount != 1999 || p.Currency != "USD" {
		t.Fatalf("payment = %+v, want captured 1999 USD", p)
	}
	for _, id := range []string{"evt_1", "evt_2", "evt_3"} {
		if r := readEvent(t, s, id); r.Status != "done" || r.Attempts != 1 {
			t.Fatalf("%s = %+v, want done after 1 attempt", id, r)
		}
	}
}

func TestProcessNext_OutOfOrderIsRetried(t *testing.T) {
	s := newTestStore(t)
	// authorized arrives before created
	mustSave(t, s, event("evt_auth", payment.EventAuthorized, "pay_1"))
	mustSave(t, s, event("evt_create", payment.EventCreated, "pay_1"))

	processAll(t, s)

	r := readEvent(t, s, "evt_auth")
	if r.Status != "pending" || r.Attempts != 1 || r.LastError == nil || r.Due {
		t.Fatalf("early event = %+v, want pending, 1 attempt, an error, retry scheduled in the future", r)
	}
	if got := paymentStatus(t, s, "pay_1"); got != payment.StatusCreated {
		t.Fatalf("payment status = %q, want created", got)
	}

	makeDue(t, s, "evt_auth")
	processAll(t, s)

	if got := paymentStatus(t, s, "pay_1"); got != payment.StatusAuthorized {
		t.Fatalf("payment status after retry = %q, want authorized", got)
	}
	if r := readEvent(t, s, "evt_auth"); r.Status != "done" || r.Attempts != 2 {
		t.Fatalf("retried event = %+v, want done after 2 attempts", r)
	}
}

func TestProcessNext_DeadAfterMaxAttempts(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, event("evt_orphan", payment.EventCaptured, "pay_unknown"))

	for i := 0; i < slowRetry.MaxAttempts; i++ {
		makeDue(t, s, "evt_orphan")
		processAll(t, s)
	}
	if r := readEvent(t, s, "evt_orphan"); r.Status != "dead" || r.Attempts != slowRetry.MaxAttempts {
		t.Fatalf("event = %+v, want dead after %d attempts", r, slowRetry.MaxAttempts)
	}
	if n := processAll(t, s); n != 0 {
		t.Fatalf("dead event was taken again (%d processed)", n)
	}
}

func TestProcessNext_StaleEventIsSkipped(t *testing.T) {
	s := newTestStore(t)
	mustSave(t, s, event("evt_1", payment.EventCreated, "pay_1"))
	mustSave(t, s, event("evt_2", payment.EventAuthorized, "pay_1"))
	processAll(t, s)

	// A second "created" with a new event id, delivered late.
	mustSave(t, s, event("evt_3", payment.EventCreated, "pay_1"))
	processAll(t, s)

	if got := paymentStatus(t, s, "pay_1"); got != payment.StatusAuthorized {
		t.Fatalf("payment status = %q, want authorized (stale event must not roll it back)", got)
	}
	if r := readEvent(t, s, "evt_3"); r.Status != "done" {
		t.Fatalf("stale event = %+v, want done", r)
	}
}

func TestProcessNext_ConcurrentWorkersTakeEachEventOnce(t *testing.T) {
	s := newTestStore(t)
	const payments = 50
	for i := range payments {
		mustSave(t, s, event(fmt.Sprintf("evt_%d", i), payment.EventCreated, fmt.Sprintf("pay_%d", i)))
	}

	var (
		wg        sync.WaitGroup
		processed atomic.Int32
	)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				ok, err := s.ProcessNext(context.Background(), slowRetry)
				if err != nil {
					t.Errorf("ProcessNext: %v", err)
					return
				}
				if !ok {
					return
				}
				processed.Add(1)
			}
		}()
	}
	wg.Wait()

	if got := processed.Load(); got != payments {
		t.Fatalf("processed %d events, want %d", got, payments)
	}
	var notOnce int
	_ = s.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM webhook_events WHERE status <> 'done' OR attempts <> 1`).Scan(&notOnce)
	if notOnce != 0 {
		t.Fatalf("%d events were not processed exactly once", notOnce)
	}
}
