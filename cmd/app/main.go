// Command app runs the web server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/config"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/store"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	"github.com/Adam-Evans/ghost-stack/internal/traffic"
	"github.com/Adam-Evans/ghost-stack/internal/view"
	"github.com/Adam-Evans/ghost-stack/internal/web"
)

func main() {
	if err := run(context.Background(), os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load(getenv)
	log := newLogger(cfg.Dev)

	conn, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer conn.Close()

	a, err := assets.New(cfg.Dev)
	if err != nil {
		return fmt.Errorf("assets: %w", err)
	}

	sqliteVersion, err := store.New(conn).SQLiteVersion(ctx)
	if err != nil {
		return fmt.Errorf("sqlite version: %w", err)
	}
	broker := events.NewBroker()
	// The simulator only feeds the /traffic demo; delete it with internal/traffic.
	sim := traffic.NewSimulator(uint64(time.Now().UnixNano()), broker)
	go sim.Run(ctx)

	deps := web.Deps{
		Todos:   todo.NewService(conn, broker),
		Traffic: sim,
		Assets:  a,
		Log:     log,
		Health:  conn.PingContext,
		About:   view.About{GoVersion: runtime.Version(), SQLiteVersion: sqliteVersion, DBPath: cfg.DBPath, Dev: cfg.Dev},
	}

	// Request contexts derive from baseCtx. Cancelling it at shutdown ends open SSE
	// streams, which Shutdown would otherwise wait on until its timeout.
	baseCtx, cancelRequests := context.WithCancel(context.Background())
	defer cancelRequests()

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           web.New(deps),
		BaseContext:       func(net.Listener) context.Context { return baseCtx },
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: it would cut SSE streams. Handlers that do slow work set
		// their own deadline with http.ResponseController.
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "dev", cfg.Dev)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	cancelRequests()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func newLogger(dev bool) *slog.Logger {
	if dev {
		return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, nil))
}
