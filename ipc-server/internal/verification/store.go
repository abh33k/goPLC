package verification

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type VerifyAttempt struct {
	At     time.Time `json:"at"`
	Passed bool      `json:"passed"`
	Reason string    `json:"reason,omitempty"`
}

type LabelRecord struct {
	Seq       int             `json:"seq"`
	LabelCode string          `json:"label_code"`
	Prints    []time.Time     `json:"prints"`
	Applied   []time.Time     `json:"applied"`
	Verified  []VerifyAttempt `json:"verified"`
}

func (l *LabelRecord) HasPassed() bool {
	for _, v := range l.Verified {
		if v.Passed {
			return true
		}
	}
	return false
}

func (l *LabelRecord) VerifiedAt() *time.Time {
	for _, v := range l.Verified {
		if v.Passed {
			return &v.At
		}
	}
	return nil
}

type Ledger struct {
	BCID      string        `json:"bcid"`
	OBD       string        `json:"obd"`
	MAT       string        `json:"mat"`
	LOT       string        `json:"lot"`
	Labels    []LabelRecord `json:"labels"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type Store struct {
	root string
}

var mu sync.Mutex

func New(root string) *Store {
	if root == "" {
		root = "LabelDL"
	}
	return &Store{root: root}
}

// Prepare seeds the ledger for a batch. An existing ledger for the same BCID
// is merged rather than overwritten, so re-preparing a resumed batch keeps
// every print/apply/verify record already on disk.
func (s *Store) Prepare(bcid, obd, mat, lot string, codes []string) error {
	if bcid == "" || obd == "" {
		return fmt.Errorf("BCID and OBD are required")
	}
	if len(codes) == 0 {
		return fmt.Errorf("no label codes found")
	}

	mu.Lock()
	defer mu.Unlock()
	now := time.Now()

	previous := make(map[string]LabelRecord)
	createdAt := now
	if existing, err := s.readLedgerLocked(bcid, obd); err == nil {
		createdAt = existing.CreatedAt
		for _, l := range existing.Labels {
			previous[l.LabelCode] = l
		}
	}

	labels := make([]LabelRecord, len(codes))
	for i, code := range codes {
		if p, ok := previous[code]; ok {
			labels[i] = p
			labels[i].Seq = i + 1
		} else {
			labels[i] = LabelRecord{Seq: i + 1, LabelCode: code}
		}
	}

	ledger := Ledger{
		BCID: bcid, OBD: obd, MAT: mat, LOT: lot,
		Labels: labels, CreatedAt: createdAt, UpdatedAt: now,
	}
	return s.writeLedgerLocked(ledger)
}

func (s *Store) Get(bcid, obd string) (*Ledger, error) {
	mu.Lock()
	defer mu.Unlock()
	path := s.ledgerPath(obd, bcid)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ledger Ledger
	if err := json.Unmarshal(data, &ledger); err != nil {
		return nil, fmt.Errorf("decode ledger: %w", err)
	}
	return &ledger, nil
}

func (s *Store) Verify(bcid, obd, bc2d string) error {
	if bc2d == "" {
		return fmt.Errorf("BC2D is required")
	}

	mu.Lock()
	defer mu.Unlock()
	path := s.ledgerPath(obd, bcid)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no verification data for BCID %s", bcid)
	}
	var ledger Ledger
	if err := json.Unmarshal(data, &ledger); err != nil {
		return fmt.Errorf("decode ledger: %w", err)
	}

	now := time.Now()
	for i := range ledger.Labels {
		if ledger.Labels[i].LabelCode != bc2d {
			continue
		}
		if ledger.Labels[i].HasPassed() {
			ledger.Labels[i].Verified = append(ledger.Labels[i].Verified,
				VerifyAttempt{At: now, Passed: false, Reason: "already-verified"})
			ledger.UpdatedAt = now
			_ = s.writeLedgerLocked(ledger)
			return fmt.Errorf("BC2D %s already verified", bc2d)
		}
		ledger.Labels[i].Verified = append(ledger.Labels[i].Verified,
			VerifyAttempt{At: now, Passed: true})
		ledger.UpdatedAt = now
		return s.writeLedgerLocked(ledger)
	}
	return fmt.Errorf("BC2D %s not found", bc2d)
}

func (s *Store) TrackPrint(bcid, obd string, seq int) error {
	mu.Lock()
	defer mu.Unlock()

	ledger, err := s.readLedgerLocked(bcid, obd)
	if err != nil {
		ledger = &Ledger{BCID: bcid, OBD: obd, CreatedAt: time.Now()}
	}

	idx := seq - 1
	if idx < 0 || idx >= len(ledger.Labels) {
		return fmt.Errorf("seq %d out of range", seq)
	}

	now := time.Now()
	ledger.Labels[idx].Prints = append(ledger.Labels[idx].Prints, now)
	ledger.UpdatedAt = now
	return s.writeLedgerLocked(*ledger)
}

// ApplyNext records the application of the first printed-not-applied label and
// returns its code. The single robot arm applies labels in print order, so the
// next label to be pasted is always the earliest sequence that still owes an
// application: one per print. A re-printed label (resumed batch or fault
// reprint) therefore becomes applicable again without resetting its history.
// This is correct under pipelining where the print of label N+1 completes
// before label N is pasted.
func (s *Store) ApplyNext(bcid, obd string) (string, error) {
	mu.Lock()
	defer mu.Unlock()

	ledger, err := s.readLedgerLocked(bcid, obd)
	if err != nil {
		return "", fmt.Errorf("no ledger for BCID %s", bcid)
	}

	now := time.Now()
	for i := range ledger.Labels {
		if len(ledger.Labels[i].Prints) == 0 ||
			len(ledger.Labels[i].Applied) >= len(ledger.Labels[i].Prints) {
			continue
		}
		ledger.Labels[i].Applied = append(ledger.Labels[i].Applied, now)
		ledger.UpdatedAt = now
		if err := s.writeLedgerLocked(*ledger); err != nil {
			return "", err
		}
		return ledger.Labels[i].LabelCode, nil
	}
	return "", fmt.Errorf("no printed label awaiting application for BCID %s", bcid)
}

// ApplyCode records application against the exact label code emitted by the
// cell. This keeps physical application aligned with verification even when
// print and robot events are pipelined or a label has been reprinted.
func (s *Store) ApplyCode(bcid, obd, code string) error {
	if code == "" {
		return fmt.Errorf("label code required for BCID %s", bcid)
	}

	mu.Lock()
	defer mu.Unlock()

	ledger, err := s.readLedgerLocked(bcid, obd)
	if err != nil {
		return fmt.Errorf("no ledger for BCID %s", bcid)
	}
	for i := range ledger.Labels {
		label := &ledger.Labels[i]
		if label.LabelCode != code {
			continue
		}
		if len(label.Prints) == 0 || len(label.Applied) >= len(label.Prints) {
			return fmt.Errorf("label %s has no printed application pending", code)
		}
		now := time.Now()
		label.Applied = append(label.Applied, now)
		ledger.UpdatedAt = now
		if err := s.writeLedgerLocked(*ledger); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("label code %s not found for BCID %s", code, bcid)
}

func (s *Store) CurrentSeq(bcid string) int {
	mu.Lock()
	defer mu.Unlock()

	matches, err := filepath.Glob(filepath.Join(s.root, "*", bcid, bcid+".labels.json"))
	if err != nil || len(matches) == 0 {
		return 0
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		return 0
	}
	var ledger Ledger
	if err := json.Unmarshal(data, &ledger); err != nil {
		return 0
	}
	max := 0
	for _, l := range ledger.Labels {
		if len(l.Prints) > 0 && l.Seq > max {
			max = l.Seq
		}
	}
	return max
}

func (s *Store) VerifiedCodes(bcid, obd string) ([]string, error) {
	ledger, err := s.Get(bcid, obd)
	if err != nil {
		return nil, err
	}
	var codes []string
	for _, l := range ledger.Labels {
		if l.HasPassed() {
			codes = append(codes, l.LabelCode)
		}
	}
	return codes, nil
}

func (s *Store) ResetPrintTracking(obd, bcid string) error {
	path := s.ledgerPath(obd, bcid)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *Store) readLedgerLocked(bcid, obd string) (*Ledger, error) {
	path := s.ledgerPath(obd, bcid)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ledger Ledger
	if err := json.Unmarshal(data, &ledger); err != nil {
		return nil, err
	}
	return &ledger, nil
}

func (s *Store) writeLedgerLocked(ledger Ledger) error {
	path := s.ledgerPath(ledger.OBD, ledger.BCID)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create ledger directory: %w", err)
	}
	data, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal ledger: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".ledger-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary ledger file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0644); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write ledger: %w", err)
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("finalize ledger: %w", err)
	}
	return nil
}

func (s *Store) ledgerPath(obd, bcid string) string {
	return filepath.Join(s.root, obd, bcid, bcid+".labels.json")
}
