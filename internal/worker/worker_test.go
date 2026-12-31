package worker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// queue is a fake Processor with a fixed amount of work.
type queue struct {
	left      atomic.Int64
	done      atomic.Int64
	inFlight  atomic.Int64
	maxFlight atomic.Int64
	failFirst atomic.Int64 // number of calls that return an error first
	delay     time.Duration
}

func (q *queue) ProcessNext(ctx context.Context) (bool, error) {
	if q.failFirst.Add(-1) >= 0 {
		return false, errors.New("database is down")
	}
	n := q.inFlight.Add(1)
	defer q.inFlight.Add(-1)
	for {
		m := q.maxFlight.Load()
		if n <= m || q.maxFlight.CompareAndSwap(m, n) {
			break
		}
	}
	if q.delay > 0 {
		select {
		case <-time.After(q.delay):
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	if q.left.Add(-1) < 0 {
		q.left.Add(1)
		return false, nil
	}
	q.done.Add(1)
	return true, nil
}

// start runs the pool in the background and returns a stop function that
// cancels it and fails the test if Run does not return within a second.
func start(t *testing.T, p *Pool) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- p.Run(ctx) }()
	return func() {
		t.Helper()
		cancel()
		select {
		case err := <-errc:
			if err != nil {
				t.Fatalf("Run() = %v, want nil", err)
			}
		case <-time.After(time.Second):
			t.Fatal("Run did not return within 1s after cancel")
		}
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met within 2s")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPool_ProcessesAllQueuedWork(t *testing.T) {
	q := &queue{}
	q.left.Store(100)
	stop := start(t, &Pool{Processor: q, Workers: 4, PollInterval: 10 * time.Millisecond, Logger: quiet})
	waitFor(t, func() bool { return q.done.Load() == 100 })
	stop()
}

func TestPool_RunsWorkersConcurrently(t *testing.T) {
	q := &queue{delay: 50 * time.Millisecond}
	q.left.Store(40)
	stop := start(t, &Pool{Processor: q, Workers: 4, PollInterval: 10 * time.Millisecond, Logger: quiet})
	waitFor(t, func() bool { return q.done.Load() == 40 })
	stop()
	if got := q.maxFlight.Load(); got != 4 {
		t.Fatalf("max concurrent calls = %d, want 4", got)
	}
}

func TestPool_KeepsGoingAfterErrors(t *testing.T) {
	q := &queue{}
	q.left.Store(5)
	q.failFirst.Store(3)
	stop := start(t, &Pool{Processor: q, Workers: 1, PollInterval: 10 * time.Millisecond, Logger: quiet})
	waitFor(t, func() bool { return q.done.Load() == 5 })
	stop()
}

func TestPool_StopsPromptlyWhenIdle(t *testing.T) {
	q := &queue{} // no work at all
	stop := start(t, &Pool{Processor: q, Workers: 3, PollInterval: time.Hour, Logger: quiet})
	time.Sleep(20 * time.Millisecond)
	stop() // fails if a worker is stuck in a one-hour sleep
}

func TestPool_RejectsZeroWorkers(t *testing.T) {
	err := (&Pool{Processor: &queue{}, Workers: 0}).Run(context.Background())
	if err == nil {
		t.Fatal("Run() with Workers=0 returned nil, want an error")
	}
}

func TestProcessorFunc(t *testing.T) {
	called := false
	var p Processor = ProcessorFunc(func(context.Context) (bool, error) { called = true; return true, nil })
	if ok, err := p.ProcessNext(context.Background()); !ok || err != nil || !called {
		t.Fatalf("ProcessorFunc did not call the function: ok=%v err=%v called=%v", ok, err, called)
	}
}
