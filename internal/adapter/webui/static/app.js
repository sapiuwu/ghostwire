const $ = (id) => document.getElementById(id);

const state = {
  ws: null,
  connected: false,
  connecting: false,
  screenW: 0,
  screenH: 0,
  mods: 0,
  buttons: 0,
};

const canvas = $("screen");
const ctx = canvas.getContext("2d");
const placeholder = $("placeholder");

let connectTimer = null;

function setStatus(text, cls) {
  const pill = $("statusPill");
  pill.textContent = text;
  pill.className = "status-pill" + (cls ? " " + cls : "");
}

function setMsg(id, text, isError) {
  const el = $(id);
  el.textContent = text || "";
  el.className = "msg" + (isError ? " error" : "");
}

function connectConfig() {
  return {
    address: $("address").value.trim(),
    token: $("token").value,
    tokenFile: $("tokenFile").value.trim(),
    clientName: $("clientName").value.trim(),
    tls: $("tls").checked,
    insecure: $("insecure").checked,
    clipboard: $("clipboard").checked,
  };
}

function refreshButtons() {
  $("btnConnect").disabled = state.connected || state.connecting;
  $("btnDisconnect").disabled = !state.connected && !state.connecting;
}

function disconnect() {
  if (state.ws) {
    try { state.ws.close(); } catch (e) {}
    state.ws = null;
  }
  state.connected = false;
  state.connecting = false;
  if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
  canvas.classList.remove("active");
  placeholder.classList.remove("hidden");
  placeholder.textContent = "Not connected";
  $("stageTitle").textContent = "no session";
  $("stageStats").textContent = "";
  setStatus("idle", "");
  refreshButtons();
}

function connect() {
  if (state.connected || state.connecting) return;
  const cfg = connectConfig();
  if (!cfg.address) {
    setMsg("connectMsg", "address is required", true);
    return;
  }
  state.connecting = true;
  setMsg("connectMsg", "connecting...", false);
  setStatus("connecting", "");
  refreshButtons();

  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  const url = `${proto}//${location.host}/api/connect/stream`;
  const ws = new WebSocket(url);
  ws.binaryType = "arraybuffer";
  state.ws = ws;

  let pendingFrame = null;
  let sawFrame = false;
  let errorShown = false;

  if (connectTimer) clearTimeout(connectTimer);
  connectTimer = setTimeout(() => {
    if (state.connecting) {
      errorShown = true;
      setMsg("connectMsg",
        "connection timed out: no response from " + cfg.address +
        " (is ghostwire serve running there?)", true);
      setStatus("error", "error");
      disconnect();
    }
  }, 12000);

  ws.onopen = () => {
    ws.send(JSON.stringify({ type: "config", config: cfg }));
    state.connected = true;
    refreshButtons();
    placeholder.textContent = "Waiting for first frame...";
  };

  ws.onmessage = (evt) => {
    if (typeof evt.data === "string") {
      handleControl(JSON.parse(evt.data));
      return;
    }
    const buf = new Uint8Array(evt.data);
    if (!pendingFrame) return;
    sawFrame = true;
    if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
    state.connecting = false;
    drawFrame(pendingFrame, buf);
    pendingFrame = null;
  };

  function handleControl(msg) {
    if (msg.type === "frame") {
      pendingFrame = msg;
    } else if (msg.type === "screen") {
      state.screenW = msg.width;
      state.screenH = msg.height;
    } else if (msg.type === "clipboard") {
      $("clipText").value = msg.text || "";
      setMsg("fileMsg", "clipboard updated from remote", false);
    } else if (msg.type === "file") {
      setMsg("fileMsg", "file " + msg.op + ": " + (msg.name || msg.id || ""), false);
    } else if (msg.type === "error") {
      errorShown = true;
      setMsg("connectMsg", msg.message || "error", true);
      setStatus("error", "error");
      disconnect();
    } else if (msg.type === "bye") {
      setMsg("connectMsg", "session closed: " + (msg.reason || ""), false);
      setStatus("closed", "");
      disconnect();
    }
  }

  ws.onerror = () => {
    errorShown = true;
    setMsg("connectMsg", "websocket error", true);
    setStatus("error", "error");
  };

  ws.onclose = () => {
    if (connectTimer) { clearTimeout(connectTimer); connectTimer = null; }
    if (state.connected && !sawFrame) {
      setMsg("connectMsg", "connection closed before any frame arrived", false);
    } else if (state.connected && !errorShown) {
      setMsg("connectMsg", "connection closed", false);
    }
    state.connected = false;
    state.connecting = false;
    canvas.classList.remove("active");
    placeholder.classList.remove("hidden");
    placeholder.textContent = "Not connected";
    setStatus("idle", "");
    refreshButtons();
  };
}

