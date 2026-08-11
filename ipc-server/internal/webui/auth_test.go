package webui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/abheek/goPLC/ipc-server/internal/bridge"
	"github.com/abheek/goPLC/shared/config"
)

func setupAuthTest(t *testing.T) (*httptest.Server, *map[string]interface{}) {
	t.Helper()
	var request map[string]interface{}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&request)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"message":"login successful"}`))
	}))
	t.Cleanup(remote.Close)
	bridge.Configure(&config.IPCConfig{RemoteServer: config.RemoteServerConfig{URL: remote.URL}})
	dashboardSessions = newDashboardAuth()
	t.Cleanup(func() { dashboardSessions = newDashboardAuth() })
	return remote, &request
}

func TestDashboardLoginCreatesCookieBackedSession(t *testing.T) {
	_, request := setupAuthTest(t)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"USER":"alice","PSWD":"secret"}`))
	rec := httptest.NewRecorder()
	DashboardLogin(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != dashboardCookie || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected session cookie: %+v", cookies)
	}
	if (*request)["USER"] != "alice@its.jnj.com" || (*request)["PSWD"] != "secret" {
		t.Fatalf("Loftware request=%+v", *request)
	}

	meReq := httptest.NewRequest(http.MethodGet, "/api/auth/me", nil)
	meReq.AddCookie(cookies[0])
	meRec := httptest.NewRecorder()
	DashboardMe(meRec, meReq)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), "ALICE") || !strings.Contains(meRec.Body.String(), "csrf_token") {
		t.Fatalf("me status=%d body=%s", meRec.Code, meRec.Body)
	}
}

func TestDashboardFailedLoginAndProtectedRoutes(t *testing.T) {
	remote, _ := setupAuthTest(t)
	remote.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"success":false,"message":"invalid credentials"}`))
	})
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"USER":"alice","PSWD":"bad"}`))
	rec := httptest.NewRecorder()
	DashboardLogin(rec, req)
	if rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 || len(dashboardSessions.sessions) != 0 {
		t.Fatalf("failed login status=%d cookies=%v sessions=%d", rec.Code, rec.Result().Cookies(), len(dashboardSessions.sessions))
	}

	protected := RequireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	protectedRec := httptest.NewRecorder()
	protected.ServeHTTP(protectedRec, httptest.NewRequest(http.MethodGet, "/logs", nil))
	if protectedRec.Code != http.StatusUnauthorized {
		t.Fatalf("protected status=%d", protectedRec.Code)
	}
}

func TestDashboardMutationRequiresCSRF(t *testing.T) {
	setupAuthTest(t)
	loginReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", strings.NewReader(`{"USER":"alice","PSWD":"secret"}`))
	loginRec := httptest.NewRecorder()
	DashboardLogin(loginRec, loginReq)
	cookie := loginRec.Result().Cookies()[0]

	handler := RequireMutation(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	missingCSRF := httptest.NewRequest(http.MethodPost, "/ipc/IPCCompleteBatch", nil)
	missingCSRF.AddCookie(cookie)
	missingRec := httptest.NewRecorder()
	handler.ServeHTTP(missingRec, missingCSRF)
	if missingRec.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status=%d", missingRec.Code)
	}

	sess, ok := dashboardSessions.session(missingCSRF)
	if !ok {
		t.Fatal("session missing")
	}
	valid := httptest.NewRequest(http.MethodPost, "/ipc/IPCCompleteBatch", nil)
	valid.AddCookie(cookie)
	valid.Header.Set("X-CSRF-Token", sess.CSRFToken)
	validRec := httptest.NewRecorder()
	handler.ServeHTTP(validRec, valid)
	if validRec.Code != http.StatusNoContent {
		t.Fatalf("valid CSRF status=%d", validRec.Code)
	}
}

func TestDashboardFrontendUsesServerSession(t *testing.T) {
	app, err := os.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	script := string(app)
	for _, required := range []string{"/api/auth/login", "/api/auth/me", "/api/auth/logout", "X-CSRF-Token"} {
		if !strings.Contains(script, required) {
			t.Fatalf("app.js missing %q", required)
		}
	}
	if strings.Contains(script, "localStorage") || strings.Contains(script, "fetch('/ipc/IPCLogin'") {
		t.Fatal("dashboard still uses client-side or PLC login state")
	}
	index, err := os.ReadFile("static/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), "/static/app.js?v=5") {
		t.Fatal("dashboard app cache version was not bumped")
	}
}
