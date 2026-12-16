package webui

import (
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"time"

	"ghostwire/internal/adapter/cli"
	"ghostwire/internal/domain"
	"ghostwire/internal/domain/input"
	"ghostwire/internal/domain/screen"
	"ghostwire/internal/port"
)

//go:embed static/*
var staticFS embed.FS

type GuiHandlers struct {
	Connect    func(ctx context.Context, opts port.ConnectOptions) (port.SessionPort, error)
	FetchInfo  func(opts port.ConnectOptions) (port.SessionInfo, error)
	StartServe func(opts port.ServeOptions) (ServerControl, error)
}

type ServerControl interface {
	Stats() port.ServerStats
	Stop()
}

type GuiConfig struct {
	Address string
	OpenURL string
}

type guiServer struct {
	handlers GuiHandlers
	sessions *sessionManager
	server   *serverRunner
	baseCtx  context.Context
}

type connectRequest struct {
	Address            string `json:"address"`
	Token              string `json:"token"`
	TokenFile          string `json:"tokenFile"`
	ClientName         string `json:"clientName"`
	Tls                bool   `json:"tls"`
	CaCert             string `json:"caCert"`
	Insecure           bool   `json:"insecure"`
	PingIntervalMs     int    `json:"pingIntervalMs"`
	PingTimeoutMs      int    `json:"pingTimeoutMs"`
	HandshakeTimeoutMs int    `json:"handshakeTimeoutMs"`
}

type serveRequest struct {
	Address        string `json:"address"`
	Token          string `json:"token"`
	TokenFile      string `json:"tokenFile"`
	Fps            int    `json:"fps"`
	MaxWidth       int    `json:"maxWidth"`
	Compress       string `json:"compress"`
	TlsCert        string `json:"tlsCert"`
	TlsKey         string `json:"tlsKey"`
	PingIntervalMs int    `json:"pingIntervalMs"`
	PingTimeoutMs  int    `json:"pingTimeoutMs"`
}

func NewGuiServer(handlers GuiHandlers) *guiServer {
	return &guiServer{
		handlers: handlers,
		sessions: newSessionManager(),
		server:   &serverRunner{},
	}
}

func (g *guiServer) Run(ctx context.Context, cfg GuiConfig) error {
	g.baseCtx = ctx
	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return domain.WrapError(err, domain.ErrTransport, "gui: failed to listen")
	}
	defer listener.Close()

	mux := http.NewServeMux()
	g.registerRoutes(mux)

	httpServer := &http.Server{Handler: mux}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		httpServer.Shutdown(shutdownCtx)
	}()

	g.sessions.closeAll("gui shutting down")
	g.server.Stop()

	addr := listener.Addr().String()
	fmt.Printf("gui: serving at http://%s\n", addr)
	if cfg.OpenURL != "" {
		fmt.Printf("gui: open %s in your browser\n", cfg.OpenURL)
	}

	if err := httpServer.Serve(listener); err != nil && err != http.ErrServerClosed {
		return domain.WrapError(err, domain.ErrTransport, "gui: server error")
	}
	g.sessions.closeAll("gui stopped")
	g.server.Stop()
	return nil
}

func (g *guiServer) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/", g.handleIndex)
	mux.HandleFunc("/app.js", g.handleAppJS)
	mux.HandleFunc("/app.css", g.handleAppCSS)
	mux.HandleFunc("/api/connect/info", g.handleInfo)
	mux.HandleFunc("/api/connect/stream", g.handleStream)
	mux.HandleFunc("/api/server/start", g.handleServerStart)
	mux.HandleFunc("/api/server/stop", g.handleServerStop)
	mux.HandleFunc("/api/server/status", g.handleServerStatus)
	mux.HandleFunc("/api/token/generate", g.handleTokenGenerate)
	mux.HandleFunc("/api/token/load", g.handleTokenLoad)
	mux.HandleFunc("/api/token/save", g.handleTokenSave)
}

func (g *guiServer) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	g.serveStatic(w, "static/index.html", "text/html; charset=utf-8")
}

func (g *guiServer) handleAppJS(w http.ResponseWriter, r *http.Request) {
	g.serveStatic(w, "static/app.js", "application/javascript; charset=utf-8")
}

func (g *guiServer) handleAppCSS(w http.ResponseWriter, r *http.Request) {
	g.serveStatic(w, "static/app.css", "text/css; charset=utf-8")
}

func (g *guiServer) serveStatic(w http.ResponseWriter, name, contentType string) {
	data, err := fs.ReadFile(staticFS, name)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Write(data)
}

