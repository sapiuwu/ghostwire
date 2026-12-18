# Ghostwire

Remote desktop CLI for Windows. It uses a custom protocol called **GWRD** over TCP,
with an ANSI half-block (`▀`) terminal renderer that lets you view and control a
Windows screen from any terminal.

## Screenshot

The browser-based Web UI (`ghostwire gui`): connecting to a remote session, viewing
and controlling the live screen, managing tokens, and sharing this machine's own screen.

![Ghostwire Web UI](public/web-ui.png)

## Features

- **Remote desktop via terminal** — view a Windows screen with a 24-bit color ANSI renderer
- **Full input injection** — keyboard, mouse, scroll, text (Unicode) via the Windows SendInput API
- **Custom protocol (GWRD)** — lightweight binary protocol, conceptually similar to RDP
- **TLS support** — encrypt connections via TLS (SChannel on Windows)
- **Frame compression** — `deflate` (zlib) or `delta` (dirty-rectangle)
- **Clipboard sync** — copy/paste between viewer and remote
- **File transfer** — `ghostwire put` sends files to the server
- **Multiple viewers** — more than one viewer at a time (`--allow-multiple`)
- **Monitor selection** — capture a specific monitor (`--monitor N`)
- **Session recording** — record captured frames to a `.gwr` file (`--record`)
- **Backpressure handling** — server pauses/resumes when a client can't keep up
- **Keepalive & timeout** — detect dead connections, automatic reconnect in the viewer
- **Auth rate limiting** — throttles repeated failed token attempts
- **Web UI optional** — `ghostwire gui` for a browser-based viewer (no cgo), with optional TLS
- **Single binary** — one executable, zero runtime dependencies

## Requirements

- Go 1.22+ (to build)
- Windows (GDI capture + SendInput — on non-Windows, only `connect`/`info` work)

## Build

```bash
go build -o ghostwire.exe ./cmd/ghostwire
# or cross-compile:
GOOS=windows GOARCH=amd64 go build -o ghostwire.exe ./cmd/ghostwire
```

## Quick Start

```bash
# Create an auth token (saved to ./ghostwire.token)
./ghostwire.exe token generate

# Terminal 1: share this machine's screen
./ghostwire.exe serve --address 0.0.0.0:5901

# Terminal 2: connect & control
./ghostwire.exe connect 127.0.0.1:5901

# Query info only (no viewer)
./ghostwire.exe info 127.0.0.1:5901
```

## Connecting to Another Computer / Device

The idea: the **server** shares its screen, and the **client** connects to it.
The auth token **must match** on both sides.

### 1. Prepare the token on the server machine

```bash
./ghostwire.exe token generate
# stdout = the token itself. Copy this value to the other device.
```

### 2. Run the server (on the machine whose screen you want to share)

```bash
# bind to all interfaces so it can be reached from another device
./ghostwire.exe serve --address 0.0.0.0:5901 --token <token>
```

### 3. Connect from the other device

```bash
# <server-IP> = IP of the server machine (see ipconfig on Windows)
./ghostwire.exe connect <server-IP>:5901 --token <token>
```

Find the server IP with `ipconfig` (Windows) or `ip addr` (Linux/macOS).

### Network scenarios

**LAN (same local network)**

```bash
# server
./ghostwire.exe serve --address 0.0.0.0:5901 --token secret

# client (from another device)
./ghostwire.exe connect 192.168.1.20:5901 --token secret
```

Allow the port in the firewall when the dialog appears (select the **Private**
network), or do it manually:

```powershell
New-NetFirewallRule -DisplayName "ghostwire serve" -Direction Inbound `
  -Protocol TCP -LocalPort 5901 -Action Allow -Profile Private
```

**Internet / remote — TLS or a tunnel is REQUIRED.**
Never expose a plaintext connection to the internet. Use TLS:

```bash
# server
./ghostwire.exe serve --address 0.0.0.0:5901 --token secret \
  --tls-cert cert.pem --tls-key key.pem

