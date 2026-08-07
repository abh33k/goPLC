package logging

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDailyFileWriterRollsOverByDate(t *testing.T) {
	dir := t.TempDir()
	w, err := NewDailyFileWriter(dir, "ipc")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	current := time.Date(2026, time.August, 7, 23, 59, 0, 0, time.Local)
	w.now = func() time.Time { return current }
	if _, err := w.Write([]byte("first\n")); err != nil {
		t.Fatal(err)
	}

	current = current.Add(2 * time.Minute)
	if _, err := w.Write([]byte("second\n")); err != nil {
		t.Fatal(err)
	}

	firstPath := filepath.Join(dir, "2026-08-07.ipc.log")
	secondPath := filepath.Join(dir, "2026-08-08.ipc.log")
	first, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(secondPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != "first\n" || string(second) != "second\n" {
		t.Fatalf("unexpected rollover contents: %q / %q", first, second)
	}
}

func TestDailyFileWriterConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	w, err := NewDailyFileWriter(dir, "plc")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()

	var group sync.WaitGroup
	for i := 0; i < 20; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			_, _ = w.Write([]byte("entry\n"))
		}()
	}
	group.Wait()

	data, err := os.ReadFile(filepath.Join(dir, time.Now().Format("2006-01-02")+".plc.log"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), "entry\n"); got != 20 {
		t.Fatalf("got %d entries, want 20", got)
	}
}