func decodeBody(r *http.Request, target any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(target); err != nil {
		return domain.WrapError(err, domain.ErrConfig, "invalid request body")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, err error) {
	gw := domain.ToGhostwireError(err, domain.ErrInternal)
	status := httpStatusFor(gw.Code)
	writeJSON(w, status, map[string]any{
		"error":   gw.Message,
		"code":    string(gw.Code),
		"message": gw.Error(),
	})
}

func httpStatusFor(code domain.ErrorCode) int {
	switch code {
	case domain.ErrConfig:
		return http.StatusBadRequest
	case domain.ErrAuth, domain.ErrBusy:
		return http.StatusForbidden
	case domain.ErrTimeout:
		return http.StatusGatewayTimeout
	case domain.ErrUnsupported:
		return http.StatusNotImplemented
	default:
		return http.StatusInternalServerError
	}
}

func resolveConnectOptions(req connectRequest) (port.ConnectOptions, error) {
	token, _, err := cli.ResolveTokenForGui(req.Token, req.TokenFile)
	if err != nil {
		return port.ConnectOptions{}, err
	}
	if req.Address == "" {
		return port.ConnectOptions{}, domain.NewError(domain.ErrConfig, "address is required")
	}
	if token == "" {
		return port.ConnectOptions{}, domain.NewError(domain.ErrConfig,
			"token is required (or generate one from the token panel)")
	}
	name := req.ClientName
	if name == "" {
		name = "ghostwire-web"
	}
	opts := port.ConnectOptions{
		Address:            req.Address,
		Token:              token,
		ClientName:         name,
		HandshakeTimeoutMs: defaultInt(req.HandshakeTimeoutMs, 10000),
		PingIntervalMs:     defaultInt(req.PingIntervalMs, 5000),
		PingTimeoutMs:      defaultInt(req.PingTimeoutMs, 15000),
	}
	if req.Tls {
		opts.Tls = &port.TlsDialOptions{Insecure: req.Insecure, CaCertPath: req.CaCert}
	}
	return opts, nil
}

func resolveServeOptions(req serveRequest) (port.ServeOptions, error) {
	token, _, err := cli.ResolveTokenForGui(req.Token, req.TokenFile)
	if err != nil {
		return port.ServeOptions{}, err
	}
	if token == "" {
		return port.ServeOptions{}, domain.NewError(domain.ErrConfig,
			"token is required (generate one from the token panel)")
	}
	opts := port.ServeOptions{
		Address:            defaultString(req.Address, "0.0.0.0:5901"),
		Token:              token,
		Fps:                defaultInt(req.Fps, 10),
		MaxWidth:           defaultInt(req.MaxWidth, 1600),
		Compress:           defaultString(req.Compress, "deflate"),
		HandshakeTimeoutMs: 10000,
		PingIntervalMs:     defaultInt(req.PingIntervalMs, 5000),
		PingTimeoutMs:      defaultInt(req.PingTimeoutMs, 15000),
	}
	if opts.Fps < 1 || opts.Fps > 60 {
		return port.ServeOptions{}, domain.NewError(domain.ErrConfig, "fps must be between 1 and 60")
	}
	if req.TlsCert != "" || req.TlsKey != "" {
		if req.TlsCert == "" || req.TlsKey == "" {
			return port.ServeOptions{}, domain.NewError(domain.ErrConfig, "tlsCert and tlsKey must be used together")
		}
		opts.Tls = &port.TlsListenOptions{CertPath: req.TlsCert, KeyPath: req.TlsKey}
	}
	return opts, nil
}

func defaultInt(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func defaultString(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func (g *guiServer) handleInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req connectRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	opts, err := resolveConnectOptions(req)
	if err != nil {
		writeError(w, err)
		return
	}
	info, err := g.handlers.FetchInfo(opts)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"address": opts.Address,
		"screen":  map[string]int{"width": info.Screen.Width, "height": info.Screen.Height},
		"fps":     info.Fps,
		"server":  info.ServerVersion,
	})
}

