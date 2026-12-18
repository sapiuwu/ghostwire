package service

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ghostwire/internal/domain"
	"ghostwire/internal/port"
)

type fileReceiver struct {
	dir      string
	mu       sync.Mutex
	incoming map[string]*incomingFile
}

type incomingFile struct {
	f    *os.File
	path string
}

func newFileReceiver(dir string) *fileReceiver {
	return &fileReceiver{dir: dir, incoming: make(map[string]*incomingFile)}
}

func (r *fileReceiver) handle(msg port.FileMessage) error {
	switch msg.Op {
	case port.FileOpOffer:
		return r.offer(msg)
	case port.FileOpChunk:
		return r.chunk(msg)
	case port.FileOpComplete:
		return r.complete(msg)
	case port.FileOpError:
		r.drop(msg.ID)
		return nil
	}
	return nil
}

func (r *fileReceiver) offer(msg port.FileMessage) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.incoming[msg.ID]; exists {
		return nil
	}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return domain.WrapError(err, domain.ErrInternal, "file: failed to create receive dir")
	}
	name := sanitizeName(msg.Name)
	if name == "" {
		name = "upload.bin"
	}
	path := uniquePath(r.dir, name)
	f, err := os.Create(path)
	if err != nil {
		return domain.WrapError(err, domain.ErrInternal, "file: failed to create target")
	}
	r.incoming[msg.ID] = &incomingFile{f: f, path: path}
	return nil
}

func (r *fileReceiver) chunk(msg port.FileMessage) error {
	r.mu.Lock()
	inc, ok := r.incoming[msg.ID]
	r.mu.Unlock()
	if !ok {
		return nil
	}
	if len(msg.Data) == 0 {
		return nil
	}
	_, err := inc.f.Write(msg.Data)
	if err != nil {
		return domain.WrapError(err, domain.ErrInternal, "file: failed to write chunk")
	}
	return nil
}

func (r *fileReceiver) complete(msg port.FileMessage) error {
	r.mu.Lock()
	inc, ok := r.incoming[msg.ID]
	delete(r.incoming, msg.ID)
	r.mu.Unlock()
	if !ok {
		return nil
	}
	return inc.f.Close()
}

func (r *fileReceiver) drop(id string) {
	r.mu.Lock()
	inc, ok := r.incoming[id]
	delete(r.incoming, id)
	r.mu.Unlock()
	if ok {
		inc.f.Close()
		os.Remove(inc.path)
	}
}

func sanitizeName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, "..", "")
	return name
}

func uniquePath(dir, name string) string {
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return path
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		candidate := filepath.Join(dir, stem+"."+itoa(i)+ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
