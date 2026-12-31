package payment

import (
	"errors"
	"testing"
)

func TestNext(t *testing.T) {
	tests := []struct {
		from    Status
		ev      EventType
		want    Status
		wantErr error
	}{
		// Allowed steps.
		{StatusNone, EventCreated, StatusCreated, nil},
		{StatusCreated, EventAuthorized, StatusAuthorized, nil},
		{StatusCreated, EventFailed, StatusFailed, nil},
		{StatusAuthorized, EventCaptured, StatusCaptured, nil},
		{StatusAuthorized, EventFailed, StatusFailed, nil},
		{StatusCaptured, EventRefunded, StatusRefunded, nil},

		// Stale events: already reached or passed → no change, no error.
		{StatusCreated, EventCreated, StatusCreated, nil},
		{StatusAuthorized, EventCreated, StatusAuthorized, nil},
		{StatusAuthorized, EventAuthorized, StatusAuthorized, nil},
		{StatusCaptured, EventAuthorized, StatusCaptured, nil},
		{StatusRefunded, EventCaptured, StatusRefunded, nil},
		{StatusFailed, EventAuthorized, StatusFailed, nil},
		{StatusFailed, EventFailed, StatusFailed, nil},

		// Arrived too early: may become valid after an earlier event.
		{StatusNone, EventAuthorized, StatusNone, ErrInvalidTransition},
		{StatusCreated, EventCaptured, StatusCreated, ErrInvalidTransition},
		{StatusAuthorized, EventRefunded, StatusAuthorized, ErrInvalidTransition},

		// Contradicts the current status: never valid.
		{StatusFailed, EventCaptured, StatusFailed, ErrInvalidTransition},
		{StatusCaptured, EventFailed, StatusCaptured, ErrInvalidTransition},
		{StatusRefunded, EventFailed, StatusRefunded, ErrInvalidTransition},

		// Unknown event type.
		{StatusCreated, EventType("payment.teleported"), StatusCreated, ErrUnknownEvent},
	}

	for _, tt := range tests {
		t.Run(string(tt.from)+"+"+string(tt.ev), func(t *testing.T) {
			got, err := Next(tt.from, tt.ev)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == nil && err != nil) {
				t.Fatalf("Next(%q, %q) error = %v, want %v", tt.from, tt.ev, err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("Next(%q, %q) = %q, want %q", tt.from, tt.ev, got, tt.want)
			}
		})
	}
}

func TestParseEventType(t *testing.T) {
	if _, err := ParseEventType("payment.captured"); err != nil {
		t.Fatalf("known type: %v", err)
	}
	if _, err := ParseEventType("payment.unknown"); !errors.Is(err, ErrUnknownEvent) {
		t.Fatalf("unknown type: got %v, want ErrUnknownEvent", err)
	}
}
