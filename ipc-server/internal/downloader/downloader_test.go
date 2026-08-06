package downloader

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/abheek/goPLC/shared/config"
)

func TestDownloadLabels(t *testing.T) {
	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Basic dXNlcjpwYXNz" {
			http.Error(w, "missing auth", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/labels/":
			_, _ = io.WriteString(w, `<html><body><a href="../ignore.txt">ignore</a><a href="batch.lbl">lbl</a><a href="label-1.prn">prn</a><a href="label-1.prn">duplicate</a></body></html>`)
		case "/labels/batch.lbl":
			_, _ = io.WriteString(w, "CODE-1\nCODE-2\n")
		case "/labels/label-1.prn":
			_, _ = io.WriteString(w, "^XA^XZ")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	d := New(config.RemoteServerConfig{Auth: config.Auth{Username: "user", Password: "pass"}}, root)
	manifest, err := d.Download(context.Background(), server.URL+"/labels/", "OBD-001", "BCID-001")
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	if manifest.Directory != filepath.Join(root, "OBD-001", "BCID-001") {
		t.Fatalf("directory = %q", manifest.Directory)
	}
	for _, name := range []string{"BCID-001.lbl", "label-1.prn"} {
		if _, err := os.Stat(filepath.Join(manifest.Directory, name)); err != nil {
			t.Fatalf("missing downloaded %s: %v", name, err)
		}
	}
}

func TestDownloadRequiresLBL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			_, _ = io.WriteString(w, `<a href="label-1.prn">prn</a>`)
			return
		}
		if r.URL.Path == "/label-1.prn" {
			_, _ = io.WriteString(w, "^XA^XZ")
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()

	_, err := New(config.RemoteServerConfig{}, t.TempDir()).Download(context.Background(), server.URL+"/", "OBD", "BCID")
	if err == nil || !strings.Contains(err.Error(), "no .lbl file") {
		t.Fatalf("error = %v, want missing lbl error", err)
	}
}

func TestDownloadRejectsUnsafeSegments(t *testing.T) {
	d := New(config.RemoteServerConfig{}, t.TempDir())
	for _, test := range []struct {
		obd  string
		bcid string
	}{
		{obd: "../outside", bcid: "BCID"},
		{obd: "OBD", bcid: "../outside"},
	} {
		_, err := d.Download(context.Background(), "http://example.test/labels/", test.obd, test.bcid)
		if err == nil || !strings.Contains(err.Error(), "invalid") {
			t.Errorf("Download(%q, %q) error = %v, want invalid path error", test.obd, test.bcid, err)
		}
	}
}

func TestResolveURL(t *testing.T) {
	for _, test := range []struct {
		base string
		raw  string
		want string
	}{
		{base: "http://example.test/api", raw: "labels/", want: "http://example.test/labels/"},
		{base: "http://example.test/api", raw: "http://cdn.test/labels/", want: "http://cdn.test/labels/"},
	} {
		got, err := ResolveURL(test.base, test.raw)
		if err != nil || got != test.want {
			t.Errorf("ResolveURL(%q, %q) = %q, %v; want %q", test.base, test.raw, got, err, test.want)
		}
	}
}
