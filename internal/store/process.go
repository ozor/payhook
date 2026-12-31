package store

import (
	"context"
	"errors"
	"time"
)

// RetryPolicy says how often a failing event is retried.
type RetryPolicy struct {
	// MaxAttempts is the total number of tries; after the last failed try
	// the event becomes 'dead' and waits for a human.
	MaxAttempts int
	// Backoff returns the delay before the next try, given how many tries
	// have been made so far (1 after the first failure).
	Backoff func(attempt int) time.Duration
}

// ProcessNext takes one due pending event and applies it to its payment,
// all in one database transaction.
//
// It returns processed=false and a nil error when there is nothing to do.
// It returns processed=true when it took an event — whether the event was
// applied, skipped as stale, or scheduled for a retry.
//
// Steps, inside one transaction:
//  1. Lock the oldest due event: status 'pending', next_attempt_at <= now(),
//     ORDER BY next_attempt_at, id, LIMIT 1, FOR UPDATE SKIP LOCKED — so several workers never
//     take the same event and never wait for each other.
//  2. Lock the payment row (SELECT … FOR UPDATE). No row → payment.StatusNone.
//  3. next, err := payment.Next(current, event type).
//  4. If err != nil: attempts+1, last_error = err; if attempts+1 >= MaxAttempts
//     set status 'dead', otherwise keep 'pending' and set next_attempt_at =
//     now() + Backoff(attempts+1), computed in SQL so all times come from
//     the database clock. Commit, return processed=true, nil.
//  5. Otherwise: if next != current, INSERT the payment (when it did not exist)
//     or UPDATE its status and updated_at. Mark the event 'done' with
//     processed_at = now() and attempts+1. Commit.
//
// Any database error rolls the transaction back and is returned; the event
// stays pending and will be picked up again.
func (s *Store) ProcessNext(ctx context.Context, policy RetryPolicy) (processed bool, err error) {
	// TODO(step 4): follow the five steps in the doc comment above, in one
	// transaction (s.pool.Begin). Tests: TestProcessNext_* in store_test.go.
	return false, errors.New("TODO(step 4): ProcessNext is not implemented")
}
