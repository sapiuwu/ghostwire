# Ghostwire — Progress Summary & Agent Blueprint

> Dokumen ini dibaca untuk melanjutkan proyek di sesi/agent lain. Isinya: status saat ini,
> keputusan desain, spesifikasi protokol, dan daftar pekerjaan tersisa.
> Update dokumen ini setiap kali ada perubahan besar.

## 1. Ringkasan proyek

**ghostwire** = aplikasi CLI remote desktop untuk Windows, dibangun dengan **Go**
(arsitektur **hexagonal**: ports & adapters), protokol custom mirip RDP bernama **GWRD** over TCP,
viewer berupa **renderer terminal ANSI half-block** (setiap cell = 2 pixel: blok `▀`).

Perintah CLI:
- `ghostwire serve` — sajikan layar mesin ini (capture GDI + input injection SendInput)
- `ghostwire connect <host:port>` — lihat & kendalikan server dari terminal ini
- `ghostwire info <host:port>` — tanya info sesi server (screen/fps/version), ada `--json`
- `ghostwire token generate` — buat token auth acak (crypto/rand) dan simpan ke file token;
  serve/connect/info memakai file itu sebagai fallback token

## 2. Status saat ini

| Item | Status |
|---|---|
| Seluruh source Go (30 file) | ✅ selesai |
| `go vet ./...` | ✅ OK |
| `go build ./...` | ✅ OK |
| CLI help (`serve`/`connect`/`info`) | ✅ via cobra |
| Unit/integration test | ❌ belum |
| Docs (`README.md`, `docs/*`) | ❌ belum |
| Smoke test e2e serve+info+auth | ❌ belum |
| Verifikasi akhir (`go test ./...`, e2e viewer TTY) | ❌ belum |

**Perintah verifikasi:** `go vet ./...` → `go test ./...` → `go build ./cmd/ghostwire` → smoke test (§9).

## 3. Stack, tooling, konvensi (WAJIB ikuti)

- Go **1.22+**, module name `ghostwire`.
- Deps runtime: `github.com/spf13/cobra` (CLI), `golang.org/x/sys` (Windows support), `golang.org/x/term` (raw mode TTY).
- Stdlib: `compress/flate`, `crypto/sha256`, `crypto/subtle`, `crypto/tls`, `encoding/binary`, `encoding/json`, `net`, `os`, `syscall`, `unsafe`.
- Scripts: `go build ./cmd/ghostwire`, `go vet ./...`, `go test ./...`
- **Jangan pernah menambah komentar di kode** (kecuali diminta). Dokumentasi = file markdown.
- Logging selalu ke **stderr** (stdout khusus renderer ANSI).
- Bahasa komunikasi user: **Indonesia**.
- Error codes domain (`internal/domain/errors.go`): `protocol, version, auth, busy, timeout, closed, transport, unsupported, config, internal`. Exit code CLI: config→2, auth→3, timeout→4, busy→5, lainnya→1.
- Token env fallback: `GHOSTWIRE_TOKEN` (via `os.Getenv`).
- Urutan sumber token CLI: `--token` → `GHOSTWIRE_TOKEN` → file token
  (`--token-file`, default `ghostwire.token` di direktori kerja, dibuat `ghostwire token generate`).

## 4. Peta direktori (semua file)

```
go.mod                                  # module ghostwire, go 1.22.0
cmd/ghostwire/main.go                   # composition root
internal/domain/
  errors.go                             # GhostwireError + ErrorCode
  protocol/constants.go                 # MAGIC GWRD, versi 1, ukuran header/meta, MessageKind, SERVER_VERSION
  protocol/codec.go                     # EncodeMessage/EncodeJSONMessage, MessageDecoder (feed fragment-safe)
  protocol/messages.go                  # JSON control: Hello/Welcome/Ping/Error/Bye/ScreenInfo (+validasi)
  protocol/frame.go                     # FrameMeta 32B encode/decode
  input/events.go                       # Key/Modifier/MouseButton, InputEvent, codec 20B
  screen/frame.go                       # ScreenFrame, ScaleFrameNearest, SamePixels
internal/port/
  server.go                             # ServerPort, ServeOptions, ConnectOptions, TlsOptions
  viewer.go                             # ViewerPort, SessionPort, SessionEvent, SessionInfo, SessionStats
  transport.go                          # Conn, Listener, TransportPort
  capture.go                            # ScreenCapturerPort, CaptureOptions
  inject.go                             # InputInjectorPort
  compress.go                           # CompressorPort
  logger.go                             # Logger, LogLevel, IsLevelEnabled
internal/service/
  server.go                             # ServerService (handshake/auth, capture loop, keepalive, backpressure)
  client.go                             # ClientService (connect, inbox pump, queue drop-4, stats rtt/fps)
  session_e2e_test.go                   # e2e handshake/auth/busy lewat TCP sungguhan (butuh mockCapturer)
internal/util/asyncqueue.go             # AsyncQueue generic (channel-based)
internal/adapter/
  cli/cli.go                            # cobra CLI: serve/connect/info/token + validation
  cli/token.go                          # GenerateToken/SaveTokenFile/LoadTokenFile + resolveToken
  terminal/input_parser.go              # ParseTerminalInput, KeyFromChar, MapCellToScreen
  terminal/ansi_renderer.go             # AnsiRenderer diff-based, status line
  terminal/viewer.go                    # TerminalViewer (raw mode, flush ESC 50ms, Ctrl+Q, resize)
  transport/tcp.go                      # parseAddress, TCP + TLS, connect timeout 10s
  capture/gdi.go                        # GDI capturer (stub/scaffold, build tag)
  capture/gdi_other.go                  # non-Windows stub (returns unsupported)
  inject/sendinput_windows.go           # SendInput via syscall (INPUT struct 28B)
  inject/sendinput_other.go             # non-Windows stub (returns unsupported)
  compress/deflate.go                   # compress/flate level 1
  compress/null.go                      # name 'none'
  logging/console.go                    # ConsoleLogger(level, sink=stderr)
test/                                   # ❌ belum dibuat
```

