// Package payment holds the payment lifecycle: statuses, event types and
// the rules for moving from one status to the next.
package payment

import (
	"errors"
	"fmt"
)

// Status is the current state of a payment.
type Status string

const (
	StatusNone       Status = "" // the payment is not known yet
	StatusCreated    Status = "created"
	StatusAuthorized Status = "authorized"
	StatusCaptured   Status = "captured"
	StatusFailed     Status = "failed"
	StatusRefunded   Status = "refunded"
)

// EventType is the type of a webhook event sent by the provider.
type EventType string

const (
	EventCreated    EventType = "payment.created"
	EventAuthorized EventType = "payment.authorized"
	EventCaptured   EventType = "payment.captured"
	EventFailed     EventType = "payment.failed"
	EventRefunded   EventType = "payment.refunded"
)

var (
	ErrUnknownEvent = errors.New("payment: unknown event type")
	// ErrInvalidTransition means the event does not fit the current status.
	// It may be temporary: the provider can deliver events out of order,
	// so the worker retries such events with a delay.
	ErrInvalidTransition = errors.New("payment: invalid transition")
)

// ParseEventType validates a raw event type from a webhook body.
func ParseEventType(s string) (EventType, error) {
	switch e := EventType(s); e {
	case EventCreated, EventAuthorized, EventCaptured, EventFailed, EventRefunded:
		return e, nil
	}
	return "", fmt.Errorf("%w: %q", ErrUnknownEvent, s)
}

// Next returns the status a payment moves to when event ev is applied to it
// in status from.
//
// Lifecycle:
//
//	none ──created──▶ created ──authorized──▶ authorized ──captured──▶ captured ──refunded──▶ refunded
//	                     │                        │
//	                     └────────failed──────────┴──────▶ failed
//
// Rules:
//  1. An event whose target status the payment has already reached or passed
//     is stale (a duplicate or a late, out-of-order delivery). Next returns
//     from unchanged and a nil error, so the event is acknowledged and skipped.
//     "Passed" means: created → {created}; authorized → {created, authorized};
//     captured → {created, authorized, captured}; refunded → {created,
//     authorized, captured, refunded}; failed → {created, authorized, failed}.
//  2. An event that is an allowed next step returns its target status.
//  3. Anything else returns from and an error wrapping ErrInvalidTransition.
//  4. An unknown event type returns from and an error wrapping ErrUnknownEvent.
func Next(from Status, ev EventType) (Status, error) {
	// TODO(step 2): implement Next. Decide how to describe the lifecycle in data
	// (maps, a switch, a table) — the doc comment above lists every rule;
	// state_test.go checks each pair of status and event.
	return from, errors.New("TODO(step 2): Next is not implemented")
}
