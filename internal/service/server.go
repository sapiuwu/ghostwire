package service

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"sync"
	"time"

	"ghostwire/internal/domain"
	"ghostwire/internal/domain/input"
	"ghostwire/internal/domain/protocol"
	"ghostwire/internal/domain/screen"
	"ghostwire/internal/port"
)

type ServerDeps struct {
	Transport  port.TransportPort
	Capturer   port.ScreenCapturerPort
	Injector   port.InputInjectorPort
	Clipboard  port.ClipboardPort
	Compressor port.CompressorPort
	Logger     port.Logger
}

type ServerService struct {
	deps     ServerDeps
	host     *hostState
	mu       sync.Mutex
	counters port.ServerStats
}

type hostState struct {
	opts       port.ServeOptions
	listener   port.Listener
	sessions   map[*activeSession]struct{}
	closed     bool
	record     *recorder
	downloads  *fileReceiver
	failedAuth []time.Time
}

type activeSession struct {
	conn           port.Conn
	decoder        protocol.MessageDecoder
	authenticated  bool
	closed         bool
	lastSeenAt     time.Time
	handshakeTimer *time.Timer
	keepaliveTimer *time.Ticker
	paused         bool
}

func NewServerService(deps ServerDeps) *ServerService {
	return &ServerService{deps: deps}
}

func (s *ServerService) Stats() port.ServerStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.counters
}

func tokensEqual(a, b string) bool {
	hashA := sha256.Sum256([]byte(a))
	hashB := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(hashA[:], hashB[:]) == 1
}

const (
	authWindowMs    = 60000
	authMaxFailures = 10
)

func (s *ServerService) Serve(opts port.ServeOptions, ctx context.Context) error {
	s.mu.Lock()
	if s.host != nil {
		s.mu.Unlock()
		return domain.NewError(domain.ErrInternal, "server is already running")
	}
	if opts.Token == "" {
		s.mu.Unlock()
		return domain.NewError(domain.ErrAuth, "a token is required to start the server")
	}
	if opts.Fps < 1 || opts.Fps > 60 {
		s.mu.Unlock()
		return domain.NewError(domain.ErrInternal, "fps must be between 1 and 60")
	}
	s.mu.Unlock()

	if err := s.deps.Capturer.Start(port.CaptureOptions{MaxWidth: opts.MaxWidth, Monitor: opts.Monitor}); err != nil {
		return err
	}
	defer s.deps.Capturer.Close()

	listener, err := s.deps.Transport.Listen(opts.Address, opts.Tls)
	if err != nil {
		return err
	}
	defer listener.Close()

	host := &hostState{
		opts:     opts,
		listener: listener,
		sessions: make(map[*activeSession]struct{}),
	}
	if opts.RecordPath != "" {
		rec, err := newRecorder(opts.RecordPath)
		if err != nil {
			return err
		}
		host.record = rec
	}
	if opts.ReceiveDir != "" {
		host.downloads = newFileReceiver(opts.ReceiveDir)
	}

	s.mu.Lock()
	s.host = host
	s.mu.Unlock()

	screenBounds := s.deps.Capturer.Bounds()
	s.deps.Logger.Info("server listening",
		map[string]any{"address": listener.Address(),
			"screen": fmt.Sprintf("%dx%d", screenBounds.Width, screenBounds.Height),
			"fps":    opts.Fps})

	var lastPixels []byte
	var lastBounds screen.ScreenSize = screenBounds
	var seq uint32

	listener.OnConnection(func(conn port.Conn) {
		s.acceptConnection(conn, host, &lastPixels, &lastBounds, &seq)
	})
	listener.OnError(func(err error) {
		s.deps.Logger.Error("listener error", map[string]any{"error": err.Error()})
	})

	clipTicker := time.NewTicker(1 * time.Second)
	defer clipTicker.Stop()
	var lastLocalClip string
	clipInit := false

	ticker := time.NewTicker(time.Second / time.Duration(opts.Fps))
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return s.shutdown(host)
		case <-ticker.C:
			s.captureTick(host, &lastPixels, &lastBounds, &seq)
		case <-clipTicker.C:
			if opts.Clipboard {
				s.clipboardTick(host, &lastLocalClip, &clipInit)
			}
		}
	}
}

