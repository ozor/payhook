package worker

import "time"

// Backoff returns the delay before retry number attempt (1 after the first
// failure): base, 2·base, 4·base, … — doubling each time, never above max.
// An attempt below 1 is treated as 1.
//
// It must not overflow for large attempt values: stop doubling as soon as
// the delay reaches max instead of computing base << (attempt-1).
func Backoff(attempt int, base, max time.Duration) time.Duration {
	// TODO(step 4): implement Backoff. Tests: backoff_test.go.
	return 0
}
