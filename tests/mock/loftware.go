package mock

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type RecordedRequest struct {
	Endpoint string
	Payload  map[string]interface{}
	Headers  http.Header
}

type LabelFile struct {
	LBL  string
	PRNs map[string]string
}

type response struct {
	status int
	body   map[string]interface{}
}

// FakeLoftware is a deterministic Loftware REST and label-download server.
// It is deliberately reusable by unit, integration, and black-box tests.
type FakeLoftware struct {
	Server    *httptest.Server
	mu        sync.Mutex
	responses map[string]response
	requests  []RecordedRequest
	labels    map[string]LabelFile
}

func NewFakeLoftware(t testing.TB) *FakeLoftware {
	t.Helper()
	f := &FakeLoftware{
		responses: make(map[string]response),
		labels:    make(map[string]LabelFile),
	}
	f.Server = httptest.NewServer(f)
	t.Cleanup(f.Server.Close)
	return f
}

func (f *FakeLoftware) URL() string    { return f.Server.URL }
func (f *FakeLoftware) APIURL() string { return f.Server.URL + "/api" }

func (f *FakeLoftware) SetResponse(endpoint string, status int, body map[string]interface{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[endpoint] = response{status: status, body: cloneMap(body)}
}

// SetLabels registers a listing at path, such as "/labels/". The .lbl file
// is served as batch.lbl; PRNs are served using their map keys.
func (f *FakeLoftware) SetLabels(path, lbl string, prns map[string]string) {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	path = strings.TrimSuffix(path, "/") + "/"
	f.mu.Lock()
	defer f.mu.Unlock()
	f.labels[path] = LabelFile{LBL: lbl, PRNs: cloneStrings(prns)}
}

func (f *FakeLoftware) ResetRequests() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = nil
}

func (f *FakeLoftware) Requests(endpoint string) []RecordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []RecordedRequest
	for _, req := range f.requests {
		if req.Endpoint == endpoint {
			out = append(out, RecordedRequest{Endpoint: req.Endpoint, Payload: cloneMap(req.Payload), Headers: req.Headers.Clone()})
		}
	}
	return out
}

func (f *FakeLoftware) RequestCount(endpoint string) int { return len(f.Requests(endpoint)) }

func (f *FakeLoftware) FindRequest(endpoint string) *RecordedRequest {
	requests := f.Requests(endpoint)
	if len(requests) == 0 {
		return nil
	}
	return &requests[len(requests)-1]
}

func (f *FakeLoftware) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		f.serveDownload(w, r)
		return
	}
	f.serveAPI(w, r)
}

func (f *FakeLoftware) serveDownload(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for prefix, files := range f.labels {
		if r.URL.Path == prefix || r.URL.Path == strings.TrimSuffix(prefix, "/") {
			var links []string
			links = append(links, `<a href="batch.lbl">lbl</a>`)
			for name := range files.PRNs {
				links = append(links, `<a href="`+name+`">prn</a>`)
			}
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, strings.Join(links, "\n"))
			return
		}
		if strings.HasPrefix(r.URL.Path, prefix) {
			name := strings.TrimPrefix(r.URL.Path, prefix)
			switch {
			case name == "batch.lbl":
				w.Header().Set("Content-Type", "text/plain")
				_, _ = io.WriteString(w, files.LBL)
				return
			case files.PRNs[name] != "":
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = io.WriteString(w, files.PRNs[name])
				return
			}
		}
	}
	http.NotFound(w, r)
}

func (f *FakeLoftware) serveAPI(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "failed to read request", http.StatusBadRequest)
		return
	}
	var payload map[string]interface{}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &payload); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
	}
	endpoint := strings.TrimPrefix(r.URL.Path, "/api/")
	f.mu.Lock()
	f.requests = append(f.requests, RecordedRequest{Endpoint: endpoint, Payload: cloneMap(payload), Headers: r.Header.Clone()})
	res, ok := f.responses[endpoint]
	if !ok {
		res = response{status: http.StatusOK, body: map[string]interface{}{"success": true, "message": "ok"}}
	}
	bodyOut := cloneMap(res.body)
	if endpoint == "JnJGenerateLabels" {
		if ok, _ := bodyOut["success"].(bool); ok {
			if _, exists := bodyOut["download_url"]; !exists {
				for path := range f.labels {
					bodyOut["download_url"] = f.Server.URL + path
					break
				}
			}
		}
	}
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(res.status)
	_ = json.NewEncoder(w).Encode(bodyOut)
}

func cloneMap(src map[string]interface{}) map[string]interface{} {
	if src == nil {
		return nil
	}
	dst := make(map[string]interface{}, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}

func cloneStrings(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
