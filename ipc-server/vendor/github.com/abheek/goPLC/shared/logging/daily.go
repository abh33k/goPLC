package logging

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// DailyFileWriter appends log bytes to a component-specific file and rotates
// automatically when the local calendar date changes.
type DailyFileWriter struct {
	mu        sync.Mutex
	directory string
	component string
	now       func() time.Time
	date      string
	file      *os.File
}

// NewDailyFileWriter creates a writer rooted at directory. Files are named
// YYYY-MM-DD.<component>.log.
func NewDailyFileWriter(directory, component string) (*DailyFileWriter, error) {
	if directory == "" {
		directory = "applogs"
	}
	if component == "" {
		return nil, fmt.Errorf("log component is required")
	}
	return &DailyFileWriter{
		directory: directory,
		component: component,
		now:       time.Now,
	}, nil
}

func (w *DailyFileWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := w.ensureFileLocked(); err != nil {
		return 0, err
	}
	return w.file.Write(p)
}

// Close closes the currently active daily file.
func (w *DailyFileWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	err := w.file.Close()
	w.file = nil
	w.date = ""
	return err
}

func (w *DailyFileWriter) ensureFileLocked() error {
	today := w.now().Format("2006-01-02")
	if w.file != nil && w.date == today {
		return nil
	}
	if w.file != nil {
		if err := w.file.Close(); err != nil {
			return err
		}
		w.file = nil
	}
	if err := os.MkdirAll(w.directory, 0755); err != nil {
		return fmt.Errorf("create log directory: %w", err)
	}
	path := filepath.Join(w.directory, fmt.Sprintf("%s.%s.log", today, w.component))
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("open daily log %s: %w", path, err)
	}
	w.file = file
	w.date = today
	return nil
}

var _ io.Writer = (*DailyFileWriter)(nil)
