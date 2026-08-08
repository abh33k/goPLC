package verification

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStorePrepareVerifyAndReload(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}

	ledger, err := store.Get("BCID-001", "OBD-001")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if ledger.MAT != "MAT-001" || len(ledger.Labels) != 2 {
		t.Fatalf("unexpected ledger: %+v", ledger)
	}
	if ledger.Labels[0].Seq != 1 || ledger.Labels[0].LabelCode != "CODE-1" {
		t.Fatalf("unexpected label 0: %+v", ledger.Labels[0])
	}
	if ledger.Labels[1].Seq != 2 || ledger.Labels[1].LabelCode != "CODE-2" {
		t.Fatalf("unexpected label 1: %+v", ledger.Labels[1])
	}

	if err := New(root).Verify("BCID-001", "OBD-001", "CODE-1"); err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	reloaded, err := New(root).Get("BCID-001", "OBD-001")
	if err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	if !reloaded.Labels[0].HasPassed() || reloaded.Labels[0].VerifiedAt() == nil {
		t.Fatalf("verification was not persisted: %+v", reloaded.Labels[0])
	}

	if err := New(root).Verify("BCID-001", "OBD-001", "CODE-1"); err == nil || !strings.Contains(err.Error(), "already verified") {
		t.Fatalf("duplicate verification error = %v", err)
	}
	reloaded2, _ := New(root).Get("BCID-001", "OBD-001")
	if len(reloaded2.Labels[0].Verified) != 2 {
		t.Fatalf("expected 2 verify attempts, got %d", len(reloaded2.Labels[0].Verified))
	}
	if reloaded2.Labels[0].Verified[1].Passed {
		t.Fatalf("duplicate attempt should be recorded as failed")
	}
	if reloaded2.Labels[0].Verified[1].Reason != "already-verified" {
		t.Fatalf("duplicate reason: %q", reloaded2.Labels[0].Verified[1].Reason)
	}

	if err := New(root).Verify("BCID-001", "OBD-001", "UNKNOWN"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("unknown verification error = %v", err)
	}
}

func TestTrackPrint(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatal(err)
	}

	if err := store.TrackPrint("BCID-001", "OBD-001", 1); err != nil {
		t.Fatalf("TrackPrint seq=1: %v", err)
	}
	if err := store.TrackPrint("BCID-001", "OBD-001", 1); err != nil {
		t.Fatalf("TrackPrint seq=1 reprint: %v", err)
	}
	if err := store.TrackPrint("BCID-001", "OBD-001", 2); err != nil {
		t.Fatalf("TrackPrint seq=2: %v", err)
	}

	ledger, _ := store.Get("BCID-001", "OBD-001")
	if len(ledger.Labels[0].Prints) != 2 {
		t.Fatalf("CODE-1 prints: want 2, got %d", len(ledger.Labels[0].Prints))
	}
	if len(ledger.Labels[1].Prints) != 1 {
		t.Fatalf("CODE-2 prints: want 1, got %d", len(ledger.Labels[1].Prints))
	}

	if seq := store.CurrentSeq("BCID-001"); seq != 2 {
		t.Fatalf("CurrentSeq: want 2, got %d", seq)
	}

	if err := store.TrackPrint("BCID-001", "OBD-001", 99); err == nil {
		t.Fatal("TrackPrint with out-of-range seq should fail")
	}
}

func TestApplyLabel(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1"}); err != nil {
		t.Fatal(err)
	}

	if err := store.ApplyLabel("BCID-001", "OBD-001", "CODE-1"); err != nil {
		t.Fatalf("ApplyLabel: %v", err)
	}
	if err := store.ApplyLabel("BCID-001", "OBD-001", "CODE-1"); err != nil {
		t.Fatalf("ApplyLabel duplicate: %v", err)
	}

	ledger, _ := store.Get("BCID-001", "OBD-001")
	if len(ledger.Labels[0].Applied) != 2 {
		t.Fatalf("applied: want 2, got %d", len(ledger.Labels[0].Applied))
	}

	if err := store.ApplyLabel("BCID-001", "OBD-001", "UNKNOWN"); err == nil {
		t.Fatal("ApplyLabel with unknown code should fail")
	}
}

func TestVerifiedCodes(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatal(err)
	}

	codes, err := store.VerifiedCodes("BCID-001", "OBD-001")
	if err != nil || len(codes) != 0 {
		t.Fatalf("before verify: codes=%v err=%v", codes, err)
	}

	_ = store.Verify("BCID-001", "OBD-001", "CODE-1")
	codes, _ = store.VerifiedCodes("BCID-001", "OBD-001")
	if len(codes) != 1 || codes[0] != "CODE-1" {
		t.Fatalf("after verify: codes=%v", codes)
	}

	_ = store.Verify("BCID-001", "OBD-001", "CODE-1")
	codes, _ = store.VerifiedCodes("BCID-001", "OBD-001")
	if len(codes) != 1 {
		t.Fatalf("duplicate verify should not add to verified set: codes=%v", codes)
	}
}

func TestCurrentSeqBeforeAnyPrint(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatal(err)
	}
	if seq := store.CurrentSeq("BCID-001"); seq != 0 {
		t.Fatalf("before any print CurrentSeq = %d, want 0", seq)
	}
}

func TestResetPrintTracking(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1"}); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetPrintTracking("OBD-001", "BCID-001"); err != nil {
		t.Fatalf("ResetPrintTracking: %v", err)
	}
	if _, err := store.Get("BCID-001", "OBD-001"); err == nil {
		t.Fatal("expected error after reset")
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

func TestVerifyAttemptTimestamps(t *testing.T) {
	root := t.TempDir()
	store := New(root)
	if err := store.Prepare("BCID-001", "OBD-001", "MAT-001", "LOT-001", []string{"CODE-1"}); err != nil {
		t.Fatal(err)
	}

	_ = store.Verify("BCID-001", "OBD-001", "CODE-1")
	ledger, _ := store.Get("BCID-001", "OBD-001")
	first := ledger.Labels[0].Verified[0]
	if !first.Passed || first.At.IsZero() {
		t.Fatalf("first verify: passed=%v at=%v", first.Passed, first.At)
	}
	passedAt := first.At

	time.Sleep(time.Millisecond)
	_ = store.Verify("BCID-001", "OBD-001", "CODE-1")
	ledger, _ = store.Get("BCID-001", "OBD-001")
	second := ledger.Labels[0].Verified[1]
	if second.Passed || second.Reason != "already-verified" {
		t.Fatalf("second verify: passed=%v reason=%q", second.Passed, second.Reason)
	}
	if !second.At.After(passedAt) {
		t.Fatal("second attempt should have a later timestamp")
	}
}
