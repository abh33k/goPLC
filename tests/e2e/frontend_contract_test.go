package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func projectRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "../.."))
}

func TestPLCFrontendContract(t *testing.T) {
	root := projectRoot(t)
	html, err := os.ReadFile(filepath.Join(root, "plc-simulator/web/static/index.html"))
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile(filepath.Join(root, "plc-simulator/web/static/js/app.js"))
	if err != nil {
		t.Fatal(err)
	}
	page := string(html)
	script := string(js)
	for _, required := range []string{"simCanvas", "m1-panel", "m2-panel"} {
		if !strings.Contains(page, required) {
			t.Fatalf("index.html missing %q", required)
		}
	}
	for _, action := range []string{"/ws", "preset.ini", "login", "selectOBD", "confirmSample", "preparePrint", "startBothCycles", "setAutoFeed", "estop"} {
		if !strings.Contains(script, action) {
			t.Fatalf("app.js missing action %q", action)
		}
	}
	if !strings.Contains(page, "/static/js/app.js?v=") {
		t.Fatal("app.js cache-busting query is missing")
	}
}

func TestIPCFrontendAssetsExist(t *testing.T) {
	root := projectRoot(t)
	for _, path := range []string{
		"ipc-server/internal/webui/static/index.html",
		"ipc-server/internal/webui/static/app.js",
		"ipc-server/internal/webui/static/style.css",
	} {
		if info, err := os.Stat(filepath.Join(root, path)); err != nil || info.IsDir() {
			t.Fatalf("missing frontend asset %s", path)
		}
	}
}