# client
./ghostwire.exe connect <server-IP>:5901 --token secret --tls
# self-signed certificate: add --insecure (or --ca-cert cert.pem)
```

Or, without opening a port to the public, use an SSH port-forward:

```bash
ssh -L 5901:127.0.0.1:5901 user@server
# then from the local machine:
./ghostwire.exe connect 127.0.0.1:5901 --token secret
```

**Via the Web UI (browser)**

```bash
# on the server machine (non-loopback requires --allow-remote + token)
./ghostwire.exe gui --listen 0.0.0.0:5900 --allow-remote --token <ui-token>
```

Then from the other device open `http://<server-IP>:5900`.

> **Security:** essentially anyone who can connect to the server can control that
> machine. Always use a token, and for non-local access always use TLS / an SSH
> tunnel and restrict the network to trusted hosts.

## Commands

### `ghostwire serve`

Serves this machine's screen to connected clients.

| Flag | Default | Description |
|---|---|---|
| `-a, --address` | `0.0.0.0:5901` | Listen address (host:port) |
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: token file) |
| `--token-file` | `ghostwire.token` | Path to token file (working directory) |
| `--fps` | `10` | Capture frame rate (1-60) |
| `--max-width` | `1600` | Max frame width in pixels (0 = native) |
| `--monitor` | `0` | Monitor index to capture (0 = primary) |
| `--compress` | `deflate` | Frame compression (`deflate`, `delta`, or `none`) |
| `--allow-multiple` | `false` | Allow more than one viewer at a time |
| `--clipboard` | `false` | Sync the clipboard with viewers |
| `--receive-dir` | - | Directory to receive files from viewers (disabled if empty) |
| `--record` | - | Record captured frames to a `.gwr` file |
| `--tls-cert` | - | TLS certificate path (PEM) |
| `--tls-key` | - | TLS private key path (PEM) |
| `--ping-interval` | `5000` | Keepalive ping interval (ms) |
| `--ping-timeout` | `15000` | Keepalive timeout (ms) |
| `--log-level` | `info` | Log verbosity (`debug`, `info`, `warn`, `error`) |

```bash
ghostwire serve --token secret123 --fps 15 --max-width 1280
ghostwire serve --token secret123 --tls-cert cert.pem --tls-key key.pem
ghostwire serve --token secret123 --compress delta --allow-multiple
ghostwire serve --token secret123 --clipboard --receive-dir ./incoming --record session.gwr
GHOSTWIRE_TOKEN=secret123 ghostwire serve
ghostwire serve                      # token taken from the token file
```

### `ghostwire connect <host:port>`

Connects to a server, displays the screen in the terminal, and controls the remote machine.

| Flag | Default | Description |
|---|---|---|
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: token file) |
| `--token-file` | `ghostwire.token` | Path to token file (working directory) |
| `-n, --name` | `ghostwire-cli` | Client name shown to the server |
| `--clipboard` | `false` | Sync the clipboard with the server |
| `--tls` | `false` | Use TLS for the connection |
| `--ca-cert` | - | Custom CA certificate (PEM) |
| `--insecure` | `false` | Skip server certificate verification |
| `--ping-interval` | `5000` | Keepalive ping interval (ms) |
| `--ping-timeout` | `15000` | Keepalive timeout (ms) |
| `--log-level` | `info` | Log verbosity |

**Keyboard shortcut (viewer):** `Ctrl+Q` exits the session. All other input is forwarded to the remote.

If the connection drops unexpectedly, the viewer reconnects automatically with exponential backoff.

### `ghostwire put <host:port> <local-file>`

Sends a file to a server that was started with `--receive-dir`. The file is stored
under the directory with its base name (sanitized, de-duplicated with a numeric suffix).

| Flag | Default | Description |
|---|---|---|
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: token file) |
| `--token-file` | `ghostwire.token` | Path to token file (working directory) |
| `-n, --name` | `ghostwire-put` | Client name shown to the server |
| `--remote-name` | _(local base name)_ | File name to store on the server |
| `--tls` | `false` | Use TLS for the connection |
| `--ca-cert` | - | Custom CA certificate (PEM) |
| `--insecure` | `false` | Skip server certificate verification |

