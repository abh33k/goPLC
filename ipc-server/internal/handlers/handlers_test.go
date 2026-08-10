package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/ipc-server/internal/ipccore"
	"github.com/abheek/goPLC/ipc-server/internal/session"
	"github.com/abheek/goPLC/shared/config"
	"github.com/abheek/goPLC/tests/mock"
)

func setupHandlerTest(t *testing.T) *mock.FakeLoftware {
	t.Helper()
	remote := mock.NewFakeLoftware(t)
	remote.SetLabels("/labels/", "CODE-1\n", map[string]string{"label-1.prn": "^XA^XZ"})
	remote.SetResponse("JnJLogin", 200, map[string]interface{}{"success": true, "message": "ok"})
	remote.SetResponse("JnJSearchOBD", 200, map[string]interface{}{"success": true})
	bridge.Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{URL: remote.APIURL()}, Labels: config.LabelConfig{Root: t.TempDir()}})
	core = ipccore.New()
	session.Delete("plc.M1")
	t.Cleanup(func() { session.Delete("plc.M1") })
	return remote
}

func jsonRequest(t *testing.T, handler http.HandlerFunc, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler(rec, req)
	return rec
}

func responseMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]interface{} {
	t.Helper()
	var out map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestHandlerWorkflowUsesPLCID(t *testing.T) {
	remote := setupHandlerTest(t)
	if rec := jsonRequest(t, Login, `{"PLCID":"plc.M1","USER":"alice","PSWD":"secret"}`); rec.Code != 200 {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body)
	}
	if req := remote.FindRequest("JnJLogin"); req == nil || req.Payload["USER"] != "alice@its.jnj.com" {
		t.Fatalf("login request=%+v", req)
	}
	if rec := jsonRequest(t, SelectOBD, `{"PLCID":"plc.M1","OBD":"OBD","WKST":"51"}`); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if rec := jsonRequest(t, ConfirmSample, `{"PLCID":"plc.M1"}`); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	if rec := jsonRequest(t, VerifyLabel, `{"PLCID":"plc.M1","BC2D":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty verify status=%d", rec.Code)
	}
	if rec := jsonRequest(t, Logout, `{"PLCID":"plc.M1"}`); rec.Code != 200 || session.Get("plc.M1") != nil {
		t.Fatalf("logout status=%d", rec.Code)
	}
}

func TestHandlerValidation(t *testing.T) {
	setupHandlerTest(t)
	if rec := jsonRequest(t, Login, "not-json"); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid JSON status=%d", rec.Code)
	}
	if rec := jsonRequest(t, Login, `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing fields status=%d", rec.Code)
	}
	if rec := jsonRequest(t, SelectOBD, `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing session status=%d body=%s", rec.Code, rec.Body)
	}
	if result := responseMap(t, jsonRequest(t, Health, `{}`)); result["status"] != "ok" {
		t.Fatalf("health=%v", result)
	}
}