func (g *guiServer) handleStream(w http.ResponseWriter, r *http.Request) {
	var req connectRequest
	if raw := r.URL.Query().Get("cfg"); raw != "" {
		data, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil {
			http.Error(w, "invalid config", http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(data, &req); err != nil {
			http.Error(w, "invalid config", http.StatusBadRequest)
			return
		}
	}
	opts, err := resolveConnectOptions(req)
	if err != nil {
		w.WriteHeader(httpStatusFor(domain.ToGhostwireError(err, domain.ErrInternal).Code))
		writeJSON(w, httpStatusFor(domain.ToGhostwireError(err, domain.ErrInternal).Code), map[string]any{
			"error": domain.ToGhostwireError(err, domain.ErrInternal).Message,
		})
		return
	}

	ws, err := upgradeWebSocket(w, r)
	if err != nil {
		return
	}

	session, err := g.handlers.Connect(g.baseCtx, opts)
	if err != nil {
		ws.WriteText(errorEnvelope(err))
		ws.Close()
		return
	}

	handle := g.sessions.add(session, ws)
	defer g.sessions.remove(handle)
	defer ws.Close()
	defer session.Close("viewer detached")

	wsDone := make(chan struct{})
	go func() {
		defer close(wsDone)
		handle.readInputs()
	}()

	events := session.Events()
	for {
		select {
		case <-g.baseCtx.Done():
			return
		case <-wsDone:
			return
		case ev, ok := <-events:
			if !ok {
				ws.WriteText(closeEnvelope("session ended"))
				return
			}
			if err := handle.forward(ev); err != nil {
				return
			}
		}
	}
}

func (g *guiServer) handleServerStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req serveRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	opts, err := resolveServeOptions(req)
	if err != nil {
		writeError(w, err)
		return
	}
	control, err := g.handlers.StartServe(opts)
	if err != nil {
		writeError(w, err)
		return
	}
	g.server.set(control, opts)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "address": opts.Address})
}

func (g *guiServer) handleServerStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	stopped := g.server.Stop()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "stopped": stopped})
}

func (g *guiServer) handleServerStatus(w http.ResponseWriter, r *http.Request) {
	status := g.server.Status()
	writeJSON(w, http.StatusOK, status)
}

func (g *guiServer) handleTokenGenerate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token, err := cli.GenerateToken()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token})
}

type tokenFileRequest struct {
	Path string `json:"path"`
}

func (g *guiServer) handleTokenLoad(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req tokenFileRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	path := req.Path
	if path == "" {
		path = cli.DefaultTokenPath()
	}
	token, err := cli.LoadTokenFile(path)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "path": path})
}

type tokenSaveRequest struct {
	Path  string `json:"path"`
	Token string `json:"token"`
	Force bool   `json:"force"`
}

func (g *guiServer) handleTokenSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req tokenSaveRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, err)
		return
	}
	if req.Token == "" {
		writeError(w, domain.NewError(domain.ErrConfig, "token is empty"))
		return
	}
	path := req.Path
	if path == "" {
		path = cli.DefaultTokenPath()
	}
	if err := cli.SaveTokenFile(path, req.Token, req.Force); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
}

func errorEnvelope(err error) []byte {
	gw := domain.ToGhostwireError(err, domain.ErrInternal)
	return mustJSON(map[string]any{
		"type":    "error",
		"code":    string(gw.Code),
		"message": gw.Message,
	})
}

func closeEnvelope(reason string) []byte {
	return mustJSON(map[string]any{"type": "bye", "reason": reason})
}

func mustJSON(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		return []byte(`{"type":"error","message":"encode failed"}`)
	}
	return data
}

type streamHandle struct {
	session port.SessionPort
	ws      *wsConn
	mu      sync.Mutex
	closed  bool
}

func (h *streamHandle) forward(ev port.SessionEvent) error {
	if ev.Frame != nil {
		return h.sendFrame(*ev.Frame)
	}
	if ev.Screen != nil {
		return h.ws.WriteText(mustJSON(map[string]any{
			"type":   "screen",
			"width":  ev.Screen.Width,
			"height": ev.Screen.Height,
		}))
	}
	return nil
}

func (h *streamHandle) sendFrame(frame screen.ScreenFrame) error {
	header := mustJSON(map[string]any{
		"type":    "frame",
		"width":   frame.Width,
		"height":  frame.Height,
		"format":  "rgba8",
		"length":  len(frame.Data) / 4,
		"dropped": h.session.Stats().FramesDropped,
		"rttMs":   h.session.Stats().RttMs,
		"fps":     h.session.Stats().Fps,
	})
	if err := h.ws.WriteText(header); err != nil {
		return err
	}
	return h.ws.WriteBinary(bgraToRGBA(frame.Data))
}

func bgraToRGBA(data []byte) []byte {
	out := make([]byte, len(data))
	for i := 0; i+3 < len(data); i += 4 {
		out[i] = data[i+2]
		out[i+1] = data[i+1]
		out[i+2] = data[i]
		out[i+3] = 0xff
	}
	return out
}

func (h *streamHandle) readInputs() {
	info := h.session.Info()
	screenW, screenH := info.Screen.Width, info.Screen.Height
	for {
		opcode, payload, err := h.ws.ReadMessage()
		if err != nil {
			return
		}
		if opcode != opText {
			continue
		}
		var msg inputMessage
		if err := json.Unmarshal(payload, &msg); err != nil {
			continue
		}
		if msg.Type == "screen" && msg.Width > 0 && msg.Height > 0 {
			screenW, screenH = msg.Width, msg.Height
			continue
		}
		for _, ev := range msg.toEvents(screenW, screenH) {
			h.session.SendInput(ev)
		}
	}
}

