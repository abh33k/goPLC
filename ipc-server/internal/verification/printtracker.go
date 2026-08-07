package verification

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// PrintEntry records how many times a single label (by sequence) has been
// printed for a batch. One entry exists per distinct seq.
type PrintEntry struct {
	BCID        string `json:"bcid"`
	SEQ         int    `json:"seq"`
	OBD         string `json:"obd"`
	Workstation string `json:"workstation"`
	Prints      int    `json:"prints"`
	LastPrinted string `json:"last_printed_at"`
}

type printTracker struct {
	BCID      string       `json:"bcid"`
	Entries   []PrintEntry `json:"entries"`
	UpdatedAt time.Time    `json:"updated_at"`
	path      string       `json:"-"`
}

var (
	printCache = map[string]*printTracker{}
	pmu        sync.RWMutex
)

func (s *Store) printsPath(obd, bcid string) string {
	return filepath.Join(s.root, obd, bcid, bcid+".prints.json")
}

func (s *Store) cacheKey(bcid string) string {
	return filepath.Join(s.root, bcid)
}

func (s *Store) getPrintTracker(bcid string) *printTracker {
	key := s.cacheKey(bcid)
	pmu.RLock()
	t, ok := printCache[key]
	pmu.RUnlock()
	if ok {
		return t
	}
	pmu.Lock()
	defer pmu.Unlock()
	return s.getPrintTrackerLocked(bcid)
}

func (s *Store) getPrintTrackerLocked(bcid string) *printTracker {
	key := s.cacheKey(bcid)
	if t, ok := printCache[key]; ok {
		return t
	}

	matches, err := filepath.Glob(filepath.Join(s.root, "*", bcid, bcid+".prints.json"))
	if err != nil || len(matches) == 0 {
		return nil
	}

	data, err := os.ReadFile(matches[0])
	if err != nil {
		return nil
	}

	t := &printTracker{}
	if err := json.Unmarshal(data, t); err != nil {
		return nil
	}
	t.path = matches[0]
	printCache[key] = t
	return t
}

func (s *Store) savePrintTracker(t *printTracker) error {
	if t.path == "" {
		if len(t.Entries) > 0 {
			t.path = s.printsPath(t.Entries[0].OBD, t.BCID)
		} else {
			return fmt.Errorf("cannot determine path for BCID %s", t.BCID)
		}
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0755); err != nil {
		return fmt.Errorf("create print tracking directory: %w", err)
	}
	tmp := t.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, t.path)
}

// TrackPrint records a print of the given seq for a batch. Reprints of an
// existing seq increment that entry's Prints counter.
func (s *Store) TrackPrint(bcid, obd, workstation string, seq int) error {
	pmu.Lock()
	defer pmu.Unlock()

	t := s.getPrintTrackerLocked(bcid)
	if t == nil {
		t = &printTracker{BCID: bcid, UpdatedAt: time.Now(), path: s.printsPath(obd, bcid)}
		printCache[s.cacheKey(bcid)] = t
	}

	now := time.Now()
	found := false
	for i := range t.Entries {
		if t.Entries[i].SEQ == seq {
			t.Entries[i].Prints++
			t.Entries[i].Workstation = workstation
			t.Entries[i].LastPrinted = now.Format(time.RFC3339)
			found = true
			break
		}
	}
	if !found {
		t.Entries = append(t.Entries, PrintEntry{
			BCID:        bcid,
			SEQ:         seq,
			OBD:         obd,
			Workstation: workstation,
			Prints:      1,
			LastPrinted: now.Format(time.RFC3339),
		})
	}
	t.UpdatedAt = now

	return s.savePrintTracker(t)
}

// GetPrintCounts returns one PrintEntry per seq that has been printed.
func (s *Store) GetPrintCounts(bcid string) ([]PrintEntry, error) {
	t := s.getPrintTracker(bcid)
	if t == nil {
		return nil, nil
	}
	return t.Entries, nil
}

// CurrentSeq returns the highest seq printed for the batch (0 when none).
func (s *Store) CurrentSeq(bcid string) int {
	t := s.getPrintTracker(bcid)
	if t == nil {
		return 0
	}
	max := 0
	for _, e := range t.Entries {
		if e.SEQ > max {
			max = e.SEQ
		}
	}
	return max
}

// ResetPrintTracking drops the tracker for a batch so a fresh PreparePrint
// starts counting from seq 0 again.
func (s *Store) ResetPrintTracking(obd, bcid string) error {
	pmu.Lock()
	delete(printCache, s.cacheKey(bcid))
	pmu.Unlock()

	path := s.printsPath(obd, bcid)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
