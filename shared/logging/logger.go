package logging

import (
	"fmt"
	"io"
	"os"
	"sync"
	"time"
)

// Level represents the log level
type Level string

const (
	LevelInfo  Level = "INFO"
	LevelError Level = "ERROR"
	LevelDebug Level = "DEBUG"
	LevelWarn  Level = "WARN"
)

// Entry represents a single log entry
type Entry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     Level     `json:"level"`
	Message   string    `json:"message"`
	Source    string    `json:"source,omitempty"`
}

// Logger provides structured logging with buffering
type Logger struct {
	mu          sync.RWMutex
	entries     []Entry
	maxEntries  int
	subscribers []chan Entry
	output      io.Writer
}

// NewLogger creates a new logger
func NewLogger(maxEntries int) *Logger {
	if maxEntries <= 0 {
		maxEntries = 500
	}
	return &Logger{
		entries:    make([]Entry, 0, maxEntries),
		maxEntries: maxEntries,
		output:     os.Stdout,
	}
}

// Log adds a log entry
func (l *Logger) Log(level Level, message string, source ...string) {
	entry := Entry{
		Timestamp: time.Now(),
		Level:     level,
		Message:   message,
	}
	if len(source) > 0 {
		entry.Source = source[0]
	}

	l.mu.Lock()
	l.entries = append(l.entries, entry)
	if len(l.entries) > l.maxEntries {
		l.entries = l.entries[1:]
	}
	l.mu.Unlock()

	// Notify subscribers
	l.mu.RLock()
	for _, sub := range l.subscribers {
		select {
		case sub <- entry:
		default:
			// Skip if subscriber is full
		}
	}
	l.mu.RUnlock()

	l.mu.RLock()
	output := l.output
	l.mu.RUnlock()
	if output == nil {
		output = os.Stdout
	}
	fmt.Fprintf(output, "[%s] %s: %s\n", entry.Timestamp.Format("15:04:05"), entry.Level, entry.Message)
}

// SetOutput changes the destination used for live structured log output.
func (l *Logger) SetOutput(output io.Writer) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if output == nil {
		output = os.Stdout
	}
	l.output = output
}

// Info logs an info message
func (l *Logger) Info(message string, source ...string) {
	l.Log(LevelInfo, message, source...)
}

// Error logs an error message
func (l *Logger) Error(message string, source ...string) {
	l.Log(LevelError, message, source...)
}

// Debug logs a debug message
func (l *Logger) Debug(message string, source ...string) {
	l.Log(LevelDebug, message, source...)
}

// Warn logs a warning message
func (l *Logger) Warn(message string, source ...string) {
	l.Log(LevelWarn, message, source...)
}

// Entries returns the recent log entries
func (l *Logger) Entries() []Entry {
	l.mu.RLock()
	defer l.mu.RUnlock()
	result := make([]Entry, len(l.entries))
	copy(result, l.entries)
	return result
}

// Subscribe returns a channel that receives new log entries
func (l *Logger) Subscribe() chan Entry {
	ch := make(chan Entry, 100)
	l.mu.Lock()
	l.subscribers = append(l.subscribers, ch)
	l.mu.Unlock()
	return ch
}

// Unsubscribe removes a subscription channel
func (l *Logger) Unsubscribe(ch chan Entry) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i, sub := range l.subscribers {
		if sub == ch {
			l.subscribers = append(l.subscribers[:i], l.subscribers[i+1:]...)
			close(ch)
			break
		}
	}
}

// WriteToFile writes log entries to a file
func (l *Logger) WriteToFile(path string) error {
	l.mu.RLock()
	defer l.mu.RUnlock()

	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()

	for _, entry := range l.entries {
		line := fmt.Sprintf("[%s] %s [%s] %s\n",
			entry.Timestamp.Format("2006-01-02 15:04:05"),
			entry.Level,
			entry.Source,
			entry.Message)
		if _, err := f.WriteString(line); err != nil {
			return err
		}
	}

	return nil
}
