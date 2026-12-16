package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newAuth(token string) *authState {
	return &authState{token: token, sessions: make(map[string]time.Time)}
}

func TestAuthMatchesToken(t *testing.T) {
	a := newAuth("secret")
	if !a.matchesToken("secret") {
		t.Error("expected matching token")
	}
	if a.matchesToken("wrong") {
		t.Error("expected mismatched token to fail")
	}
}

func TestAuthValidateWithTokenHeader(t *testing.T) {
	a := newAuth("secret")
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Header.Set("X-Ghostwire-Token", "secret")
	if !a.validate(r) {
		t.Error("expected header token to validate")
	}
}

func TestAuthValidateWithQueryToken(t *testing.T) {
	a := newAuth("secret")
	r := httptest.NewRequest(http.MethodPost, "/?token=secret", nil)
	if !a.validate(r) {
		t.Error("expected query token to validate")
	}
}

func TestAuthValidateNoToken(t *testing.T) {
	a := newAuth("secret")
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	if a.validate(r) {
		t.Error("expected no credentials to fail")
	}
}

func TestAuthSessionLifecycle(t *testing.T) {
	a := newAuth("secret")
	id, _, err := a.startSession()
	if err != nil {
		t.Fatalf("startSession failed: %v", err)
	}
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
	if !a.validate(r) {
		t.Error("expected valid session cookie to validate")
	}
	a.endSession(id)
	if a.validate(r) {
		t.Error("expected ended session to fail")
	}
}

func TestAuthExpiredSession(t *testing.T) {
	a := newAuth("secret")
	id, _, err := a.startSession()
	if err != nil {
		t.Fatalf("startSession failed: %v", err)
	}
	a.mu.Lock()
	a.sessions[id] = time.Now().Add(-time.Minute)
	a.mu.Unlock()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: id})
	if a.validate(r) {
		t.Error("expected expired session to fail")
	}
}

func TestRequireAuthAllowsWhenNoToken(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	handler := g.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Host = "127.0.0.1:5900"
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 without token configured, got %d", w.Code)
	}
}

func TestRequireAuthRejectsWithoutCredentials(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	g.auth.token = "secret"
	handler := g.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Host = "127.0.0.1:5900"
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestRequireAuthAcceptsCorrectToken(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	g.auth.token = "secret"
	handler := g.requireAuth(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.Host = "127.0.0.1:5900"
	r.Header.Set("X-Ghostwire-Token", "secret")
	w := httptest.NewRecorder()
	handler(w, r)
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 with correct token, got %d", w.Code)
	}
}

func TestLoginSetsCookie(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	g.auth.token = "secret"
	body := `{"token":"secret"}`
	r := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(body))
	r.Host = "127.0.0.1:5900"
	w := httptest.NewRecorder()
	g.handleLogin(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == sessionCookieName && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Error("expected session cookie to be set")
	}
}

func TestLoginRejectsWrongToken(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	g.auth.token = "secret"
	r := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"token":"nope"}`))
	r.Host = "127.0.0.1:5900"
	w := httptest.NewRecorder()
	g.handleLogin(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}
