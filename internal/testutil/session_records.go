package testutil

import (
	"context"
	"sync"
)

// SessionRecords is an in-memory core.SessionRecordStore. Engines that share it
// act like one process after another on the same session database.
type SessionRecords struct {
	Err error // returned by every call, if set

	mu      sync.Mutex
	records map[[2]string][]byte
	saves   int
}

func (r *SessionRecords) LoadSessionRecord(_ context.Context, sessionID, name string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.records[[2]string{sessionID, name}], r.Err
}

func (r *SessionRecords) SaveSessionRecord(_ context.Context, sessionID, name string, record []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Err != nil {
		return r.Err
	}
	if r.records == nil {
		r.records = make(map[[2]string][]byte)
	}
	r.records[[2]string{sessionID, name}] = record
	r.saves++
	return nil
}

// Saves returns how often a record was saved.
func (r *SessionRecords) Saves() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saves
}
