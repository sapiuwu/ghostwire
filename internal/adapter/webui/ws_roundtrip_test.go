package webui

import (
	"bufio"
	"io"
	"net"
	"testing"
)

func maskedClientFrame(opcode byte, payload []byte, mask [4]byte) []byte {
	var header []byte
	header = append(header, 0x80|opcode)
	l := len(payload)
	switch {
	case l < 126:
		header = append(header, 0x80|byte(l))
	case l <= 0xffff:
		header = append(header, 0x80|126, byte(l>>8), byte(l))
	default:
		header = append(header, 0x80|127, 0, 0, 0, 0,
			byte(l>>24), byte(l>>16), byte(l>>8), byte(l))
	}
	header = append(header, mask[:]...)
	masked := make([]byte, len(payload))
	for i := range payload {
		masked[i] = payload[i] ^ mask[i%4]
	}
	return append(header, masked...)
}

func newPipeWS(t *testing.T) (*wsConn, net.Conn, func()) {
	t.Helper()
	server, client := net.Pipe()
	ws := &wsConn{socket: server, reader: bufio.NewReader(server)}
	cleanup := func() {
		server.Close()
		client.Close()
	}
	return ws, client, cleanup
}

func TestWSReadMaskedText(t *testing.T) {
	ws, client, cleanup := newPipeWS(t)
	defer cleanup()

	mask := [4]byte{1, 2, 3, 4}
	payload := []byte(`hello world`)
	go client.Write(maskedClientFrame(opText, payload, mask))

	opcode, data, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if opcode != opText {
		t.Errorf("expected text opcode, got %d", opcode)
	}
	if string(data) != string(payload) {
		t.Errorf("expected %q, got %q", payload, data)
	}
}

func TestWSReadLargeBinary(t *testing.T) {
	ws, client, cleanup := newPipeWS(t)
	defer cleanup()

	payload := make([]byte, 70000)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	mask := [4]byte{9, 8, 7, 6}
	go client.Write(maskedClientFrame(opBinary, payload, mask))

	opcode, data, err := ws.ReadMessage()
	if err != nil {
		t.Fatalf("read failed: %v", err)
	}
	if opcode != opBinary {
		t.Errorf("expected binary opcode, got %d", opcode)
	}
	if len(data) != len(payload) {
		t.Fatalf("expected %d bytes, got %d", len(payload), len(data))
	}
	for i := range payload {
		if data[i] != payload[i] {
			t.Fatalf("payload mismatch at %d", i)
		}
	}
}

func TestWSWriteFramesAreUnmasked(t *testing.T) {
	ws, client, cleanup := newPipeWS(t)
	defer cleanup()

	payload := []byte("response")
	go func() {
		if err := ws.WriteText(payload); err != nil {
			return
		}
	}()

	header := make([]byte, 2)
	if _, err := io.ReadFull(client, header); err != nil {
		t.Fatalf("read header failed: %v", err)
	}
	if header[0]&0x0f != opText {
		t.Errorf("expected text opcode, got %d", header[0]&0x0f)
	}
	if header[1]&0x80 != 0 {
		t.Error("server frames must not be masked")
	}
	length := int(header[1] & 0x7f)
	if length != len(payload) {
		t.Fatalf("expected length %d, got %d", len(payload), length)
	}
	buf := make([]byte, length)
	if _, err := io.ReadFull(client, buf); err != nil {
		t.Fatalf("read payload failed: %v", err)
	}
	if string(buf) != string(payload) {
		t.Errorf("expected %q, got %q", payload, buf)
	}
}
