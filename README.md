# Ghostwire

Remote desktop CLI untuk Windows. Menggunakan protokol custom bernama **GWRD** over TCP, dengan renderer terminal ANSI half-block (`▀`) yang memungkinkan Anda melihat dan mengontrol layar Windows dari terminal mana pun.

## Features

- **Remote desktop via terminal** — Lihat layar Windows dalam terminal dengan renderer ANSI 24-bit color
- **Full input injection** — Keyboard, mouse, scroll, text input (Unicode) melalui Windows SendInput API
- **Custom protocol (GWRD)** — Binary protocol ringan, kompatibel dengan RDP tapi lebih sederhana
- **TLS support** — Enkripsi koneksi via TLS (SChannel di Windows)
- **Deflate compression** — Frame kompresi real-time dengan `compress/flate` level 1
- **Backpressure handling** — Server pause/resume jika client tidak bisa mengikuti
- **Keepalive & timeout** — Deteksi koneksi mati, reconnect otomatis
- **Single binary** — Satu executable, zero runtime dependencies

## Quick Start

```bash
# Build
go build -o ghostwire.exe ./cmd/ghostwire

# Generate auth token (disimpan di ./ghostwire.token, direktori kerja)
./ghostwire.exe token generate

# Terminal 1: Start server (share layar) — token dibaca dari file token
./ghostwire.exe serve --address 0.0.0.0:5901

# Terminal 2: Connect (lihat & kontrol) — file token juga dibaca di mesin ini
./ghostwire.exe connect 127.0.0.1:5901

# Terminal 2: Query info saja (tanpa viewer)
./ghostwire.exe info 127.0.0.1:5901

# Token juga bisa di-override secara explicit (mis. dari device lain)
./ghostwire.exe serve --token mysecret
./ghostwire.exe connect 127.0.0.1:5901 --token mysecret
```

## Commands

### `ghostwire serve`

Menyajikan layar mesin ini ke client yang terhubung.

```bash
ghostwire serve [flags]
```

| Flag | Default | Deskripsi |
|---|---|---|
| `-a, --address` | `0.0.0.0:5901` | Listen address (host:port) |
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: file token) |
| `--token-file` | `ghostwire.token` | Path file token (direktori kerja) |
| `--fps` | `10` | Capture frame rate (1-60) |
| `--max-width` | `1600` | Max frame width dalam pixels (0 = native) |
| `--compress` | `deflate` | Frame compression (`deflate` atau `none`) |
| `--tls-cert` | - | TLS certificate path (PEM) |
| `--tls-key` | - | TLS private key path (PEM) |
| `--ping-interval` | `5000` | Keepalive ping interval (ms) |
| `--ping-timeout` | `15000` | Keepalive timeout (ms) |
| `--log-level` | `info` | Log verbosity (`debug`, `info`, `warn`, `error`) |

**Contoh:**
```bash
ghostwire serve --token secret123 --fps 15 --max-width 1280
ghostwire serve --token secret123 --tls-cert cert.pem --tls-key key.pem
GHOSTWIRE_TOKEN=secret123 ghostwire serve
ghostwire serve                      # token diambil dari file token
```

### `ghostwire connect <host:port>`

Terhubung ke server ghostwire, menampilkan layar di terminal, dan mengontrol remote machine.

```bash
ghostwire connect <host:port> [flags]
```

| Flag | Default | Deskripsi |
|---|---|---|
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: file token) |
| `--token-file` | `ghostwire.token` | Path file token (direktori kerja) |
| `-n, --name` | `ghostwire-cli` | Client name yang ditampilkan ke server |
| `--tls` | `false` | Gunakan TLS untuk koneksi |
| `--ca-cert` | - | Custom CA certificate (PEM) |
| `--insecure` | `false` | Skip server certificate verification |
| `--ping-interval` | `5000` | Keepalive ping interval (ms) |
| `--ping-timeout` | `15000` | Keepalive timeout (ms) |
| `--log-level` | `info` | Log verbosity |

**Keyboard shortcuts (viewer):**
- `Ctrl+Q` — Keluar dari session
- Semua input lainnya diteruskan ke remote machine

### `ghostwire info <host:port>`