func (s *ServerService) clipboardTick(host *hostState, lastLocal *string, init *bool) {
	if s.deps.Clipboard == nil {
		return
	}
	text, err := s.deps.Clipboard.ReadText()
	if err != nil {
		return
	}
	if *init && text == *lastLocal {
		return
	}
	*init = true
	*lastLocal = text
	s.broadcastClipboard(host, text)
}

func (s *ServerService) broadcastClipboard(host *hostState, text string) {
	data := protocol.EncodeJSONMessage(protocol.MsgClipboard, protocol.ClipboardPayload{Text: text})
	s.mu.Lock()
	sessions := make([]*activeSession, 0, len(host.sessions))
	for a := range host.sessions {
		sessions = append(sessions, a)
	}
	s.mu.Unlock()
	for _, a := range sessions {
		s.mu.Lock()
		auth := a.authenticated
		closed := a.closed
		s.mu.Unlock()
		if auth && !closed {
			a.conn.Write(data)
		}
	}
}

func (s *ServerService) authenticatedSessions(host *hostState) []*activeSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*activeSession, 0, len(host.sessions))
	for a := range host.sessions {
		if a.authenticated && !a.closed {
			out = append(out, a)
		}
	}
	return out
}

func (s *ServerService) captureTick(host *hostState, lastPixels *[]byte, lastBounds *screen.ScreenSize, seq *uint32) {
	s.mu.Lock()
	closed := host.closed
	s.mu.Unlock()
	if closed {
		return
	}

	sessions := s.authenticatedSessions(host)
	if len(sessions) == 0 {
		return
	}

	allPaused := true
	for _, a := range sessions {
		s.mu.Lock()
		p := a.paused
		s.mu.Unlock()
		if !p {
			allPaused = false
			break
		}
	}
	if allPaused {
		return
	}

	frame := s.grabFrame()
	if frame == nil {
		return
	}

	if host.record != nil {
		host.record.append(*frame)
	}

	bounds := s.deps.Capturer.Bounds()
	if bounds.Width != lastBounds.Width || bounds.Height != lastBounds.Height {
		*lastBounds = bounds
		*lastPixels = nil
		s.broadcastScreenInfo(host, bounds)
	}

	if *lastPixels != nil && screen.SamePixels(frame.Data, *lastPixels) {
		s.mu.Lock()
		s.counters.FramesSkipped++
		s.mu.Unlock()
		return
	}

	rawLength := len(frame.Data)
	encoding := protocol.FrameRaw
	body := frame.Data

	switch {
	case host.opts.Compress == "delta":
		var prev []byte
		if *lastPixels != nil && len(*lastPixels) == rawLength {
			prev = *lastPixels
		}
		rects, rectPixels := protocol.DiffRects(frame.Data, prev, frame.Width, frame.Height)
		body = protocol.EncodeDelta(rects, rectPixels)
		encoding = protocol.FrameDelta
	case s.deps.Compressor.Name() == "deflate":
		compressed, err := s.deps.Compressor.Compress(frame.Data)
		if err != nil {
			s.deps.Logger.Warn("frame compression failed", map[string]any{"error": err.Error()})
			return
		}
		body = compressed
		encoding = protocol.FrameDeflate
	}

	metaBytes := protocol.EncodeFrameMeta(protocol.FrameMeta{
		Seq:         *seq,
		TimestampMs: frame.TimestampMs,
		Width:       uint16(frame.Width),
		Height:      uint16(frame.Height),
		PixelFormat: uint8(protocol.PixelBGRA8),
		Encoding:    uint8(encoding),
		RawLength:   uint32(rawLength),
	})
	*seq++

	payload := append(metaBytes, body...)
	message := protocol.EncodeMessage(protocol.MsgFrame, payload, 0)
	*lastPixels = frame.Data

	for _, a := range sessions {
		flushed := a.conn.Write(message)
		s.mu.Lock()
		a.paused = !flushed
		s.counters.FramesSent++
		s.counters.BytesSent += len(payload)
		s.mu.Unlock()
	}
}

