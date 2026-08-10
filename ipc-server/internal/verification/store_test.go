package verification

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func preparedStore(t *testing.T) (*Store, string) {
	t.Helper()
	root := t.TempDir()
	s := New(root)
	if err := s.Prepare("BCID", "OBD", "MAT", "LOT", []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestPrepareVerifyReloadAndDuplicate(t *testing.T) {
	s, _ := preparedStore(t)
	if err := s.Verify("BCID", "OBD", "CODE-1"); err != nil {
		t.Fatal(err)
	}
	loaded, err := New(s.root).Get("BCID", "OBD")
	if err != nil || !loaded.Labels[0].HasPassed() {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	if err := s.Verify("BCID", "OBD", "CODE-1"); err == nil || !strings.Contains(err.Error(), "already verified") {
		t.Fatalf("duplicate err=%v", err)
	}
	if err := s.Verify("BCID", "OBD", "UNKNOWN"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown err=%v", err)
	}
}

func TestPrintAndApplyTracking(t *testing.T) {
	s, _ := preparedStore(t)
	if err := s.TrackPrint("BCID", "OBD", 1); err != nil {
		t.Fatal(err)
	}
	if err := s.TrackPrint("BCID", "OBD", 1); err != nil {
		t.Fatal(err)
	}
	if code, err := s.ApplyNext("BCID", "OBD"); err != nil || code != "CODE-1" {
		t.Fatalf("apply code=%q err=%v", code, err)
	}
	ledger, _ := s.Get("BCID", "OBD")
	if len(ledger.Labels[0].Prints) != 2 || len(ledger.Labels[0].Applied) != 1 {
		t.Fatalf("label=%+v", ledger.Labels[0])
	}
	if s.CurrentSeq("BCID") != 1 {
		t.Fatalf("current seq=%d", s.CurrentSeq("BCID"))
	}
	if err := s.TrackPrint("BCID", "OBD", 99); err == nil {
		t.Fatal("out of range print should fail")
	}
}

func TestVerifiedCodesAndReset(t *testing.T) {
	s, _ := preparedStore(t)
	if codes, err := s.VerifiedCodes("BCID", "OBD"); err != nil || len(codes) != 0 {
		t.Fatalf("initial codes=%v err=%v", codes, err)
	}
	_ = s.Verify("BCID", "OBD", "CODE-2")
	codes, _ := s.VerifiedCodes("BCID", "OBD")
	if len(codes) != 1 || codes[0] != "CODE-2" {
		t.Fatalf("codes=%v", codes)
	}
	if err := s.ResetPrintTracking("OBD", "BCID"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("BCID", "OBD"); !os.IsNotExist(err) {
		t.Fatalf("get after reset err=%v", err)
	}
}

func TestParseLBL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "batch.lbl")
	if err := os.WriteFile(path, []byte(" CODE-1\n\nCODE-2 \n"), 0644); err != nil {
		t.Fatal(err)
	}
	codes, err := ParseLBL(path)
	if err != nil || len(codes) != 2 || codes[0] != "CODE-1" || codes[1] != "CODE-2" {
		t.Fatalf("codes=%v err=%v", codes, err)
	}
}
