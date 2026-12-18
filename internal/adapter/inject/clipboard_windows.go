//go:build windows

package inject

import (
	"os/exec"
	"strings"

	"ghostwire/internal/domain"
	"ghostwire/internal/port"
)

type Clipboard struct{}

func NewClipboard() *Clipboard {
	return &Clipboard{}
}

func (c *Clipboard) ReadText() (string, error) {
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "Get-Clipboard -Raw").Output()
	if err != nil {
		return "", domain.WrapError(err, domain.ErrInternal, "clipboard: failed to read")
	}
	text := strings.ReplaceAll(string(out), "\r\n", "\n")
	return strings.TrimSuffix(text, "\n"), nil
}

func (c *Clipboard) WriteText(text string) error {
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "$input | Set-Clipboard")
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return domain.WrapError(err, domain.ErrInternal, "clipboard: failed to write")
	}
	return nil
}

var _ port.ClipboardPort = (*Clipboard)(nil)