```bash
ghostwire put 192.168.1.20:5901 ./report.pdf --token secret123
```

### `ghostwire info <host:port>`

Queries session info from the server without opening a viewer.

| Flag | Default | Description |
|---|---|---|
| `-t, --token` | _(required)_ | Auth token (env: `GHOSTWIRE_TOKEN`; fallback: token file) |
| `--token-file` | `ghostwire.token` | Path to token file (working directory) |
| `--tls` | `false` | Use TLS |
| `--ca-cert` | - | Custom CA certificate (PEM) |
| `--insecure` | `false` | Skip certificate verification |
| `--json` | `false` | Print raw JSON output |

Output:
```
address: 127.0.0.1:5901
screen:  1920x1080
fps:     10
server:  0.1.0
```

### `ghostwire gui`

Opens a **browser-based UI** (no cgo / no native GUI dependency) to view and
control a remote screen, share this screen, and manage tokens.

| Flag | Default | Description |
|---|---|---|
| `--listen` | `127.0.0.1:5900` | Web UI listen address (host:port) |
| `-t, --token` | _(empty)_ | UI access token (env: `GHOSTWIRE_TOKEN`; fallback: token file) |
| `--token-file` | `ghostwire.token` | Path to UI token file (working directory) |
| `--allow-remote` | `false` | Allow binding a non-loopback address (risky) |
| `--tls-cert` | - | TLS certificate path (PEM) for the web UI |
| `--tls-key` | - | TLS private key path (PEM) for the web UI |
| `--log-level` | `info` | Log verbosity |

```bash
# local only (loopback, works even without a token)
ghostwire gui
# open http://127.0.0.1:5900

# access from another device on the LAN (non-loopback requires --allow-remote + token)
ghostwire gui --listen 0.0.0.0:5900 --allow-remote --token <ui-token>
```

Use `--listen 0.0.0.0:0` for a random port; the actual address is printed to stderr.

**UI security notes:**

- Loopback (`127.0.0.1`) works even without a token; a **non-loopback** bind
  **requires** `--allow-remote` **and** a token.
- When a token is set, the browser shows an Unlock page; the server creates a
  session cookie (`HttpOnly`, `SameSite=Strict`, 24 hours). All `/api/*` endpoints
  are behind auth.
- Connection config (including the remote token) is sent as the **first WebSocket
  message**, not a query string, so it is not recorded in proxy/history logs.
- Serve the UI over TLS with `--tls-cert`/`--tls-key`; for internet access you can
  also put it behind a reverse proxy (Nginx/Caddy) or use an SSH tunnel.

On the web page you can: **Connect** (viewer in a `<canvas>`), **Info**, **Token**
(Generate/Load/Save/Copy), **Files** (upload to the server, send/read the clipboard,
when the server enables `--receive-dir`/`--clipboard`), and **Share this screen**
(start/stop the GDI server).

### `ghostwire token generate`

Creates a new auth token (32 random bytes from `crypto/rand`, base64url) and saves
it to the token file.

| Flag | Default | Description |
|---|---|---|
| `--path` | `ghostwire.token` | Path to token file (working directory) |
| `--force` | `false` | Overwrite an existing token file |

```bash
# stdout (the token itself, safe to pipe)
xQ7pLmV2aB9cD4fG1hJ8kN3sT6uW0yZ5rC2eI4oP7aS
# stderr (file location info)
token: saved to ghostwire.token
```

## Token

`serve`, `connect`, `info`, and `gui` resolve the token in this order:

1. `--token` flag
2. `GHOSTWIRE_TOKEN` env var
3. Token file (`--token-file`, default `ghostwire.token` in the working directory)

For another device: copy the token from `generate` and use it via `--token` or
`GHOSTWIRE_TOKEN` on that device.

## Environment Variables

