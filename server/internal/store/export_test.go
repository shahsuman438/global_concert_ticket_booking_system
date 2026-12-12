package store

import "testing"

// NewTestFixture gives the store_test package an isolated event and its user.
func NewTestFixture(t *testing.T, inventory map[string]int) (st *Store, eventID, userID string) {
	f := newFixture(t, inventory)
	return f.store, f.eventID, f.userID
}
