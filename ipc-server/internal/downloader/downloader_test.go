package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abheek/goPLC/shared/config"
)

func TestDownloadAuthenticatedAndAtomic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic dXNlcjpwYXNz" {
			http.Error(w, "auth", 401)
			return
		}
		switch r.URL.Path {
		case "/labels/":
			_, _ = w.Write([]byte(`<a href="batch.lbl">lbl</a><a href="label-1.prn">prn</a><a href="label-1.prn">duplicate</a>`))
		case "/labels/batch.lbl":
			_, _ = w.Write([]byte("CODE-1\nCODE-2\n"))
		case "/labels/label-1.prn":
			_, _ = w.Write([]byte("^XA^XZ"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	root := t.TempDir()
	manifest, err := New(config.RemoteServerConfig{Auth: config.Auth{Username: "user", Password: "pass"}}, root).Download(context.Background(), server.URL+"/labels/", "OBD-1", "BCID-1")
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Directory != filepath.Join(root, "OBD-1", "BCID-1") {
		t.Fatalf("directory = %s", manifest.Directory)
	}
	if _, err := os.Stat(filepath.Join(manifest.Directory, "BCID-1.lbl")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "OBD-1", ".BCID-1-download-")); err == nil {
		t.Fatal("temporary directory remains")
	}
}

func TestDownloadRejectsUnsafeAndMissingLBL(t *testing.T) {
	d := New(config.RemoteServerConfig{}, t.TempDir())
	for _, pair := range [][2]string{{"../OBD", "BCID"}, {"OBD", "../BCID"}, {"OBD/x", "BCID"}} {
		if _, err := d.Download(context.Background(), "http://example.test/", pair[0], pair[1]); err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Fatalf("pair=%v err=%v", pair, err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`<a href="only.prn">prn</a>`)) }))
	defer server.Close()
	if _, err := d.Download(context.Background(), server.URL, "OBD", "BCID"); err == nil || !strings.Contains(err.Error(), ".lbl") {
		t.Fatalf("missing lbl err=%v", err)
	}
}

func TestResolveURL(t *testing.T) {
	got, err := ResolveURL("http://example.test/api", "labels/")
	if err != nil || got != "http://example.test/labels/" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	got, err = ResolveURL("http://example.test/api", "http://cdn.test/labels/")
	if err != nil || got != "http://cdn.test/labels/" {
		t.Fatalf("absolute got=%q err=%v", got, err)
	}
}