Arah dependensi: **domain ← ports ← services ← adapters; main.go menyusun semuanya.**
Adapter primary TIDAK boleh di-import oleh core/services (hanya sebaliknya).

## 5. Arsitektur & alur kerja

- **Server** (`ServerService.Serve(opts, ctx)`): `capturer.Start()` → `transport.Listen()` →
  ticker `time.NewTicker(1s/fps)` → grab → skip bila piksel sama →
  deflate → tulis frame. Berhenti & cleanup saat `ctx` cancelled (kirim Bye → tutup listener →
  `capturer.Close()` → `injector.Close()`).
- **Handshake**: client kirim `Hello{ProtocolVersion, ClientName, Token}` → server balas
  `Welcome{Ok:true,ServerVersion,Screen,Fps}` atau `Welcome{Ok:false,Reason:'unauthorized'}` + tutup.
  Client kedua saat sesi aktif terima `Error{Code:'busy'}` + tutup. Timeout handshake 10s (fix).
- **Auth**: `crypto/sha256` + `crypto/subtle.ConstantTimeCompare`. Token wajib non-empty.
- **Keepalive**: keduanya kirim `Ping{T}` tiap `pingIntervalMs` (default 5000), tutup sesi bila
  `pingTimeoutMs` (default 15000) tidak ada aktivitas; Pong dipakai hitung `rttMs`.
- **Backpressure**: `Conn.Write()` → boolean; server set `active.paused = !flushed`, resume via
  `OnDrain`. Client: inbox slice + `pump()` goroutine sekuensial; queue event dibatasi 4, frame tertua
  di-drop (`framesDropped++`).
- **Viewer**: `TerminalViewer.Run(ctx, opts)` — cek TTY dulu (error `unsupported`),
  connect, `renderer.Begin()` (hide cursor, no-wrap, mouse 1000/1002/1003/1006, clear), raw mode via
  `golang.org/x/term.MakeRaw`, goroutine baca stdin → parser → `sendInput`; cleanup di
  `defer` (`term.Restore`, `renderer.End()`).

## 6. Spesifikasi protokol GWRD (ringkas, versi 1)

**Header 12 byte, big-endian:**
`magic u32=0x47575244('GWRD') | version u8=1 | kind u8 | flags u16 | payloadLen u32`
- `flags` bit0 = Deflate (untuk payload JSON kontrol).
- `MAX_PAYLOAD_SIZE` = 32 MB; decoder melempar `protocol` bila magic/version salah.

**MessageKind:** Hello=1, Welcome=2, Frame=3, Input=4, Ping=5, Pong=6, Error=7, Bye=8, ScreenInfo=9.

**Frame** = `FrameMeta 32B + payload piksel`:
`seq u32 | timestampMs u64 | x u16 | y u16 | w u16 | h u16 | pixelFormat u8(0=BGRA8) | encoding u8(0=Raw,1=Deflate) | rawLength u32 | reserved`.
`rawLength` WAJIB = w*h*4 (divalidasi decoder). `MAX_FRAME_RAW_SIZE` = 64 MB.

**Input event = 20 byte:** `kind u8 (Key=1,MouseMove=2,MouseButton=3,Wheel=4,Text=5) | flags u8(bit0=down) | modifiers u16 | code u16 | pad u16 | x i32 | y i32 | deltaY i16 | pad i16`.
- Key.code = **VK Windows**; modifiers bitmask `Shift=1,Ctrl=2,Alt=4,Meta=8`.
- MouseButton: `0=Left,1=Right,2=Middle,3=X1,4=X2`.