Query session info dari server tanpa membuka viewer.

```bash
ghostwire info <host:port> [flags]
```

| Flag | Default | Deskripsi |
|---|---|---|
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: file token) |
| `--token-file` | `ghostwire.token` | Path file token (direktori kerja) |
| `--tls` | `false` | Gunakan TLS |
| `--ca-cert` | - | Custom CA certificate (PEM) |
| `--insecure` | `false` | Skip certificate verification |
| `--json` | `false` | Print raw JSON output |

**Output:**
```
address: 127.0.0.1:5901
screen:  1920x1080
fps:     10
server:  0.1.0
```

### `ghostwire gui`

Membuka **UI berbasis browser** (tanpa cgo / tanpa dependency GUI native) untuk
melihat & mengontrol layar remote, me-share layar ini, dan mengelola token —
semuanya lewat satu halaman web yang disajikan lokal.

```bash
ghostwire gui [flags]
```

| Flag | Default | Deskripsi |
|---|---|---|
| `--listen` | `127.0.0.1:5900` | Alamat listen web UI (host:port) |
| `-t, --token` | _(kosong)_ | Token akses UI (env: `GHOSTWIRE_TOKEN`; fallback: file token) |
| `--token-file` | `ghostwire.token` | Path file token UI (direktori kerja) |
| `--allow-remote` | `false` | Izinkan bind alamat non-loopback (berisiko) |
| `--log-level` | `info` | Log verbosity |

**Alur singkat:**

```bash
ghostwire gui --listen 127.0.0.1:5900
# lalu buka http://127.0.0.1:5900 di browser
```

#### Autentikasi UI

GUI memegang kendali input dan token, jadi ada lapisan akses:

- **Loopback (`127.0.0.1`/`localhost`)** — tanpa token pun jalan (hanya bisa diakses
  dari mesin itu sendiri).
- **Non-loopback** — **wajib** `--allow-remote` **dan** `--token`/`GHOSTWIRE_TOKEN`/
  `--token-file`. Tanpa keduanya, `gui` menolak start.
- Saat token di-set, browser menampilkan layar **Unlock**; masukkan token (atau buka
  URL bertoken yang dicetak saat start: `http://host:port/?token=...`). Server membuat
  cookie sesi (`HttpOnly`, `SameSite=Strict`, 24 jam). Semua endpoint `/api/*` di
  belakang autentikasi.
- **Anti-CSRF / cross-site hijack** — endpoint memvalidasi header `Host` (harus
  localhost/IP), dan WebSocket menolak `Origin` yang berbeda dari host (403/400).
- **Token tidak lewat URL/query** — config koneksi (termasuk token remote) dikirim
  sebagai **pesan WebSocket pertama** (`{"type":"config","config":{...}}`), bukan di
  query string, agar tidak tercatat di log proxy/history.

```bash
# aman untuk SATU koneksi lokal saja
ghostwire gui

# akses LAN dengan token (wajib)
ghostwire gui --listen 0.0.0.0:5900 --allow-remote --token $(printf '%s' "$MYTOKEN")
# atau pakai token file: ghostwire gui --listen 0.0.0.0:5900 --allow-remote
```

#### Cara mengakses GUI

Default `--listen 127.0.0.1:5900` hanya bisa diakses **dari mesin itu sendiri**
(loopback). Pilih skenario sesuai kebutuhan:

**1. Dari mesin yang sama (lokal, aman):**

```bash
ghostwire gui
# buka http://127.0.0.1:5900
```

**2. Dari perangkat lain di jaringan (LAN):**

```bash
# bind ke semua interface + token (keduanya wajib untuk non-loopback)
ghostwire gui --listen 0.0.0.0:5900 --allow-remote --token <ui-token>
```

Lalu dari perangkat lain buka `http://<IP-mesin-server>:5900`, mis.
`http://192.168.1.20:5900`. Cari IP dengan `ipconfig` (Windows) atau `ip addr`.

