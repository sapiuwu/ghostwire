package service

import (
	"encoding/binary"
	"os"
	"sync"

	"ghostwire/internal/domain"
	"ghostwire/internal/domain/screen"
)

// recorder writes a simple framed capture file:
//
//	magic "GWREC1\n"
//	repeated: [u32 width][u32 height][u64 timestampMs][u32 dataLen][data]
type recorder struct {
	mu  sync.Mutex
	f   *os.File
	buf []byte
}

func newRecorder(path string) (*recorder, error) {
	f, err := os.Create(path)
	if err != nil {
		return nil, domain.WrapError(err, domain.ErrConfig, "record: failed to create file")
	}
	if _, err := f.WriteString("GWREC1\n"); err != nil {
		f.Close()
		return nil, domain.WrapError(err, domain.ErrInternal, "record: failed to write header")
	}
	return &recorder{f: f, buf: make([]byte, 20)}, nil
}

func (r *recorder) append(frame screen.ScreenFrame) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return
	}
	binary.LittleEndian.PutUint32(r.buf[0:4], uint32(frame.Width))
	binary.LittleEndian.PutUint32(r.buf[4:8], uint32(frame.Height))
	binary.LittleEndian.PutUint64(r.buf[8:16], frame.TimestampMs)
	binary.LittleEndian.PutUint32(r.buf[16:20], uint32(len(frame.Data)))
	if _, err := r.f.Write(r.buf); err != nil {
		return
	}
	r.f.Write(frame.Data)
}

func (r *recorder) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f != nil {
		r.f.Close()
		r.f = nil
	}
}
