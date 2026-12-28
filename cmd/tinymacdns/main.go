// Command tinymacdns is a DNS server for hosts that are identified by their hardware address.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kwitsch/TinyMacDns/internal/config"
	"github.com/kwitsch/TinyMacDns/internal/hosts"
	"github.com/kwitsch/TinyMacDns/internal/server"
	"github.com/kwitsch/TinyMacDns/internal/store"
)

const listenAddr = ":53"

// Exit codes.
const (
	exitOK = iota
	exitConfig
	exitRedis
	exitServer
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code, err := run(ctx, os.Environ(), config.SecretsDir, listenAddr)

	stop()

	if err != nil {
		slog.Error("server failed", "error", err)
	}

	os.Exit(code)
}

// run serves the configured hosts on addr until ctx is done. It returns the exit code.
func run(ctx context.Context, environ []string, secretsDir, addr string) (int, error) {
	cfg, err := config.Load(environ, secretsDir)
	if err != nil {
		return exitConfig, err
	}

	if cfg.Verbose {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}

	for _, host := range cfg.Hosts {
		slog.Debug("configured host", "name", host.Name, "macs", fmt.Sprint(host.MACs))
	}

	redis, err := store.Connect(ctx, cfg.Redis)
	if err != nil {
		if ctx.Err() != nil {
			return exitOK, nil
		}

		return exitRedis, err
	}
	defer redis.Close()

	// The first answers already know the hosts.
	directory := hosts.New(redis, cfg.Hosts)
	directory.Refresh(ctx)

	udp, err := new(net.ListenConfig).ListenPacket(ctx, "udp", addr)
	if err != nil {
		return exitServer, fmt.Errorf("start server: %w", err)
	}

	tcp, err := new(net.ListenConfig).Listen(ctx, "tcp", addr)
	if err != nil {
		_ = udp.Close()

		return exitServer, fmt.Errorf("start server: %w", err)
	}

	slog.Info("server started", "address", tcp.Addr().String(), "hosts", len(cfg.Hosts))

	go refresh(ctx, directory, cfg.Redis.Interval)

	// An answer is valid until the next refresh.
	if err := server.New(directory, cfg.Redis.Interval).Serve(ctx, udp, tcp); err != nil {
		return exitServer, fmt.Errorf("serve: %w", err)
	}

	slog.Info("server stopped")

	return exitOK, nil
}

func refresh(ctx context.Context, directory *hosts.Directory, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			directory.Refresh(ctx)
		}
	}
}
