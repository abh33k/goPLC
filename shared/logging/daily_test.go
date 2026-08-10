package logging

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDailyFileWriterCreatesAndAppends(t *testing.T) {
	dir := t.TempDir()
	w, err := NewDailyFileWriter(dir, "plc")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte("first\n")); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, time.Now().Format("2006-01-02")+".plc.log")
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first\n" {
		t.Fatalf("log contents = %q", data)
	}
}

func TestDailyFileWriterRequiresComponent(t *testing.T) {
	if _, err := NewDailyFileWriter(t.TempDir(), ""); err == nil {
		t.Fatal("expected missing component error")
	}
}

func TestLoggerRetainsBoundedEntriesAndPublishes(t *testing.T) {
	l := NewLogger(2)
	ch := l.Subscribe()
	l.Info("one", "test")
	l.Error("two")
	l.Debug("three")
	entries := l.Entries()
	if len(entries) != 2 || entries[0].Message != "two" || entries[1].Message != "three" {
		t.Fatalf("entries = %+v", entries)
	}
	select {
	case entry := <-ch:
		if entry.Message != "one" {
			t.Fatalf("first notification = %q", entry.Message)
		}
	case <-time.After(time.Second):
		t.Fatal("missing log notification")
	}
	l.Unsubscribe(ch)
}

func TestLoggerWriteToFile(t *testing.T) {
	l := NewLogger(10)
	l.SetOutput(nil)
	l.Warn("warning")
	path := filepath.Join(t.TempDir(), "entries.log")
	if err := l.WriteToFile(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "warning") {
		t.Fatalf("file does not contain entry: %q", data)
	}
}
