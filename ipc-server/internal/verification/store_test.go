package verification

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStorePrepareVerifyAndReload(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}

	entry, err := store.Get("BCID-001", "OBD-001")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if entry.MAT != "MAT-001" || len(entry.Labels) != 2 {
		t.Fatalf("unexpected entry: %+v", entry)
	}

	if err := New(root).Verify("BCID-001", "OBD-001", "CODE-1"); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	reloaded, err := New(root).Get("BCID-001", "OBD-001")
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if !reloaded.Labels[0].Verified || reloaded.Labels[0].VerifiedAt == nil {
		t.Fatalf("verification was not persisted: %+v", reloaded.Labels[0])
	}

	if err := New(root).Verify("BCID-001", "OBD-001", "CODE-1"); err == nil || !strings.Contains(err.Error(), "already verified") {
		t.Fatalf("duplicate verification error = %v", err)
	}
	if err := New(root).Verify("BCID-001", "OBD-001", "UNKNOWN"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown verification error = %v", err)
	}
}

func TestParseLBL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch.lbl")
	if err := os.WriteFile(path, []byte(" CODE-1 \n\nCODE-2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	codes, err := ParseLBL(path)
	if err != nil {
		t.Fatalf("ParseLBL failed: %v", err)
	}
	if len(codes) != 2 || codes[0] != "CODE-1" || codes[1] != "CODE-2" {
		t.Fatalf("codes = %#v", codes)
	}
}
