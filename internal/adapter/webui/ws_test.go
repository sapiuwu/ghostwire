package webui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestComputeAcceptKey(t *testing.T) {
	key := "dGhlIHNhbXBsZSBub25jZQ=="
	want := "s3pPLMBiTxaQ9kYGzzhZRbK+xOo="
	if got := computeAcceptKey(key); got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestUpgradeRejectsMissingUpgradeHeader(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	if _, err := upgradeWebSocket(w, r); err == nil {
		t.Fatal("expected error for missing Upgrade header")
	}
}

func TestUpgradeRejectsWrongVersion(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Sec-WebSocket-Key", "abc")
	r.Header.Set("Sec-WebSocket-Version", "8")
	w := httptest.NewRecorder()
	if _, err := upgradeWebSocket(w, r); err == nil {
		t.Fatal("expected error for unsupported websocket version")
	}
}

func TestUpgradeRejectsForeignOrigin(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Host = "127.0.0.1:5900"
	r.Header.Set("Upgrade", "websocket")
	r.Header.Set("Connection", "Upgrade")
	r.Header.Set("Sec-WebSocket-Key", "abc")
	r.Header.Set("Sec-WebSocket-Version", "13")
	r.Header.Set("Origin", "http://evil.example")
	w := httptest.NewRecorder()
	if _, err := upgradeWebSocket(w, r); err == nil {
		t.Fatal("expected error for foreign origin")
	}
}

func TestOriginAllowed(t *testing.T) {
	cases := []struct {
		host   string
		origin string
		want   bool
	}{
		{"127.0.0.1:5900", "", true},
		{"127.0.0.1:5900", "http://127.0.0.1:5900", true},
		{"localhost:5900", "http://localhost:5900", true},
		{"127.0.0.1:5900", "http://evil.example", false},
	}
	for _, c := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Host = c.host
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		if got := originAllowed(r); got != c.want {
			t.Errorf("host=%s origin=%s: expected %v, got %v", c.host, c.origin, c.want, got)
		}
	}
}
