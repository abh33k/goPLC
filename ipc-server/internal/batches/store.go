package batches

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Manifest struct {
	OBD             string    `json:"obd"`
	BCID            string    `json:"bcid"`
	Material        string    `json:"mat"`
	Lot             string    `json:"lot"`
	Quantity        int       `json:"quantity"`
	DownloadedAt    time.Time `json:"downloaded_at"`
	DownloadedFiles []string  `json:"downloaded_files"`
}

type Summary struct {
	OBD             string    `json:"obd"`
	BCID            string    `json:"bcid"`
	Material        string    `json:"mat"`
	Lot             string    `json:"lot"`
	Quantity        int       `json:"quantity"`
	DownloadedAt    time.Time `json:"downloaded_at"`
	DownloadedFiles int       `json:"downloaded_files"`
	LabelsTotal     int       `json:"labels_total"`
	LabelsPrinted   int       `json:"labels_printed"`
	LabelsApplied   int       `json:"labels_applied"`
	LabelsVerified  int       `json:"labels_verified"`
	PrintTracking   bool      `json:"print_tracking"`
}

type Detail struct {
	Seq             int              `json:"seq"`
	LabelCode       string           `json:"label_code"`
	Prints          int              `json:"prints"`
	PrintTimestamps []time.Time      `json:"print_timestamps"`
	Applied         int              `json:"applied"`
	AppliedAt       []time.Time      `json:"applied_at"`
	Verified        bool             `json:"verified"`
	VerifiedAt      *time.Time       `json:"verified_at,omitempty"`
	VerifyAttempts  []VerifyAttempt  `json:"verify_attempts"`
}

type VerifyAttempt struct {
	At     time.Time `json:"at"`
	Passed bool      `json:"passed"`
	Reason string    `json:"reason,omitempty"`
}

type ledgerFile struct {
	Labels []struct {
		Seq       int        `json:"seq"`
		LabelCode string     `json:"label_code"`
		Prints    []time.Time `json:"prints"`
		Applied   []time.Time `json:"applied"`
		Verified  []struct {
			At     time.Time `json:"at"`
			Passed bool      `json:"passed"`
			Reason string    `json:"reason,omitempty"`
		} `json:"verified"`
	} `json:"labels"`
}

func readLedger(dir, bcid string) *ledgerFile {
	data, err := os.ReadFile(filepath.Join(dir, bcid+".labels.json"))
	if err != nil {
		return nil
	}
	var lf ledgerFile
	if json.Unmarshal(data, &lf) != nil {
		return nil
	}
	return &lf
}

func printCounts(lf *ledgerFile) map[int]int {
	counts := map[int]int{}
	if lf == nil {
		return counts
	}
	for _, l := range lf.Labels {
		counts[l.Seq] = len(l.Prints)
	}
	return counts
}

func WriteManifest(root string, manifest Manifest) error {
	if err := validSegment(manifest.OBD); err != nil {
		return err
	}
	if err := validSegment(manifest.BCID); err != nil {
		return err
	}
	path := filepath.Join(root, manifest.OBD, manifest.BCID, "batch.json")
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create batch directory: %w", err)
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal batch manifest: %w", err)
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".batch-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary batch manifest: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write batch manifest: %w", err)
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("finalize batch manifest: %w", err)
	}
	return nil
}

func Remove(root, obd, bcid string) error {
	if err := validSegment(obd); err != nil {
		return err
	}
	if err := validSegment(bcid); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(root, obd, bcid))
}

func List(root string) ([]Summary, error) {
	obdDirs, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return []Summary{}, nil
	}
	if err != nil {
		return nil, err
	}

	result := make([]Summary, 0)
	for _, obdDir := range obdDirs {
		if !obdDir.IsDir() || strings.HasPrefix(obdDir.Name(), ".") {
			continue
		}
		bcidDirs, err := os.ReadDir(filepath.Join(root, obdDir.Name()))
		if err != nil {
			continue
		}
		for _, bcidDir := range bcidDirs {
			if !bcidDir.IsDir() || strings.HasPrefix(bcidDir.Name(), ".") {
				continue
			}
			summary, err := readSummary(root, obdDir.Name(), bcidDir.Name())
			if err != nil {
				continue
			}
			result = append(result, summary)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].DownloadedAt.Before(result[j].DownloadedAt)
	})
	return result, nil
}

