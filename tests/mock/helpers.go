package mock

import (
	"os"
	"path/filepath"
	"testing"
)

func WriteLBL(t testing.TB, root, obd, bcid string, codes ...string) {
	t.Helper()
	dir := filepath.Join(root, obd, bcid)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("create label directory: %v", err)
	}
	data := ""
	for _, code := range codes {
		data += code + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, bcid+".lbl"), []byte(data), 0644); err != nil {
		t.Fatalf("write label file: %v", err)
	}
}

func WritePRN(t testing.TB, root, obd, bcid, name, content string) {
	t.Helper()
	dir := filepath.Join(root, obd, bcid)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("create label directory: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
		t.Fatalf("write printer file: %v", err)
	}
}