**ScreenInfo** `{width,height}` dikirim server saat resolusi berubah.

## 7. Detail implementasi kunci

- **Pixel format = BGRA** (offset 0=B,1=G,2=R,3=A). Renderer membaca begitu.
- **Renderer**: tiap cell = box-average 2 blok vertikal piksel → fg (atas) + bg (bawah) + `▀`.
  Diff per cell terhadap buffer sebelumnya; SGR 24-bit hanya saat warna berubah; cursor move per run.
  Baris terakhir = status line (`viewportRows = rows-1`). `Resize()` → clear + repaint penuh.
- **Peta mouse** (`MapCellToScreen`): col/row 1-based di-clamp; `x=(col-1)*W/cols`,
  `y=(2*row-1)*H/(2*rows)` (setara pusat 2 pixel vertikal), hasil di-clamp ke layar.
- **Parser input** menangani: printable ASCII→VK (tabel shift/symbol US), Ctrl+letter (0x01–0x1A),
  Enter/Tab/Backspace(0x7f & 0x08)/NUL=Ctrl+Space, CSI (`A-D/H/F/Z`, `~` 1–24 termasuk F1–F12,
  modifier `1;Nm`), SS3 (`OP`–`OS` F1–F4, `OH/OF` Home/End), mouse SGR `<b;x;y(M|m)` (+wheel 64/65,
  motion 32), bracketed paste `200~…201~`, Alt+char (`ESC`+byte), focus `CSI I/O` diabaikan.
  Byte ESC tergantung → **flush 50ms** → Escape/abaikan.
- **Injector**: sinkronisasi modifier (mouse→tekan yang kurang; key down→modifier dulu; key up→
  lepas tombol lalu **lepas semua modifier**); `releaseAll()` saat sesi tutup; teks →
  `KEYEVENTF_UNICODE`; mouse absolut di-normalisasi ke primary screen (`GetSystemMetrics(0/1)`).
- **GDI capturer**: Windows-only via `syscall.NewLazyDLL` (bukan `golang.org/x/sys/windows`).
  DC/bitmap dibuat sekali (`Start`), `StretchBlt` downscale ke `maxWidth`, **2 buffer piksel bergantian**.
  Non-Windows = stub返回 `ErrUnsupported`.
- **TLS**: stdlib `crypto/tls` (wraps SChannel di Windows).
- **Transport (bug fix, wajib dipertahankan)**: `tcpListener.acceptLoop` harus memanggil
  `go conn.readLoop()` SETELAH `connCb` mendaftarkan callback (dulu server tak pernah
  membaca socket → handshake selalu timeout). `tcpConn.OnClose` menyimpan **slice**
  callback (dulu saling menimpa → sesi tak pernah tertutup → koneksi berikutnya
  dianggap busy). Path busy server menulis `Error{busy}` lalu menutup via
  `time.AfterFunc` (bukan `Close()` langsung — close dengan data belum terbaca
  memicu RST dan payload busy hilang di jalan).
- **Handshake client (bug fix)**: `waitForInbox` menunggu lalu **pop satu pesan dalam
  satu call**; jangan return saat inbox terisi tanpa pop (dulu: spin tanpa batas),
  dan jangan `mu.Lock()` ganda (dulu: self-deadlock).
- **Input FFI**: manual syscall `user32.dll` `SendInput`, `INPUT` struct 28 bytes (compile-time size assertion belum, TODO).

## 8. Pekerjaan tersisa (urutan pengerjaan)

1. **Buat test** — `go test ./...` (port semua test TS yang sudah ada):
   - `internal/domain/protocol/codec_test.go`: roundtrip message, reassemble byte-by-byte, bad magic, unsupported version, transparent compression.
   - `internal/domain/protocol/messages_test.go`: roundtrip hello/welcome/ping/error/bye/screeninfo, reject invalid types/bad screen, reject non-object.
   - `internal/domain/protocol/frame_test.go`: roundtrip, reject bad pixel format, reject raw length mismatch, reject truncated.
   - `internal/domain/input/events_test.go`: roundtrip all event kinds, reject wrong length, reject unknown kind.
   - `internal/adapter/terminal/input_parser_test.go`: plain/uppercase/symbol, Ctrl chord, Enter/Tab/BS, CSI arrow+modifier, tilde, SS3, SGR mouse, Alt+char, MapCellToScreen (clamping).
   - `internal/adapter/transport/tcp_test.go`: parseAddress (valid, IPv6, no colon, bad port).
   - `internal/util/asyncqueue_test.go`: FIFO, End(), RemoveFirst.
   - `internal/service/session_test.go`: handshake ok, frame masuk, sendInput, token salah → auth, client kedua → busy, abort → shutdown.
   - `internal/adapter/cli/cli_test.go`: validation errors (config code 2), mapping flags.