func Details(root, obd, bcid string) ([]Detail, error) {
	if err := validSegment(obd); err != nil {
		return nil, err
	}
	if err := validSegment(bcid); err != nil {
		return nil, err
	}
	dir := filepath.Join(root, obd, bcid)
	manifest, err := readManifest(dir)
	if err != nil {
		return nil, err
	}

	codes := []string{}
	for _, file := range manifest.DownloadedFiles {
		if strings.EqualFold(filepath.Ext(file), ".lbl") {
			data, readErr := os.ReadFile(filepath.Join(dir, file))
			if readErr != nil {
				return nil, readErr
			}
			for _, line := range strings.Split(string(data), "\n") {
				line = strings.TrimSpace(line)
				if line != "" {
					codes = append(codes, line)
				}
			}
			break
		}
	}

	lf := readLedger(dir, bcid)
	byCode := map[string]*struct {
		seq             int
		prints          int
		printTimestamps []time.Time
		applied         int
		appliedAt       []time.Time
		verified        bool
		verifiedAt      *time.Time
		attempts        []VerifyAttempt
	}{}
	if lf != nil {
		for i := range lf.Labels {
			l := lf.Labels[i]
			entry := &struct {
				seq             int
				prints          int
				printTimestamps []time.Time
				applied         int
				appliedAt       []time.Time
				verified        bool
				verifiedAt      *time.Time
				attempts        []VerifyAttempt
			}{
				seq:             l.Seq,
				prints:          len(l.Prints),
				printTimestamps: l.Prints,
				applied:         len(l.Applied),
				appliedAt:       l.Applied,
				attempts:        make([]VerifyAttempt, 0),
			}
			for _, v := range l.Verified {
				va := VerifyAttempt{At: v.At, Passed: v.Passed, Reason: v.Reason}
				entry.attempts = append(entry.attempts, va)
				if v.Passed && entry.verifiedAt == nil {
					entry.verified = true
					t := v.At
					entry.verifiedAt = &t
				}
			}
			byCode[l.LabelCode] = entry
		}
	}

	details := make([]Detail, 0, len(codes))
	for i, code := range codes {
		seq := i + 1
		if entry, ok := byCode[code]; ok && entry != nil {
			details = append(details, Detail{
				Seq:             seq,
				LabelCode:       code,
				Prints:          entry.prints,
				PrintTimestamps: entry.printTimestamps,
				Applied:         entry.applied,
				AppliedAt:       entry.appliedAt,
				Verified:        entry.verified,
				VerifiedAt:      entry.verifiedAt,
				VerifyAttempts:  entry.attempts,
			})
		} else {
			details = append(details, Detail{Seq: seq, LabelCode: code})
		}
	}
	return details, nil
}

func readSummary(root, obd, bcid string) (Summary, error) {
	dir := filepath.Join(root, obd, bcid)
	manifest, err := readManifest(dir)
	if err != nil {
		return Summary{}, err
	}
	details, err := Details(root, obd, bcid)
	if err != nil {
		return Summary{}, err
	}
	verified := 0
	applied := 0
	printed := 0
	for _, detail := range details {
		if detail.Verified {
			verified++
		}
		applied += detail.Applied
		printed += detail.Prints
	}

	return Summary{
		OBD:             manifest.OBD,
		BCID:            manifest.BCID,
		Material:        manifest.Material,
		Lot:             manifest.Lot,
		Quantity:        manifest.Quantity,
		DownloadedAt:    manifest.DownloadedAt,
		DownloadedFiles: len(manifest.DownloadedFiles),
		LabelsTotal:     len(details),
		LabelsPrinted:   printed,
		LabelsApplied:   applied,
		LabelsVerified:  verified,
		PrintTracking:   true,
	}, nil
}

func readManifest(dir string) (Manifest, error) {
	data, err := os.ReadFile(filepath.Join(dir, "batch.json"))
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func validSegment(value string) error {
	if value == "" || value == "." || value == ".." || filepath.Base(value) != value || strings.ContainsAny(value, `/\\`) {
		return fmt.Errorf("invalid batch path segment %q", value)
	}
	return nil
}
