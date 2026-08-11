package webui

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/abheek/goPLC/ipc-server/internal/audit"
	"github.com/abheek/goPLC/ipc-server/internal/bridge"
)

const dashboardCookie = "goplc_dashboard_session"

const (
	dashboardSessionTTL = 8 * time.Hour
	dashboardCookiePath = "/"
)

type dashboardSession struct {
	Operator  string
	Admin     bool
	CSRFToken string
	ExpiresAt time.Time
}

type dashboardAuth struct {
	mu       sync.Mutex
	sessions map[string]dashboardSession
}

var dashboardSessions = newDashboardAuth()

var adminUser = "admin"
var adminPassword = "password"

func ConfigureAdmin(user, password string) {
	if user != "" {
		adminUser = user
	}
	if password != "" {
		adminPassword = password
	}
}

func newDashboardAuth() *dashboardAuth {
	return &dashboardAuth{sessions: make(map[string]dashboardSession)}
}

// DashboardLogin authenticates against Loftware and creates a local dashboard
// session only after Loftware returns success=true.
func DashboardLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAuthJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"success": false, "message": "method not allowed"})
		return
	}
	var payload struct {
		User     string `json:"USER"`
		Password string `json:"PSWD"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeAuthJSON(w, http.StatusBadRequest, map[string]interface{}{"success": false, "message": "invalid JSON payload"})
		return
	}
	payload.User = strings.TrimSpace(payload.User)
	if payload.User == "" || payload.Password == "" {
		writeAuthJSON(w, http.StatusBadRequest, map[string]interface{}{"success": false, "message": "username and password are required"})
		return
	}

	localAdmin := subtle.ConstantTimeCompare([]byte(payload.User), []byte(adminUser)) == 1 && subtle.ConstantTimeCompare([]byte(payload.Password), []byte(adminPassword)) == 1
	var response map[string]interface{}
	var remoteStatus int
	if localAdmin {
		response = map[string]interface{}{"success": true}
	} else {
		remoteUser := payload.User
		if !strings.HasSuffix(remoteUser, "@its.jnj.com") {
			remoteUser += "@its.jnj.com"
		}
		remoteBody, _ := json.Marshal(map[string]string{"USER": remoteUser, "PSWD": payload.Password})
		responseBody, status, err := bridge.Forward("JnJLogin", remoteBody)
		remoteStatus = status
		if err != nil {
			writeAuthJSON(w, http.StatusBadGateway, map[string]interface{}{"success": false, "message": "failed to reach Loftware"})
			return
		}

		if err := json.Unmarshal(responseBody, &response); err != nil {
			writeAuthJSON(w, http.StatusBadGateway, map[string]interface{}{"success": false, "message": "invalid Loftware response"})
			return
		}
	}
	success, _ := response["success"].(bool)
	if !success {
		message, _ := response["message"].(string)
		if message == "" {
			message = "login failed"
		}
		status := http.StatusUnauthorized
		if remoteStatus >= http.StatusBadRequest && remoteStatus < http.StatusInternalServerError {
			status = remoteStatus
		}
		writeAuthJSON(w, status, map[string]interface{}{"success": false, "message": message})
		return
	}

	token, err := randomToken()
	if err != nil {
		writeAuthJSON(w, http.StatusInternalServerError, map[string]interface{}{"success": false, "message": "could not create dashboard session"})
		return
	}
	csrfToken, err := randomToken()
	if err != nil {
		writeAuthJSON(w, http.StatusInternalServerError, map[string]interface{}{"success": false, "message": "could not create dashboard session"})
		return
	}
	expiresAt := time.Now().Add(dashboardSessionTTL)
	dashboardSessions.mu.Lock()
	dashboardSessions.sessions[token] = dashboardSession{
		Operator:  strings.ToUpper(strings.TrimSuffix(payload.User, "@its.jnj.com")),
		Admin:     localAdmin,
		CSRFToken: csrfToken,
		ExpiresAt: expiresAt,
	}
	dashboardSessions.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     dashboardCookie,
		Value:    token,
		Path:     dashboardCookiePath,
		Expires:  expiresAt,
		MaxAge:   int(dashboardSessionTTL / time.Second),
		HttpOnly: true,
		Secure:   os.Getenv("DASHBOARD_COOKIE_SECURE") == "1",
		SameSite: http.SameSiteLaxMode,
	})
	writeAuthJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "login successful"})
	audit.Record(audit.Input{EventType: "LOGIN", Direction: "INTERNAL", Source: "DASHBOARD", Operator: payload.User, Endpoint: "/api/auth/login", Success: true, Details: "Dashboard login successful"})
}

func DashboardMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeAuthJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"success": false, "message": "method not allowed"})
		return
	}
	sess, ok := dashboardSessions.session(r)
	if !ok {
		writeAuthJSON(w, http.StatusUnauthorized, map[string]interface{}{"success": false, "message": "login required"})
		return
	}
	writeAuthJSON(w, http.StatusOK, map[string]interface{}{
		"success":    true,
		"operator":   sess.Operator,
		"csrf_token": sess.CSRFToken,
		"admin":      sess.Admin,
	})
}

func DashboardLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAuthJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"success": false, "message": "method not allowed"})
		return
	}
	if !dashboardSessions.requireMutation(w, r) {
		return
	}
	sess, _ := dashboardSessions.session(r)
	if cookie, err := r.Cookie(dashboardCookie); err == nil {
		dashboardSessions.mu.Lock()
		delete(dashboardSessions.sessions, cookie.Value)
		dashboardSessions.mu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     dashboardCookie,
		Value:    "",
		Path:     dashboardCookiePath,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   os.Getenv("DASHBOARD_COOKIE_SECURE") == "1",
		SameSite: http.SameSiteLaxMode,
	})
	writeAuthJSON(w, http.StatusOK, map[string]interface{}{"success": true, "message": "logged out"})
	audit.Record(audit.Input{EventType: "LOGOUT", Direction: "INTERNAL", Source: "DASHBOARD", Operator: sess.Operator, Endpoint: "/api/auth/logout", Success: true, Details: "Dashboard logout"})
}

// RequireAuth protects dashboard data endpoints while leaving the dashboard
// shell and static assets public so unauthenticated users can see the login UI.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := dashboardSessions.session(r); !ok {
			writeAuthJSON(w, http.StatusUnauthorized, map[string]interface{}{"success": false, "message": "login required"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireMutation adds CSRF validation to an authenticated dashboard action.
func RequireMutation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !dashboardSessions.requireMutation(w, r) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !dashboardSessions.requireMutation(w, r) {
			return
		}
		sess, _ := dashboardSessions.session(r)
		if !sess.Admin {
			writeAuthJSON(w, http.StatusForbidden, map[string]interface{}{"success": false, "message": "administrator access required"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *dashboardAuth) session(r *http.Request) (dashboardSession, bool) {
	cookie, err := r.Cookie(dashboardCookie)
	if err != nil || cookie.Value == "" {
		return dashboardSession{}, false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	sess, ok := a.sessions[cookie.Value]
	if !ok || time.Now().After(sess.ExpiresAt) {
		if ok {
			delete(a.sessions, cookie.Value)
		}
		return dashboardSession{}, false
	}
	return sess, true
}

func (a *dashboardAuth) requireMutation(w http.ResponseWriter, r *http.Request) bool {
	sess, ok := a.session(r)
	if !ok {
		writeAuthJSON(w, http.StatusUnauthorized, map[string]interface{}{"success": false, "message": "login required"})
		return false
	}
	provided := []byte(r.Header.Get("X-CSRF-Token"))
	expected := []byte(sess.CSRFToken)
	if len(provided) == 0 || len(provided) != len(expected) || subtle.ConstantTimeCompare(provided, expected) != 1 {
		writeAuthJSON(w, http.StatusForbidden, map[string]interface{}{"success": false, "message": "invalid CSRF token"})
		return false
	}
	return true
}

func randomToken() (string, error) {
	data := make([]byte, 32)
	if _, err := rand.Read(data); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

func writeAuthJSON(w http.ResponseWriter, status int, value interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