type inputMessage struct {
	Type      string   `json:"type"`
	Kind      string   `json:"kind"`
	Key       uint16   `json:"key"`
	Code      uint16   `json:"code"`
	Down      bool     `json:"down"`
	Modifiers uint16   `json:"modifiers"`
	Button    uint16   `json:"button"`
	X         float64  `json:"x"`
	Y         float64  `json:"y"`
	DeltaY    int16    `json:"deltaY"`
	Text      string   `json:"text"`
	Width     int      `json:"width"`
	Height    int      `json:"height"`
	Events    []string `json:"events"`
}

func (m inputMessage) toEvents(screenW, screenH int) []input.InputEvent {
	switch m.Kind {
	case "key":
		return []input.InputEvent{input.KeyEvent{
			Key:       input.Key(m.Key),
			Down:      m.Down,
			Modifiers: input.Modifier(m.Modifiers),
		}}
	case "mouseMove":
		x, y := scalePoint(m.X, m.Y, screenW, screenH)
		return []input.InputEvent{input.MouseMoveEvent{X: x, Y: y, Modifiers: input.Modifier(m.Modifiers)}}
	case "mouseButton":
		x, y := scalePoint(m.X, m.Y, screenW, screenH)
		return []input.InputEvent{input.MouseButtonEvent{
			Button:    input.MouseButton(m.Button),
			Down:      m.Down,
			X:         x,
			Y:         y,
			Modifiers: input.Modifier(m.Modifiers),
		}}
	case "wheel":
		x, y := scalePoint(m.X, m.Y, screenW, screenH)
		return []input.InputEvent{input.WheelEvent{X: x, Y: y, DeltaY: m.DeltaY, Modifiers: input.Modifier(m.Modifiers)}}
	case "text":
		var events []input.InputEvent
		for _, r := range m.Text {
			if r > 0xffff {
				continue
			}
			events = append(events, input.TextEvent{Code: uint16(r)})
		}
		return events
	}
	return nil
}

func scalePoint(x, y float64, screenW, screenH int) (int32, int32) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	px := int32(x)
	py := int32(y)
	if screenW > 0 && px > int32(screenW-1) {
		px = int32(screenW - 1)
	}
	if screenH > 0 && py > int32(screenH-1) {
		py = int32(screenH - 1)
	}
	return px, py
}

type sessionManager struct {
	mu    sync.Mutex
	items map[*streamHandle]struct{}
}

func newSessionManager() *sessionManager {
	return &sessionManager{items: make(map[*streamHandle]struct{})}
}

func (m *sessionManager) add(session port.SessionPort, ws *wsConn) *streamHandle {
	handle := &streamHandle{session: session, ws: ws}
	m.mu.Lock()
	m.items[handle] = struct{}{}
	m.mu.Unlock()
	return handle
}

func (m *sessionManager) remove(handle *streamHandle) {
	m.mu.Lock()
	delete(m.items, handle)
	m.mu.Unlock()
}

func (m *sessionManager) closeAll(reason string) {
	m.mu.Lock()
	handles := make([]*streamHandle, 0, len(m.items))
	for handle := range m.items {
		handles = append(handles, handle)
	}
	m.items = make(map[*streamHandle]struct{})
	m.mu.Unlock()

	for _, handle := range handles {
		handle.ws.WriteText(closeEnvelope(reason))
		handle.session.Close(reason)
		handle.ws.Close()
	}
}

type serverRunner struct {
	mu      sync.Mutex
	control ServerControl
	opts    port.ServeOptions
}

func (r *serverRunner) set(control ServerControl, opts port.ServeOptions) {
	r.mu.Lock()
	r.control = control
	r.opts = opts
	r.mu.Unlock()
}

func (r *serverRunner) Stop() bool {
	r.mu.Lock()
	control := r.control
	r.control = nil
	r.mu.Unlock()
	if control == nil {
		return false
	}
	control.Stop()
	return true
}

type serverStatus struct {
	Running bool           `json:"running"`
	Address string         `json:"address,omitempty"`
	Fps     int            `json:"fps,omitempty"`
	MaxW    int            `json:"maxWidth,omitempty"`
	Stats   port.ServerStats `json:"stats"`
}

func (r *serverRunner) Status() serverStatus {
	r.mu.Lock()
	control := r.control
	opts := r.opts
	r.mu.Unlock()
	if control == nil {
		return serverStatus{Running: false}
	}
	return serverStatus{
		Running: true,
		Address: opts.Address,
		Fps:     opts.Fps,
		MaxW:    opts.MaxWidth,
		Stats:   control.Stats(),
	}
}
