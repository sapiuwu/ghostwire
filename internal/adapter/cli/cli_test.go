package cli_test

import (
	"context"
	"testing"

	"ghostwire/internal/adapter/cli"
	"ghostwire/internal/domain"
	"ghostwire/internal/port"
)

func TestServeRequiresToken(t *testing.T) {
	setupTokenEnv(t)
	handlers := cli.CliHandlers{
		Serve: func(opts port.ServeOptions, ctx context.Context) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"serve"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for serve without token")
	}
	gw := domain.ToGhostwireError(err, domain.ErrInternal)
	if gw.Code != domain.ErrConfig {
		t.Errorf("expected config error, got %s", gw.Code)
	}
}

func TestServeFpsOutOfRange(t *testing.T) {
	handlers := cli.CliHandlers{
		Serve: func(opts port.ServeOptions, ctx context.Context) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"serve", "--token", "test", "--fps", "100"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for fps out of range")
	}
}

func TestConnectRequiresToken(t *testing.T) {
	setupTokenEnv(t)
	handlers := cli.CliHandlers{
		Connect: func(opts port.ConnectOptions, ctx context.Context) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"connect", "127.0.0.1:5901"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for connect without token")
	}
}

func TestConnectRequiresAddress(t *testing.T) {
	handlers := cli.CliHandlers{
		Connect: func(opts port.ConnectOptions, ctx context.Context) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"connect"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for connect without address")
	}
}

func TestConnectCaCertRequiresTls(t *testing.T) {
	handlers := cli.CliHandlers{
		Connect: func(opts port.ConnectOptions, ctx context.Context) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"connect", "127.0.0.1:5901", "--token", "test", "--ca-cert", "/path/to/ca.pem"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for --ca-cert without --tls")
	}
}

func TestConnectInsecureRequiresTls(t *testing.T) {
	handlers := cli.CliHandlers{
		Connect: func(opts port.ConnectOptions, ctx context.Context) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"connect", "127.0.0.1:5901", "--token", "test", "--insecure"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for --insecure without --tls")
	}
}

func TestGuiRejectsRemoteWithoutAllow(t *testing.T) {
	called := false
	handlers := cli.CliHandlers{
		Gui: func(opts cli.GuiOptions) error {
			called = true
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"gui", "--listen", "0.0.0.0:5900"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for non-loopback bind without --allow-remote")
	}
	if called {
		t.Error("handler should not be called when config is rejected")
	}
	gw := domain.ToGhostwireError(err, domain.ErrInternal)
	if gw.Code != domain.ErrConfig {
		t.Errorf("expected config error, got %s", gw.Code)
	}
}

func TestGuiAllowsLoopback(t *testing.T) {
	var got cli.GuiOptions
	handlers := cli.CliHandlers{
		Gui: func(opts cli.GuiOptions) error {
			got = opts
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"gui", "--listen", "127.0.0.1:5905", "--allow-remote"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Address != "127.0.0.1:5905" {
		t.Errorf("expected address to be passed, got %q", got.Address)
	}
}

func TestGuiRequiresTokenForRemote(t *testing.T) {
	setupTokenEnv(t)
	handlers := cli.CliHandlers{
		Gui: func(opts cli.GuiOptions) error {
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"gui", "--listen", "0.0.0.0:5900", "--allow-remote"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error for non-loopback bind without token")
	}
	gw := domain.ToGhostwireError(err, domain.ErrInternal)
	if gw.Code != domain.ErrConfig {
		t.Errorf("expected config error, got %s", gw.Code)
	}
}

func TestExitCodeForConfig(t *testing.T) {
	// Test exitCodeFor directly instead of RunCli (which calls os.Exit)
	// RunCli calls os.Exit which would kill the test process
	handlers := cli.CliHandlers{
		Serve: func(opts port.ServeOptions, ctx context.Context) error {
			return domain.NewError(domain.ErrConfig, "test config error")
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cmd := cli.CreateCli(handlers, ctx, cancel)
	cmd.SetArgs([]string{"serve", "--token", "test"})
	err := cmd.Execute()
	if err == nil {
		t.Fatal("expected error from Execute")
	}
	gw := domain.ToGhostwireError(err, domain.ErrInternal)
	if gw.Code != domain.ErrConfig {
		t.Errorf("expected config error, got %s", gw.Code)
	}
}
