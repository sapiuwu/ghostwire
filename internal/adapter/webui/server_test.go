package webui

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ghostwire/internal/domain"
	"ghostwire/internal/domain/input"
)

func TestBgraToRGBAInto(t *testing.T) {
	src := []byte{
		10, 20, 30, 40,
		50, 60, 70, 80,
	}
	dst := make([]byte, len(src))
	bgraToRGBAInto(dst, src)
	want := []byte{
		30, 20, 10, 255,
		70, 60, 50, 255,
	}
	if string(dst) != string(want) {
		t.Fatalf("expected %v, got %v", want, dst)
	}
}

func TestBgraToRGBAShortDst(t *testing.T) {
	src := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	dst := make([]byte, 4)
	bgraToRGBAInto(dst, src)
	if dst[0] != 3 || dst[1] != 2 || dst[2] != 1 || dst[3] != 255 {
		t.Fatalf("unexpected first pixel %v", dst)
	}
}

func TestResolveConnectOptions(t *testing.T) {
	opts, err := resolveConnectOptions(connectRequest{
		Address:       "127.0.0.1:5901",
		Token:         "secret",
		ClientName:    "web",
		Tls:           true,
		Insecure:      true,
		CaCert:        "ca.pem",
		PingIntervalMs: 1000,
		PingTimeoutMs:  2000,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.Address != "127.0.0.1:5901" || opts.Token != "secret" {
		t.Errorf("address/token mismatch: %+v", opts)
	}
	if opts.HandshakeTimeoutMs != 10000 {
		t.Errorf("expected default handshake timeout 10000, got %d", opts.HandshakeTimeoutMs)
	}
	if opts.PingIntervalMs != 1000 || opts.PingTimeoutMs != 2000 {
		t.Errorf("ping values not honored: %d/%d", opts.PingIntervalMs, opts.PingTimeoutMs)
	}
	if opts.Tls == nil || !opts.Tls.Insecure || opts.Tls.CaCertPath != "ca.pem" {
		t.Errorf("tls options not mapped: %+v", opts.Tls)
	}
}

func TestResolveConnectOptionsRequiresAddress(t *testing.T) {
	_, err := resolveConnectOptions(connectRequest{Token: "secret"})
	if err == nil {
		t.Fatal("expected error for missing address")
	}
	if domain.ToGhostwireError(err, domain.ErrInternal).Code != domain.ErrConfig {
		t.Errorf("expected config error, got %v", err)
	}
}

func TestResolveConnectOptionsDisablesTlsWhenUnset(t *testing.T) {
	opts, err := resolveConnectOptions(connectRequest{Address: "h:1", Token: "t"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.Tls != nil {
		t.Errorf("expected nil tls options, got %+v", opts.Tls)
	}
}

func TestResolveServeOptionsDefaults(t *testing.T) {
	opts, err := resolveServeOptions(serveRequest{Token: "secret"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.Address != "0.0.0.0:5901" {
		t.Errorf("expected default address, got %q", opts.Address)
	}
	if opts.Fps != 10 || opts.MaxWidth != 1600 || opts.Compress != "deflate" {
		t.Errorf("unexpected defaults: %+v", opts)
	}
}

func TestResolveServeOptionsRejectsBadFps(t *testing.T) {
	_, err := resolveServeOptions(serveRequest{Token: "secret", Fps: 100})
	if err == nil {
		t.Fatal("expected error for fps out of range")
	}
}

func TestResolveServeOptionsRequiresBothTlsFiles(t *testing.T) {
	_, err := resolveServeOptions(serveRequest{Token: "secret", TlsCert: "c.pem"})
	if err == nil {
		t.Fatal("expected error when tls key missing")
	}
}

func TestInputMessageKey(t *testing.T) {
	events := inputMessage{Kind: "key", Key: uint16(input.KeyA), Down: true, Modifiers: uint16(input.ModCtrl)}.toEvents(100, 100)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	ke, ok := events[0].(input.KeyEvent)
	if !ok {
		t.Fatalf("expected KeyEvent, got %T", events[0])
	}
	if ke.Key != input.KeyA || !ke.Down || ke.Modifiers != input.ModCtrl {
		t.Errorf("unexpected key event: %+v", ke)
	}
}

func TestInputMessageMouseClamps(t *testing.T) {
	events := inputMessage{Kind: "mouseMove", X: 500, Y: -20}.toEvents(100, 50)
	mv, ok := events[0].(input.MouseMoveEvent)
	if !ok {
		t.Fatalf("expected MouseMoveEvent, got %T", events[0])
	}
	if mv.X != 99 || mv.Y != 0 {
		t.Errorf("expected clamped (99,0), got (%d,%d)", mv.X, mv.Y)
	}
}

func TestInputMessageText(t *testing.T) {
	events := inputMessage{Kind: "text", Text: "hi"}.toEvents(100, 100)
	if len(events) != 2 {
		t.Fatalf("expected 2 text events, got %d", len(events))
	}
	if events[0].(input.TextEvent).Code != uint16('h') {
		t.Errorf("unexpected first rune %v", events[0])
	}
}

func TestInputMessageUnknownKind(t *testing.T) {
	if events := (inputMessage{Kind: "bogus"}).toEvents(10, 10); len(events) != 0 {
		t.Errorf("expected no events, got %d", len(events))
	}
}

func TestHttpStatusFor(t *testing.T) {
	cases := map[domain.ErrorCode]int{
		domain.ErrConfig:      http.StatusBadRequest,
		domain.ErrAuth:        http.StatusForbidden,
		domain.ErrTimeout:     http.StatusGatewayTimeout,
		domain.ErrUnsupported: http.StatusNotImplemented,
		domain.ErrInternal:    http.StatusInternalServerError,
	}
	for code, want := range cases {
		if got := httpStatusFor(code); got != want {
			t.Errorf("code %s: expected %d, got %d", code, want, got)
		}
	}
}

func TestValidateConfigRejectsNonLoopbackWithoutAllowRemote(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	err := g.validateConfig(GuiConfig{Address: "0.0.0.0:5900"})
	if err == nil {
		t.Fatal("expected error for non-loopback without allow-remote")
	}
}

func TestValidateConfigAllowsLoopback(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	if err := g.validateConfig(GuiConfig{Address: "127.0.0.1:5900"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := g.validateConfig(GuiConfig{Address: "localhost:5900"}); err != nil {
		t.Fatalf("unexpected error for localhost: %v", err)
	}
}

func TestValidateConfigAllowsRemoteWithFlag(t *testing.T) {
	g := NewGuiServer(GuiHandlers{})
	if err := g.validateConfig(GuiConfig{Address: "0.0.0.0:5900", AllowRemote: true}); err != nil {
		t.Fatalf("unexpected error with allow-remote: %v", err)
	}
}

func TestRequireHostGuard(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1:5900": true,
		"localhost:5900": true,
		"[::1]:5900":     true,
		"evil.com:5900":  false,
	}
	for host, want := range cases {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.Host = host
		w := httptest.NewRecorder()
		got := requireHostGuard(w, r)
		if got != want {
			t.Errorf("host %s: expected %v, got %v", host, want, got)
		}
	}
}

func TestErrorEnvelopeShape(t *testing.T) {
	data := errorEnvelope(domain.NewError(domain.ErrAuth, "bad token"))
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if payload["type"] != "error" {
		t.Errorf("expected type error, got %v", payload["type"])
	}
	if !strings.Contains(payload["message"].(string), "bad token") {
		t.Errorf("expected message, got %v", payload["message"])
	}
}

func TestLegacyQueryConfigDecodes(t *testing.T) {
	encoded := base64.RawURLEncoding.EncodeToString([]byte(`{"address":"h:1"}`))
	r := httptest.NewRequest(http.MethodGet, "/api/connect/stream?cfg="+encoded, nil)
	req, ok := legacyQueryConfig(r)
	if !ok {
		t.Fatal("expected legacy query config to decode")
	}
	if req.Address != "h:1" {
		t.Errorf("expected address h:1, got %q", req.Address)
	}
}