- Windows akan menampilkan dialog **Firewall** saat pertama listen; izinkan
  akses untuk jaringan **Private** saja. Atau buka port secara manual:

  ```powershell
  New-NetFirewallRule -DisplayName "ghostwire gui" -Direction Inbound `
    -Protocol TCP -LocalPort 5900 -Action Allow -Profile Private
  ```

**3. Hanya untuk satu interface / IP tertentu:**

```bash
ghostwire gui --listen 192.168.1.20:5900 --allow-remote --token <ui-token>
```

Gunakan `ghostwire gui --listen 0.0.0.0:0` untuk memilih port acak; alamat
aktual dicetak ke stderr saat start (`gui: serving at http://...`).

**4. Remote / internet — WAJIB lewat TLS.** UI ini tidak punya TLS bawaan, jadi
jangan ekspos HTTP polos ke internet. Tempatkan di belakang reverse proxy
(Nginx/Caddy) yang menangani TLS, atau gunakan tunnel/SSH port-forward:

```bash
# tunnel aman tanpa membuka port ke publik
ssh -L 5900:127.0.0.1:5900 user@server
# lalu buka http://127.0.0.1:5900 di mesin lokal
```

> **Keamanan:** halaman GUI dapat mengontrol input mesin remote dan memegang
> token. Siapa pun yang bisa membuka UI ini pada dasarnya bisa mengendalikan
> server. Untuk akses non-lokal, selalu gunakan TLS + autentikasi (reverse proxy
> basic-auth / SSH tunnel) dan batasi `--listen` ke IP/jaringan tepercaya.

Di halaman web Anda bisa:

- **Connect** — isi `address`, `token` (atau kosongkan untuk memakai token file),
  opsi TLS/insecure, lalu tekan **Connect**; layar remote dirender di `<canvas>`
  dan input keyboard/mouse diteruskan ke mesin remote.
- **Info** — query `screen`/`fps`/`server version` tanpa membuka viewer.
- **Token** — `Generate` / `Load` / `Save` / `Copy` token (memakai helper token
  yang sama dengan CLI).
- **Share this screen** — mulai/stop server GDI dari UI (fps, max-width,
  compression) plus statistik real-time.

**Cara kerja (singkat):** UI adalah adapter baru `internal/adapter/webui`. Perintah
`gui` menjalankan server HTTP lokal; endpoint `/api/connect/stream` melakukan
WebSocket handshake lalu memakai `ClientService` yang sama dengan CLI. Frame
dikirim sebagai pesan JSON kecil (metadata) diikuti satu frame biner RGBA8;
input dari browser dikirim sebagai pesan JSON dan diubah menjadi `InputEvent`
yang sama dengan terminal viewer. Mode share layar memakai `ServerService` +
GDI capturer yang sama.

> Catatan: `gui` tidak memerlukan cgo, sehingga bisa di-build dengan
> `CGO_ENABLED=0` di semua platform (capture/inject tetap hanya berfungsi penuh
> di Windows).

### `ghostwire token generate`

Membuat token auth baru (32 byte acak dari `crypto/rand`, encoding base64url) dan
menyimpannya ke file token. `serve`, `connect`, dan `info` membaca file ini secara
otomatis bila `--token` / `GHOSTWIRE_TOKEN` tidak di-set.

```bash
ghostwire token generate [flags]
```

| Flag | Default | Deskripsi |
|---|---|---|
| `--path` | `ghostwire.token` | Path file token (direktori kerja) |
| `--force` | `false` | Timpa file token yang sudah ada |

**Output:**
```
# stdout (token-nya sendiri, aman di-pipe)
xQ7pLmV2aB9cD4fG1hJ8kN3sT6uW0yZ5rC2eI4oP7aS

# stderr (info lokasi file)
token: saved to ghostwire.token
```

**Urutan sumber token** (berlaku untuk `serve` / `connect` / `info`):

1. Flag `--token`
2. Env `GHOSTWIRE_TOKEN`
3. File token (`--token-file`, default `ghostwire.token` di direktori kerja)

Untuk **device lain**: salin token hasil `generate` (stdout) lalu gunakan lewat
`--token` atau `GHOSTWIRE_TOKEN` pada perangkat tersebut.

## Architecture

Ghostwire menggunakan **hexagonal architecture** (ports & adapters). Dependency flow:

```
domain ← ports ← services ← adapters ← main.go
```

### Directory Structure

