package verification

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type LabelState struct {
	LabelCode  string     `json:"label_code"`
	Verified   bool       `json:"verified"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
}

type Entry struct {
	BCID      string       `json:"bcid"`
	OBD       string       `json:"obd"`
	MAT       string       `json:"mat"`
	LOT       string       `json:"lot"`
	Labels    []LabelState `json:"labels"`
	CreatedAt time.Time    `json:"created_at"`
	UpdatedAt time.Time    `json:"updated_at"`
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
	labels := make([]LabelState, len(codes))
	for i, code := range codes {
		labels[i] = LabelState{LabelCode: code}
	}
	entry := Entry{BCID: bcid, OBD: obd, MAT: mat, LOT: lot, Labels: labels, CreatedAt: now, UpdatedAt: now}
	return s.writeLocked(entry)
}

func (s *Store) Get(bcid, obd string) (*Entry, error) {
	mu.Lock()
	defer mu.Unlock()
	path := s.verifyPath(obd, bcid)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		return nil, fmt.Errorf("decode verification data: %w", err)
	}
	return &entry, nil
}

func (s *Store) Verify(bcid, obd, bc2d string) error {
	if bc2d == "" {
		return fmt.Errorf("BC2D is required")
	}

	mu.Lock()
	defer mu.Unlock()
	path := s.verifyPath(obd, bcid)
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no verification data for BCID %s", bcid)
	}
	var entry Entry
	if err := json.Unmarshal(data, &entry); err != nil {
		return fmt.Errorf("decode verification data: %w", err)
	}

	for i := range entry.Labels {
		if entry.Labels[i].LabelCode != bc2d {
			continue
		}
		if entry.Labels[i].Verified {
			return fmt.Errorf("BC2D %s already verified", bc2d)
		}
		now := time.Now()
		entry.Labels[i].Verified = true
		entry.Labels[i].VerifiedAt = &now
		entry.UpdatedAt = now
		return s.writeLocked(entry)
	}
	return fmt.Errorf("BC2D %s not found", bc2d)
}

func (s *Store) writeLocked(entry Entry) error {
	path := s.verifyPath(entry.OBD, entry.BCID)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create verification directory: %w", err)
	}
	data, err := json.MarshalIndent(entry, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal verification data: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".verify-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary verification file: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0644); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write verification data: %w", err)
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("finalize verification data: %w", err)
	}
	return nil
}

func (s *Store) verifyPath(obd, bcid string) string {
	return filepath.Join(s.root, obd, bcid, bcid+".verify.json")
}
