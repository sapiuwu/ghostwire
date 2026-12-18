package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"time"

	"ghostwire/internal/adapter/capture"
	"ghostwire/internal/adapter/cli"
	"ghostwire/internal/adapter/compress"
	"ghostwire/internal/adapter/inject"
	"ghostwire/internal/adapter/logging"
	"ghostwire/internal/adapter/terminal"
	"ghostwire/internal/adapter/transport"
	"ghostwire/internal/adapter/webui"
	"ghostwire/internal/domain"
	"ghostwire/internal/port"
	"ghostwire/internal/service"
)

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	go func() {
		<-sigCh
		cancel()
	}()

	handlers := cli.CliHandlers{
		Serve: func(opts port.ServeOptions, ctx context.Context) error {
			compressor := compressorFor(opts.Compress)
			svc := service.NewServerService(service.ServerDeps{
				Transport:  &transport.TCPTransport{},
				Capturer:   capture.NewGdiCapturer(),
				Injector:   inject.NewSendInputInjector(),
				Clipboard:  inject.NewClipboard(),
				Compressor: compressor,
				Logger:     logging.NewConsoleLogger("info"),
			})
			return svc.Serve(opts, ctx)
		},
		Connect: func(opts port.ConnectOptions, ctx context.Context) error {
			svc := service.NewClientService(service.ClientDeps{
				Transport:  &transport.TCPTransport{},
				Compressor: compress.NewDeflateCompressor(1),
				Clipboard:  inject.NewClipboard(),
				Logger:     logging.NewConsoleLogger("info"),
			})
			viewer := terminal.NewTerminalViewer(terminal.TerminalViewerDeps{
				Viewer: svc,
				Logger: logging.NewConsoleLogger("info"),
			})
			return viewer.Run(ctx, opts)
		},
		FetchInfo: func(opts port.ConnectOptions) (port.SessionInfo, error) {
			svc := service.NewClientService(service.ClientDeps{
				Transport:  &transport.TCPTransport{},
				Compressor: compress.NewDeflateCompressor(1),
				Clipboard:  inject.NewClipboard(),
				Logger:     logging.NewConsoleLogger("info"),
			})
			session, err := svc.Connect(ctx, opts)
			if err != nil {
				return port.SessionInfo{}, err
			}
			defer session.Close("info")
			return session.Info(), nil
		},
		PutFile: func(opts port.ConnectOptions, path string, remote string) error {
			return runPutFile(ctx, opts, path, remote)
		},
		Gui: func(guiOpts cli.GuiOptions) error {
			clientSvc := service.NewClientService(service.ClientDeps{
				Transport:  &transport.TCPTransport{},
				Compressor: compress.NewDeflateCompressor(1),
				Clipboard:  inject.NewClipboard(),
				Logger:     logging.NewConsoleLogger("warn"),
			})
			webHandlers := webui.GuiHandlers{
				Connect: func(runCtx context.Context, opts port.ConnectOptions) (port.SessionPort, error) {
					return clientSvc.Connect(runCtx, opts)
				},
				FetchInfo: func(opts port.ConnectOptions) (port.SessionInfo, error) {
					session, err := clientSvc.Connect(ctx, opts)
					if err != nil {
						return port.SessionInfo{}, err
					}
					defer session.Close("info")
					return session.Info(), nil
				},
				StartServe: func(opts port.ServeOptions) (webui.ServerControl, error) {
					svc := service.NewServerService(service.ServerDeps{
						Transport:  &transport.TCPTransport{},
						Capturer:   capture.NewGdiCapturer(),
						Injector:   inject.NewSendInputInjector(),
						Clipboard:  inject.NewClipboard(),
						Compressor: compressorFor(opts.Compress),
						Logger:     logging.NewConsoleLogger("warn"),
					})
					return webui.StartManagedServer(svc, opts)
				},
			}
			server := webui.NewGuiServer(webHandlers)
			return server.Run(ctx, webui.GuiConfig{
				Address:     guiOpts.Address,
				Token:       guiOpts.Token,
				AllowRemote: guiOpts.AllowRemote,
				TlsCert:     guiOpts.TlsCert,
				TlsKey:      guiOpts.TlsKey,
			})
		},
	}

	code := cli.RunCli(ctx, cancel, handlers)
	os.Exit(code)
}

func compressorFor(mode string) port.CompressorPort {
	if mode == "deflate" {
		return compress.NewDeflateCompressor(1)
	}
	return &compress.NullCompressor{}
}

const putChunkSize = 384 * 1024

func runPutFile(ctx context.Context, opts port.ConnectOptions, localPath string, remoteName string) error {
	f, err := os.Open(localPath)
	if err != nil {
		return domain.WrapError(err, domain.ErrConfig, "put: failed to open local file")
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return domain.WrapError(err, domain.ErrConfig, "put: failed to stat local file")
	}
	if remoteName == "" {
		remoteName = filepath.Base(localPath)
	}

	svc := service.NewClientService(service.ClientDeps{
		Transport:  &transport.TCPTransport{},
		Compressor: compress.NewDeflateCompressor(1),
		Clipboard:  inject.NewClipboard(),
		Logger:     logging.NewConsoleLogger("info"),
	})
	session, err := svc.Connect(ctx, opts)
	if err != nil {
		return err
	}
	defer session.Close("put done")

	id := strconv.FormatInt(time.Now().UnixNano(), 36)
	total := int((fi.Size() + putChunkSize - 1) / putChunkSize)
	if total < 1 {
		total = 1
	}

	session.SendFile(port.FileMessage{Op: port.FileOpOffer, ID: id, Name: remoteName, Size: fi.Size()})

	buf := make([]byte, putChunkSize)
	index := 0
	for {
		n, err := f.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			session.SendFile(port.FileMessage{Op: port.FileOpChunk, ID: id, Index: index, Total: total, Data: chunk})
			index++
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return domain.WrapError(err, domain.ErrInternal, "put: failed to read local file")
		}
	}

	session.SendFile(port.FileMessage{Op: port.FileOpComplete, ID: id, Index: index, Total: total})
	fmt.Fprintf(os.Stderr, "put: sent %s (%d bytes) as %q\n", localPath, fi.Size(), remoteName)
	time.Sleep(300 * time.Millisecond)
	return nil
}
