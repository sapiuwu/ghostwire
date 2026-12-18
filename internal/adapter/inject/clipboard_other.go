//go:build !windows

package inject

import (
	"ghostwire/internal/domain"
	"ghostwire/internal/port"
)

type Clipboard struct{}

func NewClipboard() *Clipboard {
	return &Clipboard{}
}

func (c *Clipboard) ReadText() (string, error) {
	return "", domain.NewError(domain.ErrUnsupported, "clipboard requires Windows")
}

func (c *Clipboard) WriteText(text string) error {
	return domain.NewError(domain.ErrUnsupported, "clipboard requires Windows")
}

var _ port.ClipboardPort = (*Clipboard)(nil)