function drawFrame(meta, rgba) {
  const w = meta.width;
  const h = meta.height;
  if (canvas.width !== w || canvas.height !== h) {
    canvas.width = w;
    canvas.height = h;
  }
  state.screenW = w;
  state.screenH = h;
  const img = new ImageData(new Uint8ClampedArray(rgba.buffer, rgba.byteOffset, rgba.byteLength), w, h);
  ctx.putImageData(img, 0, 0);
  canvas.classList.add("active");
  placeholder.classList.add("hidden");
  $("stageTitle").textContent = `${w}x${h}`;
  const parts = [];
  if (meta.fps) parts.push(`${meta.fps} fps`);
  if (meta.rttMs) parts.push(`rtt ${meta.rttMs}ms`);
  if (meta.dropped) parts.push(`drop ${meta.dropped}`);
  $("stageStats").textContent = parts.join(" | ");
}

function sendInput(obj) {
  if (state.ws && state.ws.readyState === WebSocket.OPEN) {
    state.ws.send(JSON.stringify(obj));
  }
}

function screenPoint(evt) {
  const rect = canvas.getBoundingClientRect();
  const x = (evt.clientX - rect.left) * (canvas.width / rect.width);
  const y = (evt.clientY - rect.top) * (canvas.height / rect.height);
  return { x: Math.max(0, Math.min(canvas.width - 1, x)), y: Math.max(0, Math.min(canvas.height - 1, y)) };
}

function modsFromEvent(evt) {
  let m = 0;
  if (evt.shiftKey) m |= 1;
  if (evt.ctrlKey) m |= 2;
  if (evt.altKey) m |= 4;
  if (evt.metaKey) m |= 8;
  return m;
}

const keyMap = {
  Backspace: 0x08, Tab: 0x09, Enter: 0x0d, Escape: 0x1b, " ": 0x20,
  ArrowLeft: 0x25, ArrowUp: 0x26, ArrowRight: 0x27, ArrowDown: 0x28,
  Delete: 0x2e, Insert: 0x2d, Home: 0x24, End: 0x23,
  PageUp: 0x21, PageDown: 0x22, CapsLock: 0x14,
};

function mapKey(evt) {
  if (keyMap[evt.key] !== undefined) return keyMap[evt.key];
  if (/^F([1-9]|1[0-2])$/.test(evt.key)) return 0x70 + (parseInt(evt.key.slice(1), 10) - 1);
  if (evt.key.length === 1) {
    const ch = evt.key;
    const code = ch.toUpperCase().charCodeAt(0);
    if (code >= 0x41 && code <= 0x5a) return code;
    if (code >= 0x30 && code <= 0x39) return code;
    const sym = { "-":0xbd,"=":0xbb,"[":0xdb,"]":0xdd,"\\":0xdc,";":0xba,"'":0xde,",":0xbc,".":0xbe,"/":0xbf,"`":0xc0 };
    if (sym[ch] !== undefined) return sym[ch];
    const shifted = { "!":0x31,"@":0x32,"#":0x33,"$":0x34,"%":0x35,"^":0x36,"&":0x37,"*":0x38,"(":0x39,")":0x30,"_":0xbd,"+":0xbb,"{":0xdb,"}":0xdd,"|":0xdc,":":0xba,"\"":0xde,"<":0xbc,">":0xbe,"?":0xbf,"~":0xc0 };
    if (shifted[ch] !== undefined) return shifted[ch];
  }
  return null;
}

