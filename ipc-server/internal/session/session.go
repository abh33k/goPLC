package session

import (
	"sync"
	"time"
)

// Session tracks the operator and batch context for a PLC. The session is keyed
// by the PLC ID (plc.M1/plc.M2), so every IPC request identifies itself by its
// PLC rather than by an operator name.
type Session struct {
	Operator        string
	OBD             string
	WKST            string
	BCID            string
	ClearID         string
	MAT             string
	LOT             string
	QTY             string
	SampleConfirmed bool
	LabelsPrinted   int
	BatchComplete   bool
	// Resumed marks a batch re-entered by BCID via IPCResumeBatch; it enables
	// reprint semantics in PrintRequest for labels printed but never verified.
	Resumed  bool
	LoginAt  time.Time
	LastSeen time.Time
}

var (
	store = map[string]*Session{}
	mu    sync.RWMutex
)

func Get(plcID string) *Session {
	mu.RLock()
	defer mu.RUnlock()
	return store[plcID]
}

// Reset replaces any stale session for plcID with a fresh one. Login uses it so
// a re-login starts from an empty batch context.
func Reset(plcID string, s *Session) {
	mu.Lock()
	defer mu.Unlock()
	now := time.Now()
	s.LoginAt = now
	s.LastSeen = now
	store[plcID] = s
}

// Set creates or refreshes a session. Existing sessions only get LastSeen
// refreshed; use Reset to install a clean session.
func Set(plcID string, s *Session) {
	mu.Lock()
	defer mu.Unlock()
	now := time.Now()
	if existing, ok := store[plcID]; ok {
		existing.LastSeen = now
		return
	}
	s.LoginAt = now
	s.LastSeen = now
	store[plcID] = s
}

// Update applies fn to the live session under the store lock so field writes
// are not lost to concurrent readers.
func Update(plcID string, fn func(*Session)) {
	mu.Lock()
	defer mu.Unlock()
	if s, ok := store[plcID]; ok {
		s.LastSeen = time.Now()
		fn(s)
	}
}

func Delete(plcID string) {
	mu.Lock()
	defer mu.Unlock()
	delete(store, plcID)
}

func Keys() []string {
	mu.RLock()
	defer mu.RUnlock()
	keys := make([]string, 0, len(store))
	for k := range store {
		keys = append(keys, k)
	}
	return keys
}

func Sessions() map[string]*Session {
	mu.RLock()
	defer mu.RUnlock()
	result := make(map[string]*Session, len(store))
	for k, v := range store {
		cp := *v
		result[k] = &cp
	}
	return result
}
