package port

import "ghostwire/internal/domain/input"

type InputInjectorPort interface {
	Inject(event input.InputEvent)
	ReleaseAll()
	Close()
}

type ClipboardPort interface {
	ReadText() (string, error)
	WriteText(text string) error
}