canvas.addEventListener("mousemove", (evt) => {
  const p = screenPoint(evt);
  sendInput({ type: "input", kind: "mouseMove", x: p.x, y: p.y, modifiers: modsFromEvent(evt) });
});
canvas.addEventListener("mousedown", (evt) => {
  const p = screenPoint(evt);
  evt.preventDefault();
  let button = 0;
  if (evt.button === 2) button = 1;
  else if (evt.button === 1) button = 2;
  sendInput({ type: "input", kind: "mouseButton", button, down: true, x: p.x, y: p.y, modifiers: modsFromEvent(evt) });
});
canvas.addEventListener("mouseup", (evt) => {
  const p = screenPoint(evt);
  let button = 0;
  if (evt.button === 2) button = 1;
  else if (evt.button === 1) button = 2;
  sendInput({ type: "input", kind: "mouseButton", button, down: false, x: p.x, y: p.y, modifiers: modsFromEvent(evt) });
});
canvas.addEventListener("contextmenu", (evt) => evt.preventDefault());
canvas.addEventListener("wheel", (evt) => {
  evt.preventDefault();
  const p = screenPoint(evt);
  sendInput({ type: "input", kind: "wheel", x: p.x, y: p.y, deltaY: evt.deltaY < 0 ? 120 : -120, modifiers: modsFromEvent(evt) });
}, { passive: false });

window.addEventListener("keydown", (evt) => {
  if (!state.connected) return;
  if (["INPUT", "SELECT", "TEXTAREA"].includes(document.activeElement.tagName)) return;
  const key = mapKey(evt);
  if (key === null) {
    if (evt.key.length === 1) {
      sendInput({ type: "input", kind: "text", text: evt.key });
      evt.preventDefault();
    }
    return;
  }
  evt.preventDefault();
  sendInput({ type: "input", kind: "key", key, down: true, modifiers: modsFromEvent(evt) });
});

window.addEventListener("keyup", (evt) => {
  if (!state.connected) return;
  if (["INPUT", "SELECT", "TEXTAREA"].includes(document.activeElement.tagName)) return;
  const key = mapKey(evt);
  if (key === null) return;
  sendInput({ type: "input", kind: "key", key, down: false, modifiers: modsFromEvent(evt) });
});

async function api(path, body) {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    credentials: "same-origin",
    body: JSON.stringify(body || {}),
  });
  const data = await res.json().catch(() => ({}));
  if (res.status === 401) {
    showLogin("Session expired or token required");
    throw new Error("unauthorized");
  }
  if (!res.ok) {
    throw new Error(data.error || data.message || `HTTP ${res.status}`);
  }
  return data;
}

function showLogin(reason) {
  $("loginOverlay").classList.remove("hidden");
  $("loginMsg").textContent = reason || "";
  $("loginToken").focus();
}

function hideLogin() {
  $("loginOverlay").classList.add("hidden");
}

async function login() {
  const token = $("loginToken").value;
  try {
    const data = await api("/api/login", { token });
    $("loginToken").value = "";
    hideLogin();
    if (data.required) {
      setMsg("connectMsg", "unlocked", false);
    }
    refreshServerStatus();
  } catch (e) {
    $("loginMsg").textContent = e.message === "unauthorized" ? "invalid token" : e.message;
  }
}

$("btnLogin").addEventListener("click", login);
$("loginToken").addEventListener("keydown", (e) => {
  if (e.key === "Enter") login();
});
$("btnLogout").addEventListener("click", async () => {
  try { await api("/api/logout"); } catch (e) {}
  showLogin("logged out");
});

const urlToken = new URLSearchParams(location.search).get("token");
if (urlToken) {
  $("loginToken").value = urlToken;
  history.replaceState({}, "", location.pathname);
}

$("btnConnect").addEventListener("click", connect);
$("btnDisconnect").addEventListener("click", () => {
  disconnect();
});
$("btnInfo").addEventListener("click", async () => {
  setMsg("connectMsg", "querying...", false);
  try {
    const data = await api("/api/connect/info", connectConfig());
    setMsg("connectMsg",
      `address: ${data.address}\nscreen: ${data.screen.width}x${data.screen.height}\nfps: ${data.fps}\nserver: ${data.server}`,
      false);
  } catch (e) {
    setMsg("connectMsg", e.message, true);
  }
});

$("btnTokenGen").addEventListener("click", async () => {
  try {
    const data = await api("/api/token/generate");
    $("tokenValue").value = data.token;
    setMsg("tokenMsg", "generated new token", false);
  } catch (e) {
    setMsg("tokenMsg", e.message, true);
  }
});

$("btnTokenLoad").addEventListener("click", async () => {
  try {
    const data = await api("/api/token/load", { path: $("tokenPath").value.trim() });
    $("tokenValue").value = data.token || "";
    setMsg("tokenMsg", data.token ? `loaded from ${data.path}` : `no token in ${data.path}`, false);
  } catch (e) {
    setMsg("tokenMsg", e.message, true);
  }
});

