package session

import (
	"sync"
	"time"
)

// Session represents an active operator session
type Session struct {
	User        string    `json:"user"`
	Workstation string    `json:"workstation"`
	OBD         string    `json:"obd"`
	BCID        string    `json:"bcid"`
	ClearID     string    `json:"clear_id"`
	Material    string    `json:"material"`
	Lot         string    `json:"lot"`
	LabelQty    int       `json:"label_qty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Store is a thread-safe session store
type Store struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

// NewStore creates a new session store
func NewStore() *Store {
	return &Store{
		sessions: make(map[string]*Session),
	}
}

// Get retrieves a session by operator ID
func (s *Store) Get(operator string) (*Session, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	session, ok := s.sessions[toUpperCase(operator)]
	return session, ok
}

// Set creates or updates a session
func (s *Store) Set(operator string, session *Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := toUpperCase(operator)
	session.UpdatedAt = time.Now()
	if _, exists := s.sessions[key]; !exists {
		session.CreatedAt = time.Now()
	}
	s.sessions[key] = session
}

// Delete removes a session
func (s *Store) Delete(operator string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, toUpperCase(operator))
}

// Keys returns all active session keys
func (s *Store) Keys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	keys := make([]string, 0, len(s.sessions))
	for k := range s.sessions {
		keys = append(keys, k)
	}
	return keys
}

// Sessions returns a copy of all sessions
func (s *Store) Sessions() []*Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sessions := make([]*Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		sessCopy := *sess
		sessions = append(sessions, &sessCopy)
	}
	return sessions
}

// Count returns the number of active sessions
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.sessions)
}

func toUpperCase(s string) string {
	result := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 32
		}
		result[i] = c
	}
	return string(result)
}