| Variable | Description |
|---|---|
| `GHOSTWIRE_TOKEN` | Default auth token (fallback for `--token`) |

## Exit Codes

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | General error |
| 2 | Config error (invalid flags) |
| 3 | Auth error (unauthorized) |
| 4 | Timeout error |
| 5 | Busy (another viewer connected) |

## Architecture

Ghostwire uses a **hexagonal architecture** (ports & adapters):

```
domain ← ports ← services ← adapters ← main.go (composition root)
```

- **Domain** — pure business logic, zero dependencies
- **Ports** — interfaces that define the contracts
- **Services** — business logic using the ports
- **Adapters** — port implementations (terminal, TCP, GDI, SendInput, web UI)
- **main.go** — composition root

Primary adapters (CLI, terminal) must not be imported by core/services.

<details>
<summary>Directory structure</summary>

```
cmd/ghostwire/main.go                  # Composition root
internal/
  domain/
    errors.go                          # GhostwireError + ErrorCode
    protocol/                          # GWRD constants, codec, messages, frame
    input/events.go                    # Key/Modifier/MouseButton + 20-byte codec
    screen/frame.go                    # ScreenFrame, scaling, pixel comparison
  port/                                # server, viewer, transport, capture, inject, compress, logger
  service/
    server.go                          # ServerService (handshake, capture loop, keepalive)
    client.go                          # ClientService (connect, inbox pump, session)
  util/asyncqueue.go                   # AsyncQueue (generic, channel-based)
  adapter/
    cli/                               # Cobra CLI (serve/connect/info/token/gui)
    webui/                             # Web UI: HTTP + WebSocket bridge
    terminal/                          # Input parser, ANSI renderer, viewer driver
    transport/tcp.go                   # TCP + TLS transport
    capture/                           # GDI capturer (Windows) + non-Windows stub
    inject/                            # SendInput (Windows) + non-Windows stub
    compress/                          # deflate + null compressor
    logging/console.go                 # stderr logger
```

</details>

## Protocol (GWRD)

Custom binary protocol over TCP.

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
| Clipboard | 10 | Both | JSON: `{text}` |
| File | 11 | Client → Server | JSON: `{op, id, name?, size?, index?, total?, data?, error?}` |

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
21      1     Encoding (0 = Raw, 1 = Deflate, 2 = Delta)
22      4     Raw length (must = width × height × 4)
26      6     Reserved
```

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
  |--- Hello {token} ----------->|
  |                               | verify token (SHA-256 + timingSafeEqual)
  |<-- Welcome {screen,fps} -----|
  |<-- Frame {meta + pixels} ----|  (repeating)
  |--- Input {event} ----------->|  (repeating)
  |<-- Ping / Pong ------------->|  (every 5s)
  |--- Bye {reason} ------------>|  (on Ctrl+Q / shutdown)
```

### Limits

| Parameter | Value |
|---|---|
| Max payload size | 32 MB |
| Max frame raw size | 64 MB |
| Handshake timeout | 10 seconds |
| Default ping interval | 5 seconds |
| Default ping timeout | 15 seconds |

## Security

- Token is hashed with SHA-256 and compared using `crypto/subtle.ConstantTimeCompare` (timing-safe)
- Token is generated from `crypto/rand` (32 bytes), not a guessable PRNG
- Token file is written with `0600` permissions
- TLS is optional; self-signed certificates supported via `--insecure`
- Failed auth attempts are rate limited (10 per minute per server), limiting brute force
- Token is never logged

## Testing

```bash
go vet ./...
go test ./...
```

## Platform Support

| Platform | Status |
|---|---|
| Windows (amd64) | Full support (GDI capture + SendInput) |
| Linux | Partial (connect/info work, capture/inject unsupported) |
| macOS | Partial (connect/info work, capture/inject unsupported) |

## Dependencies

| Package | Purpose |
|---|---|
| `github.com/spf13/cobra` | CLI framework |
| `golang.org/x/term` | Terminal raw mode, TTY detection |
| `golang.org/x/sys` | Windows system calls |

## License

MIT