$("btnTokenSave").addEventListener("click", async () => {
  try {
    const data = await api("/api/token/save", {
      path: $("tokenPath").value.trim(),
      token: $("tokenValue").value,
      force: true,
    });
    setMsg("tokenMsg", `saved to ${data.path}`, false);
  } catch (e) {
    setMsg("tokenMsg", e.message, true);
  }
});

$("btnTokenCopy").addEventListener("click", async () => {
  const value = $("tokenValue").value;
  if (!value) return;
  try {
    await navigator.clipboard.writeText(value);
    setMsg("tokenMsg", "copied to clipboard", false);
  } catch (e) {
    setMsg("tokenMsg", "copy failed", true);
  }
});

$("tokenUseConnect").addEventListener("change", (evt) => {
  if (evt.target.checked) {
    $("token").value = $("tokenValue").value;
  }
});

$("btnServeStart").addEventListener("click", async () => {
  try {
    const data = await api("/api/server/start", {
      address: $("serveAddress").value.trim(),
      token: $("tokenValue").value || $("token").value,
      tokenFile: $("tokenFile").value.trim(),
      fps: parseInt($("serveFps").value, 10),
      maxWidth: parseInt($("serveMaxWidth").value, 10),
      monitor: parseInt($("serveMonitor").value, 10) || 0,
      compress: $("serveCompress").value,
      receiveDir: $("serveReceiveDir").value.trim(),
      allowMultiple: $("serveAllowMultiple").checked,
      clipboard: $("serveClipboard").checked,
    });
    setMsg("serveStats", `sharing screen on ${data.address}`, false);
    $("btnServeStart").disabled = true;
    $("btnServeStop").disabled = false;
    pollServer();
  } catch (e) {
    setMsg("serveStats", e.message, true);
  }
});

$("btnServeStop").addEventListener("click", async () => {
  try {
    await api("/api/server/stop");
    $("btnServeStart").disabled = false;
    $("btnServeStop").disabled = true;
    setMsg("serveStats", "stopped", false);
  } catch (e) {
    setMsg("serveStats", e.message, true);
  }
});

async function pollServer() {
  try {
    const s = await api("/api/server/status");
    if (s.running) {
      setMsg("serveStats",
        `sharing ${s.address} | ${s.fps} fps | frames sent ${s.stats.FramesSent} | input ${s.stats.InputEvents} | viewers ${s.stats.SessionsServed}`,
        false);
      setTimeout(pollServer, 1500);
    }
  } catch (e) {}
}

async function refreshServerStatus() {
  try {
    const s = await api("/api/server/status");
    if (s.running) {
      $("btnServeStart").disabled = true;
      $("btnServeStop").disabled = false;
      pollServer();
    }
  } catch (e) {}
}

$("btnServeStop").disabled = true;
$("btnDisconnect").disabled = true;

$("btnClipSet").addEventListener("click", () => {
  sendInput({ type: "clipboard", text: $("clipText").value });
  setMsg("fileMsg", "clipboard sent to remote", false);
});

$("btnSendFile").addEventListener("click", async () => {
  const file = $("fileInput").files[0];
  if (!file) {
    setMsg("fileMsg", "choose a file first", true);
    return;
  }
  if (!state.connected) {
    setMsg("fileMsg", "connect first", true);
    return;
  }
  const id = Date.now().toString(36) + Math.random().toString(36).slice(2, 8);
  const chunkSize = 384 * 1024;
  const total = Math.max(1, Math.ceil(file.size / chunkSize));
  sendInput({ type: "file", op: "offer", id, name: file.name, size: file.size });

  for (let i = 0; i < total; i++) {
    const slice = file.slice(i * chunkSize, (i + 1) * chunkSize);
    const buf = new Uint8Array(await slice.arrayBuffer());
    let binary = "";
    for (let j = 0; j < buf.length; j++) binary += String.fromCharCode(buf[j]);
    sendInput({ type: "file", op: "chunk", id, index: i, total, data: btoa(binary) });
    setMsg("fileMsg", `sending ${file.name}: ${i + 1}/${total}`, false);
  }
  sendInput({ type: "file", op: "complete", id, index: total, total });
  setMsg("fileMsg", `sent ${file.name} (${file.size} bytes)`, false);
});

refreshServerStatus();
