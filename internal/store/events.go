package store

import (
	"context"
	"errors"
)

// SaveEvent stores e once per (Provider, EventID).
//
// It returns inserted=true when the event is new and inserted=false when an
// event with the same (Provider, EventID) is already stored — a duplicate
// delivery. A duplicate is not an error.
//
// It must stay correct when the same event arrives in several requests at
// the same moment: exactly one call returns inserted=true. That is why it
// relies on the UNIQUE constraint and a single INSERT … ON CONFLICT DO NOTHING
// instead of "SELECT, then INSERT if absent", which has a race between the
// two statements.
func (s *Store) SaveEvent(ctx context.Context, e Event) (inserted bool, err error) {
	// TODO(step 3): one INSERT … ON CONFLICT … DO NOTHING, then look at how many
	// rows it affected. Tests: TestSaveEvent_* in store_test.go (need PostgreSQL).
	return false, errors.New("TODO(step 3): SaveEvent is not implemented")
}
