package downloader

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/abheek/goPLC/shared/config"
)

type Manifest struct {
	Directory string
	Files     []string
}

type Downloader struct {
	client  *http.Client
	auth    config.Auth
	rootDir string
}

func New(remote config.RemoteServerConfig, rootDir string) *Downloader {
	if rootDir == "" {
		rootDir = "LabelDL"
	}
	return &Downloader{
		client:  &http.Client{Timeout: 30 * time.Second},
		auth:    remote.Auth,
		rootDir: rootDir,
	}
}

func ResolveURL(baseURL, rawURL string) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("invalid remote server URL %q", baseURL)
	}
	ref, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("invalid download URL %q", rawURL)
	}
	resolved := base.ResolveReference(ref)
	if resolved.Scheme == "" || resolved.Host == "" {
		return "", fmt.Errorf("download URL %q does not resolve to an HTTP URL", rawURL)
	}
	return resolved.String(), nil
}

func (d *Downloader) Download(ctx context.Context, downloadURL, obd, bcid string) (Manifest, error) {
	if err := validSegment(obd, "OBD"); err != nil {
		return Manifest{}, err
	}
	if err := validSegment(bcid, "BCID"); err != nil {
		return Manifest{}, err
	}
	if downloadURL == "" {
		return Manifest{}, fmt.Errorf("download URL is required")
	}

	if err := os.MkdirAll(d.rootDir, 0755); err != nil {
		return Manifest{}, fmt.Errorf("create label root: %w", err)
	}
	finalDir := filepath.Join(d.rootDir, obd, bcid)
	if _, err := os.Stat(finalDir); err == nil {
		return Manifest{}, fmt.Errorf("batch directory already exists: %s", finalDir)
	} else if !os.IsNotExist(err) {
		return Manifest{}, fmt.Errorf("inspect batch directory: %w", err)
	}

	listingURL, err := url.Parse(downloadURL)
	if err != nil || listingURL.Scheme == "" || listingURL.Host == "" {
		return Manifest{}, fmt.Errorf("invalid download URL %q", downloadURL)
	}
	links, err := d.listFiles(ctx, listingURL)
	if err != nil {
		return Manifest{}, err
	}
	if len(links) == 0 {
		return Manifest{}, fmt.Errorf("no label files found at %s", listingURL)
	}

	parentDir := filepath.Join(d.rootDir, obd)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		return Manifest{}, fmt.Errorf("create batch parent: %w", err)
	}
	tempDir, err := os.MkdirTemp(parentDir, "."+bcid+"-download-")
	if err != nil {
		return Manifest{}, fmt.Errorf("create temporary batch directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	manifest := Manifest{Directory: finalDir}
	for _, fileURL := range links {
		name := filepath.Base(fileURL.Path)
		if err := validFileName(name); err != nil {
			return Manifest{}, err
		}
		destination := filepath.Join(tempDir, name)
		if err := d.downloadFile(ctx, fileURL, destination); err != nil {
			return Manifest{}, err
		}
		manifest.Files = append(manifest.Files, name)
	}

	labelFiles := filesWithExtension(manifest.Files, ".lbl")
	if len(labelFiles) == 0 {
		return Manifest{}, fmt.Errorf("downloaded batch has no .lbl file")
	}
	if len(labelFiles) > 1 {
		return Manifest{}, fmt.Errorf("downloaded batch has multiple .lbl files")
	}
	if labelFiles[0] != bcid+".lbl" {
		if err := os.Rename(filepath.Join(tempDir, labelFiles[0]), filepath.Join(tempDir, bcid+".lbl")); err != nil {
			return Manifest{}, fmt.Errorf("normalize label code file: %w", err)
		}
		for i, file := range manifest.Files {
			if file == labelFiles[0] {
				manifest.Files[i] = bcid + ".lbl"
			}
		}
	}
	if err := os.Rename(tempDir, finalDir); err != nil {
		return Manifest{}, fmt.Errorf("finalize batch directory: %w", err)
	}
	return manifest, nil
}

func (d *Downloader) listFiles(ctx context.Context, listingURL *url.URL) ([]*url.URL, error) {
	body, err := d.get(ctx, listingURL.String())
	if err != nil {
		return nil, fmt.Errorf("fetch label listing: %w", err)
	}
	doc, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, fmt.Errorf("parse label listing: %w", err)
	}

	seen := make(map[string]bool)
	var links []*url.URL
	var visit func(*html.Node)
	visit = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "a" {
			for _, attr := range node.Attr {
				if attr.Key != "href" {
					continue
				}
				resolved, resolveErr := listingURL.Parse(attr.Val)
				if resolveErr != nil || resolved.Path == "" || strings.HasSuffix(resolved.Path, "/") {
					continue
				}
				ext := strings.ToLower(filepath.Ext(resolved.Path))
				if ext != ".lbl" && ext != ".prn" {
					continue
				}
				key := resolved.String()
				if !seen[key] {
					seen[key] = true
					links = append(links, resolved)
				}
			}
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			visit(child)
		}
	}
	visit(doc)
	return links, nil
}

func (d *Downloader) downloadFile(ctx context.Context, fileURL *url.URL, destination string) error {
	body, err := d.get(ctx, fileURL.String())
	if err != nil {
		return fmt.Errorf("download %s: %w", fileURL, err)
	}
	if err := os.WriteFile(destination, body, 0644); err != nil {
		return fmt.Errorf("write %s: %w", destination, err)
	}
	return nil
}

func (d *Downloader) get(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if d.auth.Username != "" {
		req.SetBasicAuth(d.auth.Username, d.auth.Password)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: HTTP %d", target, resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func validSegment(value, label string) error {
	if value == "" || value == "." || value == ".." || filepath.Base(value) != value || strings.ContainsAny(value, `/\\`) {
		return fmt.Errorf("invalid %s path segment %q", label, value)
	}
	return nil
}

func validFileName(name string) error {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, `/\\`) {
		return fmt.Errorf("invalid downloaded file name %q", name)
	}
	return nil
}

func filesWithExtension(files []string, extension string) []string {
	var matches []string
	for _, file := range files {
		if strings.EqualFold(filepath.Ext(file), extension) {
			matches = append(matches, file)
		}
	}
	return matches
}
