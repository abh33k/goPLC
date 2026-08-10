package mock

import (
	"io"
	"net/http"
	"testing"
)

func TestFakeLoftwareRecordsAPIAndServesLabels(t *testing.T) {
	f := NewFakeLoftware(t)
	f.SetLabels("/labels/", "CODE-1\n", map[string]string{"label-1.prn": "^XA^XZ"})
	f.SetResponse("JnJLogin", http.StatusOK, map[string]interface{}{"success": true, "message": "ok"})
	response, err := http.Post(f.APIURL()+"/JnJLogin", "application/json", stringsReader(`{"USER":"op"}`))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if f.RequestCount("JnJLogin") != 1 {
		t.Fatal("request was not recorded")
	}
	listing, err := http.Get(f.URL() + "/labels/")
	if err != nil {
		t.Fatal(err)
	}
	defer listing.Body.Close()
	data, _ := io.ReadAll(listing.Body)
	if string(data) == "" {
		t.Fatal("empty label listing")
	}
}

func stringsReader(value string) io.Reader { return &stringReader{value: value} }

type stringReader struct {
	value  string
	offset int
}

func (r *stringReader) Read(p []byte) (int, error) {
	if r.offset == len(r.value) {
		return 0, io.EOF
	}
	n := copy(p, r.value[r.offset:])
	r.offset += n
	return n, nil
}