2. **GDI + SendInput Windows**: implementasi aktual via syscall (saat ini stub/scaffold).
3. **GDI + SendInput compile-time size assertion**: `var _ [28]byte = [unsafe.Sizeof(winInput{})]byte{}`
4. **Docs**: `README.md` (instalasi, contoh perintah serve/connect/info, flags, catatan Windows, troubleshooting TTY).
5. **Verifikasi akhir**: `go vet ./...` → `go test ./...` → `go build ./cmd/ghostwire` → smoke test §9 →
   e2e viewer sungguhan di terminal TTY (buka 2 terminal: serve + connect, gerakkan mouse, ketik, `Ctrl+Q` untuk keluar).

## 9. Smoke test e2e (rencana)

```bash
go build -o ghostwire.exe ./cmd/ghostwire
./ghostwire.exe serve --token test123 --address 127.0.0.1:59010 --fps 5 --log-level debug  # terminal 1
./ghostwire.exe info 127.0.0.1:59010 --token test123                                       # → screen/fps/server, exit 0
./ghostwire.exe info 127.0.0.1:59010 --token wrong                                          # → "error: unauthorized", exit 3
```

## 9b. Changelog: GUI (web UI)

Ditambahkan adapter baru `internal/adapter/webui` dan subcommand `ghostwire gui`:

- `webui/server.go` — server HTTP lokal + endpoint `/api/connect/info`,
  `/api/connect/stream` (WebSocket), `/api/server/{start,stop,status}`,
  `/api/token/{generate,load,save}`. Frame dikirim sebagai teks JSON metadata +
  satu frame biner RGBA8; input browser diubah ke `input.InputEvent`.
- `webui/ws.go` — implementasi WebSocket minimal pakai stdlib (tanpa dependency
  tambahan, jadi tetap `CGO_ENABLED=0`).
- `webui/servecontrol.go` — `StartManagedServer` membungkus `ServerService`
  dengan context sendiri untuk start/stop dari UI.
- `webui/static/*` — halaman UI (connect form, canvas viewer, status, panel
  token, share screen).
- `cli.go` — `CliHandlers.Gui` + command `gui --listen`; `token.go` —
  `ResolveTokenForGui`.
- `main.go` — wiring handler GUI ke `webui.NewGuiServer`.

Perbaikan bug yang muncul saat integrasi (WAJIB dipertahankan):

- **`util.AsyncQueue.Next`** dulu hanya memeriksa `len(q.ch)` lalu menunggu
  `<-q.done`; kalau queue sedang kosong ia memblokir sampai End dan tidak pernah
  mengantar item yang di-push sesudahnya (ini membuat `ClientService.Events()`
  tidak pernah menyalurkan frame saat timing-nya pas). Sekarang `Next` menunggu
  push berikutnya via `select` pada `q.ch`/`q.done` (ada test regresi).
- **`Inject` (SendInput)** dulu `panic` bila `SendInput` gagal (mis. sesi
  non-interaktif), yang ikut menjatuhkan GUI/server. Sekarang best-effort
  (diabaikan), supaya satu input gagal tidak mematikan daemon.
- WebSocket: setelah `Hijack`, `r.Context()` ikut dibatalkan; sesi memakai
  `baseCtx` proses. Handler juga memantau `wsDone` agar sesi ditutup saat
  browser/WS terputus (mencegah sesi nyangkut → `busy`).

## 10. Catatan pitfalls

- Jangan pakai `fmt.Fprint(os.Stdout, ...)` selain dari renderer/logger di viewer (log = stderr).
- `Serve()` menunggu `ctx` cancelled — test harus `cancel()` + `await` atau test hang.
- Client busy membuang error `GhostwireError{Code:'protocol', Message:'busy: ...'}` — sesuaikan ekspektasi test.
- Frame identik dilewati server (`SamePixels`) — FakeCapturer harus mengubah piksel tiap `Grab()`.
- Keyboard shortcut viewer: **Ctrl+Q keluar** (Ctrl+Q TIDAK diteruskan ke remote); Ctrl+C remote
  diteruskan normal (raw mode mematikan ISIG).
- Info command sengaja tidak punya flag `--ping-*` (di-hardcode 5000/15000).
- Non-Windows: GDI capturer dan SendInput injector mengembalikan `ErrUnsupported`.
- `golang.org/x/sys/windows` TIDAK expose GDI/SendInput — harus manual `syscall.NewLazyDLL`.