func (s *ServerService) grabFrame() *screen.ScreenFrame {
	defer func() {
		if r := recover(); r != nil {
			s.deps.Logger.Warn("capture failed", map[string]any{"error": fmt.Sprintf("%v", r)})
		}
	}()
	frame := s.deps.Capturer.Grab()
	return &frame
}

func (s *ServerService) broadcastScreenInfo(host *hostState, size screen.ScreenSize) {
	data := protocol.EncodeJSONMessage(protocol.MsgScreenInfo, protocol.ScreenInfoPayload{
		Width: size.Width, Height: size.Height,
	})
	for _, a := range s.authenticatedSessions(host) {
		a.conn.Write(data)
	}
}

func (s *ServerService) authRateLimited(host *hostState) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	kept := host.failedAuth[:0]
	for _, t := range host.failedAuth {
		if now.Sub(t) < authWindowMs*time.Millisecond {
			kept = append(kept, t)
		}
	}
	host.failedAuth = kept
	return len(host.failedAuth) >= authMaxFailures
}

func (s *ServerService) recordAuthFailure(host *hostState) {
	s.mu.Lock()
	host.failedAuth = append(host.failedAuth, time.Now())
	s.mu.Unlock()
}

func (s *ServerService) acceptConnection(conn port.Conn, host *hostState, lastPixels *[]byte, lastBounds *screen.ScreenSize, seq *uint32) {
	s.mu.Lock()
	s.counters.ConnectionsAccepted++
	if !host.opts.AllowMultiple && len(host.sessions) > 0 {
		conn.Write(protocol.EncodeMessage(protocol.MsgError,
			protocol.EncodeError(protocol.ErrorPayload{Code: "busy", Message: "another viewer is already connected"}), 0))
		time.AfterFunc(time.Duration(host.opts.HandshakeTimeoutMs)*time.Millisecond, func() {
			conn.Close()
		})
		s.deps.Logger.Warn("rejected viewer: session busy")
		s.mu.Unlock()
		return
	}

	active := &activeSession{
		conn:       conn,
		lastSeenAt: time.Now(),
	}
	host.sessions[active] = struct{}{}
	s.mu.Unlock()

	s.deps.Logger.Info("viewer connecting", map[string]any{"remote": conn.RemoteAddress()})

	active.handshakeTimer = time.AfterFunc(time.Duration(host.opts.HandshakeTimeoutMs)*time.Millisecond, func() {
		s.failSession(active, host, "timeout", "handshake timed out")
	})

	active.keepaliveTimer = time.NewTicker(time.Duration(host.opts.PingIntervalMs) * time.Millisecond)
	go func() {
		for range active.keepaliveTimer.C {
			s.mu.Lock()
			if active.closed {
				s.mu.Unlock()
				return
			}
			if time.Since(active.lastSeenAt) > time.Duration(host.opts.PingTimeoutMs)*time.Millisecond {
				s.mu.Unlock()
				s.closeSession(active, host, "ping timeout")
				return
			}
			s.mu.Unlock()
			conn.Write(protocol.EncodeJSONMessage(protocol.MsgPing, protocol.PingPayload{T: time.Now().UnixMilli()}))
		}
	}()

	conn.OnDrain(func() {
		s.mu.Lock()
		active.paused = false
		s.mu.Unlock()
	})

	conn.OnData(func(chunk []byte) {
		s.mu.Lock()
		if active.closed {
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()

		messages, err := active.decoder.Feed(chunk)
		if err != nil {
			gw := domain.ToGhostwireError(err, domain.ErrProtocol)
			s.failSession(active, host, string(gw.Code), gw.Message)
			return
		}
		for _, msg := range messages {
			s.mu.Lock()
			if active.closed {
				s.mu.Unlock()
				break
			}
			s.mu.Unlock()
			s.handleMessage(active, msg, host, lastPixels, seq)
		}
	})

	conn.OnError(func(err error) {
		s.deps.Logger.Debug("connection error", map[string]any{"error": err.Error()})
		s.closeSession(active, host, err.Error())
	})

	conn.OnClose(func() {
		s.closeSession(active, host, "peer closed")
	})
}

func (s *ServerService) handleMessage(active *activeSession, msg protocol.DecodedMessage, host *hostState, lastPixels *[]byte, seq *uint32) {
	s.mu.Lock()
	active.lastSeenAt = time.Now()
	s.mu.Unlock()

	if !active.authenticated {
		if msg.Kind != protocol.MsgHello {
			s.failSession(active, host, "protocol", "expected handshake message")
			return
		}
		s.handleHello(active, msg, host, lastPixels, seq)
		return
	}

	switch msg.Kind {
	case protocol.MsgInput:
		payload, err := protocol.DecodeControlPayload(msg)
		if err != nil {
			return
		}
		event, err := input.DecodeInputEvent(payload)
		if err != nil {
			s.deps.Logger.Warn("invalid input event", map[string]any{"error": err.Error()})
			return
		}
		s.deps.Injector.Inject(event)
		s.mu.Lock()
		s.counters.InputEvents++
		s.mu.Unlock()

	case protocol.MsgClipboard:
		if !host.opts.Clipboard || s.deps.Clipboard == nil {
			return
		}
		payload, err := protocol.DecodeControlPayload(msg)
		if err != nil {
			return
		}
		cb, err := protocol.DecodeClipboard(payload)
		if err != nil {
			return
		}
		if err := s.deps.Clipboard.WriteText(cb.Text); err != nil {
			s.deps.Logger.Debug("clipboard write failed", map[string]any{"error": err.Error()})
		}

	case protocol.MsgFile:
		s.handleFile(host, msg)

	case protocol.MsgPing:
		payload, err := protocol.DecodeControlPayload(msg)
		if err != nil {
			return
		}
		ping, err := protocol.DecodePing(payload)
		if err != nil {
			return
		}
		active.conn.Write(protocol.EncodeJSONMessage(protocol.MsgPong, protocol.PingPayload{T: ping.T}))

	case protocol.MsgPong:
		// ignore

	case protocol.MsgBye:
		payload, err := protocol.DecodeControlPayload(msg)
		if err != nil {
			return
		}
		bye, err := protocol.DecodeBye(payload)
		if err != nil {
			return
		}
		s.closeSession(active, host, bye.Reason)

	case protocol.MsgHello:
		s.failSession(active, host, "protocol", "duplicate handshake")

	default:
		s.deps.Logger.Warn("unexpected message from viewer", map[string]any{"kind": msg.Kind})
	}
}

func (s *ServerService) handleFile(host *hostState, msg protocol.DecodedMessage) {
	if host.downloads == nil {
		return
	}
	payload, err := protocol.DecodeControlPayload(msg)
	if err != nil {
		return
	}
	fp, err := protocol.DecodeFile(payload)
	if err != nil {
		return
	}
	fm := fileMessageFromProtocol(fp)
	if err := host.downloads.handle(fm); err != nil {
		s.deps.Logger.Warn("file receive failed", map[string]any{"error": err.Error()})
	}
}

func (s *ServerService) handleHello(active *activeSession, msg protocol.DecodedMessage, host *hostState, lastPixels *[]byte, seq *uint32) {
	payload, err := protocol.DecodeControlPayload(msg)
	if err != nil {
		s.failSession(active, host, "protocol", err.Error())
		return
	}
	hello, err := protocol.DecodeHello(payload)
	if err != nil {
		s.failSession(active, host, "protocol", err.Error())
		return
	}

	if hello.ProtocolVersion != protocol.ProtocolVersion {
		active.conn.Write(protocol.EncodeMessage(protocol.MsgWelcome,
			protocol.EncodeWelcome(protocol.WelcomePayload{
				Ok:     false,
				Reason: fmt.Sprintf("protocol version %d required", protocol.ProtocolVersion),
			}), 0))
		s.closeSession(active, host, "protocol version mismatch")
		return
	}

	if s.authRateLimited(host) {
		s.deps.Logger.Warn("rejected viewer: too many auth failures")
		active.conn.Write(protocol.EncodeMessage(protocol.MsgWelcome,
			protocol.EncodeWelcome(protocol.WelcomePayload{Ok: false, Reason: "rate limited"}), 0))
		s.closeSession(active, host, "rate limited")
		return
	}

	if !tokensEqual(hello.Token, host.opts.Token) {
		s.recordAuthFailure(host)
		s.deps.Logger.Warn("rejected unauthorized viewer", map[string]any{"clientName": hello.ClientName})
		active.conn.Write(protocol.EncodeMessage(protocol.MsgWelcome,
			protocol.EncodeWelcome(protocol.WelcomePayload{Ok: false, Reason: "unauthorized"}), 0))
		s.closeSession(active, host, "unauthorized viewer")
		return
	}

	if active.handshakeTimer != nil {
		active.handshakeTimer.Stop()
		active.handshakeTimer = nil
	}

	active.authenticated = true
	s.mu.Lock()
	s.counters.SessionsServed++
	s.mu.Unlock()

	bounds := s.deps.Capturer.Bounds()
	*lastPixels = nil

	fps := host.opts.Fps
	active.conn.Write(protocol.EncodeMessage(protocol.MsgWelcome,
		protocol.EncodeWelcome(protocol.WelcomePayload{
			Ok:            true,
			ServerVersion: protocol.ServerVersion,
			Screen:        &protocol.ScreenSize{Width: bounds.Width, Height: bounds.Height},
			Fps:           &fps,
		}), 0))

	s.deps.Logger.Info("viewer connected", map[string]any{"clientName": hello.ClientName})
}

func (s *ServerService) failSession(active *activeSession, host *hostState, code string, message string) {
	s.mu.Lock()
	if active.closed {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	func() {
		defer func() { recover() }()
		active.conn.Write(protocol.EncodeMessage(protocol.MsgError,
			protocol.EncodeError(protocol.ErrorPayload{Code: code, Message: message}), 0))
	}()
	s.closeSession(active, host, message)
}

func (s *ServerService) closeSession(active *activeSession, host *hostState, reason string) {
	s.mu.Lock()
	if active.closed {
		s.mu.Unlock()
		return
	}
	active.closed = true
	if active.handshakeTimer != nil {
		active.handshakeTimer.Stop()
	}
	if active.keepaliveTimer != nil {
		active.keepaliveTimer.Stop()
	}
	delete(host.sessions, active)
	s.mu.Unlock()

	s.deps.Injector.ReleaseAll()
	active.conn.Close()
	s.deps.Logger.Info("session closed", map[string]any{"reason": reason})
}

func (s *ServerService) shutdown(host *hostState) error {
	s.mu.Lock()
	host.closed = true
	sessions := make([]*activeSession, 0, len(host.sessions))
	for a := range host.sessions {
		sessions = append(sessions, a)
	}
	s.mu.Unlock()

	for _, a := range sessions {
		func() {
			defer func() { recover() }()
			a.conn.Write(protocol.EncodeJSONMessage(protocol.MsgBye,
				protocol.ByePayload{Reason: "server shutting down"}))
		}()
		s.closeSession(a, host, "server shutting down")
	}

	if host.record != nil {
		host.record.close()
	}

	host.listener.Close()
	s.deps.Injector.Close()
	s.deps.Logger.Info("server stopped")
	return nil
}