```
cmd/ghostwire/main.go                  # Composition root
internal/
  domain/
    errors.go                          # GhostwireError + ErrorCode
    protocol/
      constants.go                     # GWRD protocol constants
      codec.go                         # MessageEncoder/Decoder (fragment-safe)
      messages.go                      # JSON control messages
      frame.go                         # FrameMeta 32-byte encode/decode
    input/events.go                    # Key/Modifier/MouseButton + 20-byte codec
    screen/frame.go                    # ScreenFrame, scaling, pixel comparison
  port/
    server.go                          # ServerPort interface
    viewer.go                          # ViewerPort, SessionPort interfaces
    transport.go                       # Conn, Listener, TransportPort
    capture.go                         # ScreenCapturerPort
    inject.go                          # InputInjectorPort
    compress.go                        # CompressorPort
    logger.go                          # Logger interface
  service/
    server.go                          # ServerService (handshake, capture loop, keepalive)
    client.go                          # ClientService (connect, inbox pump, session)
  util/asyncqueue.go                   # AsyncQueue (generic, channel-based)
  adapter/
    cli/cli.go                         # Cobra CLI (serve/connect/info/token/gui)
    cli/token.go                       # generate/baca file token (sumber auth)
    webui/
      server.go                        # web UI: HTTP + WebSocket bridge (frame/input)
      ws.go                            # minimal WebSocket server (stdlib)
      servecontrol.go                  # start/stop ServerService dari web UI
      static/index.html                # halaman UI (form, viewer, token, share)
    terminal/
      input_parser.go                  # Terminal input parser (CSI, SS3, SGR mouse, etc.)
      ansi_renderer.go                 # Diff-based ANSI renderer
      viewer.go                        # Terminal viewer driver (raw mode, resize)
    transport/tcp.go                   # TCP + TLS transport
    capture/
      gdi.go                           # GDI capturer (Windows, syscall)
      gdi_other.go                     # Non-Windows stub
    inject/
      sendinput_windows.go             # SendInput (Windows, syscall)
      sendinput_other.go               # Non-Windows stub
    compress/
      deflate.go                       # compress/flate wrapper
      null.go                          # No-op compressor
    logging/console.go                 # stderr logger
```

### Hexagonal Architecture Rules

- **Domain** — Pure business logic, zero dependencies
- **Ports** — Interfaces that define contracts
- **Services** — Business logic using ports
- **Adapters** — Implementations of ports (terminal, TCP, GDI, SendInput)
- **main.go** — Composition root, wires everything together

Primary adapters (CLI, terminal) must NOT be imported by core/services.

## Protocol (GWRD)

Ghostwire uses a custom binary protocol called GWRD over TCP.

### Message Format

Every message starts with a **12-byte header** (big-endian):

```
Offset  Size  Field
0       4     Magic (0x47575244 = "GWRD")
4       1     Version (1)
5       1     MessageKind
6       2     Flags (bit 0 = Deflate)
8       4     Payload length
12      N     Payload
```

### Message Kinds

| Kind | Value | Direction | Payload |
|---|---|---|---|
| Hello | 1 | Client → Server | JSON: `{protocolVersion, clientName, token}` |
| Welcome | 2 | Server → Client | JSON: `{ok, reason?, serverVersion?, screen?, fps?}` |
| Frame | 3 | Server → Client | FrameMeta (32B) + pixel data |
| Input | 4 | Client → Server | InputEvent (20B) |
| Ping | 5 | Both | JSON: `{t}` |
| Pong | 6 | Both | JSON: `{t}` |
| Error | 7 | Both | JSON: `{code, message}` |
| Bye | 8 | Both | JSON: `{reason}` |
| ScreenInfo | 9 | Server → Client | JSON: `{width, height}` |

### Frame Format

Frame payload = **FrameMeta 32 bytes** + compressed/raw pixel data:

```
Offset  Size  Field
0       4     Sequence number
4       8     Timestamp (ms)
12      2     X
14      2     Y
16      2     Width
18      2     Height
20      1     Pixel format (0 = BGRA8)
21      1     Encoding (0 = Raw, 1 = Deflate)
22      4     Raw length (must = width × height × 4)
26      6     Reserved
```

