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
	LabelsVerified  int       `json:"labels_verified"`
	PrintTracking   bool      `json:"print_tracking"`
}

type Detail struct {
	Seq        int        `json:"seq"`
	LabelCode  string     `json:"label_code"`
	Prints     int        `json:"prints"`
	Verified   bool       `json:"verified"`
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
}

type verificationFile struct {
	Labels []struct {
		LabelCode  string     `json:"label_code"`
		Verified   bool       `json:"verified"`
		VerifiedAt *time.Time `json:"verified_at,omitempty"`
	} `json:"labels"`
}

type printFile struct {
	Entries []struct {
		SEQ    int `json:"seq"`
		Prints int `json:"prints"`
	} `json:"entries"`
}

func printCounts(dir, bcid string) map[int]int {
	counts := map[int]int{}
	printsData, err := os.ReadFile(filepath.Join(dir, bcid+".prints.json"))
	if err != nil {
		return counts
	}
	var prints printFile
	if json.Unmarshal(printsData, &prints) != nil {
		return counts
	}
	for _, entry := range prints.Entries {
		counts[entry.SEQ] = entry.Prints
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

	verified := map[string]struct {
		value bool
		at    *time.Time
	}{}
	verifyData, err := os.ReadFile(filepath.Join(dir, bcid+".verify.json"))
	if err == nil {
		var file verificationFile
		if json.Unmarshal(verifyData, &file) == nil {
			for _, label := range file.Labels {
				verified[label.LabelCode] = struct {
					value bool
					at    *time.Time
				}{label.Verified, label.VerifiedAt}
			}
		}
	}

	details := make([]Detail, 0, len(codes))
	prints := printCounts(dir, bcid)
	for i, code := range codes {
		seq := i + 1
		state := verified[code]
		details = append(details, Detail{Seq: seq, LabelCode: code, Prints: prints[seq], Verified: state.value, VerifiedAt: state.at})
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
	for _, detail := range details {
		if detail.Verified {
			verified++
		}
	}

	printed := 0
	for _, count := range printCounts(dir, bcid) {
		printed += count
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
