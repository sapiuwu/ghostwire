package service

import (
	"encoding/base64"

	"ghostwire/internal/domain/protocol"
	"ghostwire/internal/port"
)

func fileMessageToProtocol(msg port.FileMessage) protocol.FilePayload {
	fp := protocol.FilePayload{
		Op:    protocol.FileOp(msg.Op),
		ID:    msg.ID,
		Name:  msg.Name,
		Size:  msg.Size,
		Index: msg.Index,
		Total: msg.Total,
		Error: msg.Error,
	}
	if len(msg.Data) > 0 {
		fp.Data = base64.StdEncoding.EncodeToString(msg.Data)
	}
	return fp
}

func fileMessageFromProtocol(fp protocol.FilePayload) port.FileMessage {
	fm := port.FileMessage{
		Op:    port.FileOp(fp.Op),
		ID:    fp.ID,
		Name:  fp.Name,
		Size:  fp.Size,
		Index: fp.Index,
		Total: fp.Total,
		Error: fp.Error,
	}
	if fp.Data != "" {
		if data, err := base64.StdEncoding.DecodeString(fp.Data); err == nil {
			fm.Data = data
		}
	}
	return fm
}
