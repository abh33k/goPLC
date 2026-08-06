package session

import "sync"

// Session tracks IPC state for a logged-in operator.
type Session struct {
	User            string
	Workstation     string
	OBD             string
	BCID            string
	ClearID         string
	Material        string
	Lot             string
	LabelQty        string
	SampleConfirmed bool
}

var (
	store = map[string]*Session{}
	mu    sync.RWMutex
)

func Get(operator string) *Session {
	mu.RLock()
	defer mu.RUnlock()
	return store[operator]
}

func Set(operator string, s *Session) {
	mu.Lock()
	defer mu.Unlock()
	store[operator] = s
}

func Delete(operator string) {
	mu.Lock()
	defer mu.Unlock()
	delete(store, operator)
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
