package batches

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestManifestListAndDetails(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "OBD", "BCID"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "OBD", "BCID", "BCID.lbl"), []byte("CODE-1\nCODE-2\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(root, Manifest{OBD: "OBD", BCID: "BCID", Material: "MAT", Lot: "LOT", Quantity: 2, DownloadedAt: time.Now(), DownloadedFiles: []string{"BCID.lbl"}}); err != nil {
		t.Fatal(err)
	}
	items, err := List(root)
	if err != nil || len(items) != 1 || items[0].LabelsTotal != 2 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	details, err := Details(root, "OBD", "BCID")
	if err != nil || len(details) != 2 || details[0].LabelCode != "CODE-1" {
		t.Fatalf("details=%+v err=%v", details, err)
	}
	if err := Remove(root, "OBD", "BCID"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "OBD", "BCID")); !os.IsNotExist(err) {
		t.Fatalf("batch remains: %v", err)
	}
}

func TestBatchPathValidationAndEmptyList(t *testing.T) {
	if _, err := List(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(t.TempDir(), Manifest{OBD: "../bad", BCID: "BCID"}); err == nil {
		t.Fatal("unsafe OBD accepted")
	}
	if err := Remove(t.TempDir(), "OBD", "../bad"); err == nil {
		t.Fatal("unsafe BCID accepted")
	}
}