Pixel format is **BGRA** (Blue, Green, Red, Alpha — 4 bytes per pixel).

### Input Event Format

Input event = **20 bytes** (little-endian):

```
Offset  Size  Field
0       1     Kind (1=Key, 2=MouseMove, 3=MouseButton, 4=Wheel, 5=Text)
1       1     Flags (bit 0 = key/button down)
2       2     Modifiers (bitmask: Shift=1, Ctrl=2, Alt=4, Meta=8)
4       2     Code (VK code for Key, button index for Mouse)
6       2     Reserved
8       4     X (signed, for mouse events)
12      4     Y (signed, for mouse events)
16      2     DeltaY (signed, for wheel events)
18      2     Reserved
```

### Connection Flow

```
Client                          Server
  |                               |
  |--- Hello {token} ----------->|
  |                               | verify token (SHA-256 + timingSafeEqual)
  |<-- Welcome {screen,fps} -----|
  |                               |
  |<-- Frame {meta + pixels} ----|  (repeating)
  |--- Input {event} ----------->|  (repeating)
  |                               |
  |<-- Ping {t} -----------------|  (every 5s)
  |--- Pong {t} ---------------->|  (every 5s)
  |                               |
  |--- Bye {reason} ------------>|  (on Ctrl+Q)
  |<-- Bye {reason} -------------|  (on shutdown)
```

### Limits

| Parameter | Value |
|---|---|
| Max payload size | 32 MB |
| Max frame raw size | 64 MB |
| Handshake timeout | 10 seconds |
| Default ping interval | 5 seconds |
| Default ping timeout | 15 seconds |

## Build

### Requirements

- Go 1.22+
- Windows (for GDI capture + SendInput — non-Windows returns `unsupported`)

### Build

```bash
go build -o ghostwire.exe ./cmd/ghostwire
```

### Cross-compile for Windows

```bash
GOOS=windows GOARCH=amd64 go build -o ghostwire.exe ./cmd/ghostwire
```

### Test

```bash
go vet ./...
go test ./...
```

### Run (development)

```bash
go run ./cmd/ghostwire serve --token test
go run ./cmd/ghostwire connect 127.0.0.1:5901 --token test
```

## Environment Variables

| Variable | Description |
|---|---|
| `GHOSTWIRE_TOKEN` | Default auth token (fallback untuk `--token`) |

Selain env var, file token default `ghostwire.token` (direktori tempat aplikasi
dijalankan) juga dibaca sebagai fallback terakhir oleh `serve` / `connect` / `info`.
Lokasi bisa diganti dengan flag `--token-file` atau saat generate dengan `--path`.

## Exit Codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | General error |
| 2 | Config error (invalid flags) |
| 3 | Auth error (unauthorized) |
| 4 | Timeout error |
| 5 | Busy (another viewer connected) |

## Dependencies

| Package | Purpose |
|---|---|
| `github.com/spf13/cobra` | CLI framework |
| `golang.org/x/term` | Terminal raw mode, TTY detection |
| `golang.org/x/sys` | Windows system calls |

Stdlib only (no external deps):
- `compress/flate` — Deflate compression
- `crypto/sha256` — Token hashing
- `crypto/subtle` — Timing-safe comparison
- `crypto/tls` — TLS support
- `encoding/binary` — Binary protocol encoding
- `encoding/json` — Control message serialization
- `syscall` + `unsafe` — Windows FFI (GDI, SendInput)

## Security

- Token di-hash dengan SHA-256 sebelum dibandingkan
- Perbandingan token menggunakan `crypto/subtle.ConstantTimeCompare` (timing-safe)
- Token dibuat dari `crypto/rand` (32 byte), bukan PRNG yang bisa ditebak
- File token ditulis dengan permission `0600` (induk `--path` dibuat `0700` bila bersarang)
- TLS opsional, bisa self-signed dengan `--insecure`
- Token tidak pernah di-log

## Platform Support

| Platform | Status |
|---|---|
| Windows (amd64) | Full support (GDI capture + SendInput) |
| Linux | Partial (connect/info work, capture/inject unsupported) |
| macOS | Partial (connect/info work, capture/inject unsupported) |

## License

MIT
