// Package worker runs background processing of stored webhook events.
package worker

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

// Processor does at most one unit of work per call.
// It reports processed=false when there was nothing to do.
type Processor interface {
	ProcessNext(ctx context.Context) (processed bool, err error)
}

// ProcessorFunc lets an ordinary function act as a Processor,
// the same way http.HandlerFunc does for http.Handler.
type ProcessorFunc func(ctx context.Context) (bool, error)

// ProcessNext calls f(ctx).
func (f ProcessorFunc) ProcessNext(ctx context.Context) (bool, error) { return f(ctx) }

// Pool runs several goroutines that call Processor in a loop.
type Pool struct {
	Processor    Processor
	Workers      int           // number of goroutines, at least 1
	PollInterval time.Duration // pause when idle or after an error
	Logger       *slog.Logger  // nil means slog.Default()
}

// Run starts p.Workers goroutines and blocks until ctx is cancelled and
// every goroutine has returned. It returns an error only for an invalid
// configuration (Workers < 1); after a clean shutdown it returns nil.
//
// Each goroutine loops:
//   - processed=true, err=nil → call ProcessNext again at once: more work may be waiting;
//   - processed=false → wait PollInterval, or return as soon as ctx is done;
//   - err != nil → log it (unless ctx is already done), then wait PollInterval
//     the same way, so a broken database is not hammered in a tight loop.
//
// Waiting must not block shutdown: use select on ctx.Done() and a timer,
// never a bare time.Sleep.
func (p *Pool) Run(ctx context.Context) error {
	// TODO(step 5): start p.Workers goroutines, wait for all of them, return nil.
	// Tests: worker_test.go. Run them with -race.
	return errors.New("TODO(step 5): Run is not implemented")
}
