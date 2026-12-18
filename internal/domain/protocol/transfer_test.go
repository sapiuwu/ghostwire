package protocol_test

import (
	"testing"

	"ghostwire/internal/domain/protocol"
)

func TestClipboardRoundtrip(t *testing.T) {
	encoded := protocol.EncodeClipboard(protocol.ClipboardPayload{Text: "hello clip"})
	decoded, err := protocol.DecodeClipboard(encoded)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if decoded.Text != "hello clip" {
		t.Errorf("expected %q, got %q", "hello clip", decoded.Text)
	}
}

func TestClipboardRejectsOversize(t *testing.T) {
	big := make([]byte, protocol.ClipboardMaxLen+1)
	for i := range big {
		big[i] = 'a'
	}
	encoded := protocol.EncodeClipboard(protocol.ClipboardPayload{Text: string(big)})
	if _, err := protocol.DecodeClipboard(encoded); err == nil {
		t.Fatal("expected oversize error")
	}
}

func TestFileRoundtripOffer(t *testing.T) {
	encoded := protocol.EncodeFile(protocol.FilePayload{
		Op: protocol.FileOpOffer, ID: "abc", Name: "test.txt", Size: 1234,
	})
	decoded, err := protocol.DecodeFile(encoded)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if decoded.Op != protocol.FileOpOffer || decoded.ID != "abc" || decoded.Name != "test.txt" || decoded.Size != 1234 {
		t.Errorf("unexpected payload: %+v", decoded)
	}
}

func TestFileRoundtripChunk(t *testing.T) {
	encoded := protocol.EncodeFile(protocol.FilePayload{
		Op: protocol.FileOpChunk, ID: "abc", Index: 2, Total: 5, Data: "aGVsbG8=",
	})
	decoded, err := protocol.DecodeFile(encoded)
	if err != nil {
		t.Fatalf("decode failed: %v", err)
	}
	if decoded.Index != 2 || decoded.Total != 5 || decoded.Data != "aGVsbG8=" {
		t.Errorf("unexpected payload: %+v", decoded)
	}
}

func TestFileRejectsUnknownOp(t *testing.T) {
	encoded := protocol.EncodeFile(protocol.FilePayload{Op: "bogus", ID: "x"})
	if _, err := protocol.DecodeFile(encoded); err == nil {
		t.Fatal("expected invalid op error")
	}
}
