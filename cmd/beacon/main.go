// Command beacon serves the release-reporting HTTP service. Configuration is environment only;
// see internal/beacon/config.go.
package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/AbdulWahabTanveer/zero-downtime-releases/internal/beacon"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := beacon.ConfigFromEnv(os.Getenv)
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	ln, err := net.Listen("tcp", ":"+cfg.Port)
	if err != nil {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
	if err := beacon.New(cfg, log).Serve(ctx, ln); err != nil {
		log.Error("server stopped with an error", "err", err)
		os.Exit(1)
	}
}
