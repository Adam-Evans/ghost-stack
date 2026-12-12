// Command app runs the web server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/api"
	"github.com/Adam-Evans/ghost-stack/internal/auth"
	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/config"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/jobs"
	"github.com/Adam-Evans/ghost-stack/internal/mail"
	"github.com/Adam-Evans/ghost-stack/internal/obs"
	"github.com/Adam-Evans/ghost-stack/internal/store"
	"github.com/Adam-Evans/ghost-stack/internal/web"

	// demo:start
	"runtime"

	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/ops"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	"github.com/Adam-Evans/ghost-stack/internal/traffic"
	"github.com/Adam-Evans/ghost-stack/internal/view"
	// demo:end
)

// version is set at build time: go build -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	// Distroless images have no shell or curl, so container health checks run the binary itself.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck(config.Load(os.Getenv).Addr))
	}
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

	obsStatus, stopObs, err := obs.Setup(ctx, obs.Config{Service: "app", Version: version, Env: cfg.Env, SentryDSN: cfg.SentryDSN}, getenv)
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := stopObs(flushCtx); err != nil {
			log.Warn("flushing telemetry", "err", err)
		}
	}()
	log.Info("observability", "sentry", obsStatus.Sentry, "otel", obsStatus.OTel, "otel_compiled", obs.OTelCompiled(), "pprof", cfg.DebugAddr != "")
	if cfg.DebugAddr != "" {
		go serveDebug(cfg.DebugAddr, log)
	}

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
	log.Info("database ready", "path", cfg.DBPath, "sqlite", sqliteVersion, "version", version)

	catalog, err := i18n.New(cfg.PseudoLocales)
	if err != nil {
		return err
	}

	queue := jobs.New(conn, jobs.Options{Log: log})
	authSvc, err := auth.NewService(conn, auth.Config{
		AppName:   "GHOST",
		Languages: catalog,
		BaseURL:   cfg.BaseURL,
		Mailer:    newMailer(cfg, log),
		Jobs:      queue,
		OIDC: auth.OIDCConfig{
			Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret, Name: cfg.OIDCName,
		},
	})
	if err != nil {
		return err
	}

	var languages []string
	for _, l := range catalog.Locales() {
		if !l.Pseudo {
			languages = append(languages, l.Code)
		}
	}
	cmsSvc, err := cms.NewService(conn, cms.Config{Languages: languages, MediaDir: cfg.MediaDir})
	if err != nil {
		return err
	}

	deps := web.Deps{
		CMS:             cmsSvc,
		Editors:         cfg.EditorEmails,
		Assets:          a,
		Log:             log,
		Health:          conn.PingContext,
		Auth:            authSvc,
		I18n:            catalog,
		TrustProxy:      cfg.TrustProxy,
		InsecureCookies: cfg.InsecureCookies(),
	}
	apiDeps := api.Deps{Version: version, Log: log, Health: conn.PingContext}

	// demo:start
	broker := events.NewBroker()
	sim := traffic.NewSimulator(uint64(time.Now().UnixNano()), broker)
	go sim.Run(ctx)
	console := ops.New(uint64(time.Now().UnixNano()), broker, time.Now())
	go console.Run(ctx)
	deps.Todos = todo.NewService(conn, broker)
	deps.Traffic = sim
	deps.Ops = console
	deps.About = view.About{GoVersion: runtime.Version(), SQLiteVersion: sqliteVersion, DBPath: cfg.DBPath, Dev: cfg.Dev}
	apiDeps.Todos = deps.Todos
	// demo:end

	if deps.API, err = api.New(apiDeps); err != nil {
		return fmt.Errorf("api: %w", err)
	}

	// Start jobs only once every feature has registered its handlers. The deferred
	// wait runs before conn.Close, so jobs finish or are released while the database is open.
	jobsCtx, stopJobs := context.WithCancel(ctx)
	jobsDone := make(chan struct{})
	go func() { queue.Run(jobsCtx); close(jobsDone) }()
	defer func() { stopJobs(); <-jobsDone }()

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

// newLogger writes text in dev and JSON lines otherwise: Elastic, Datadog and
// Loki agents all parse JSON from a container's output without extra config.
func newLogger(dev bool) *slog.Logger {
	if dev {
		return slog.New(obs.LogHandler(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))
	}
	return slog.New(obs.LogHandler(slog.NewJSONHandler(os.Stderr, nil)))
}

// newMailer returns the SMTP sender when configured. In dev without one, email
// goes to the log; in production it returns nil, which turns email links off
// rather than writing sign-in links into logs.
func newMailer(cfg config.Config, log *slog.Logger) auth.Mailer {
	if cfg.SMTPURL != "" {
		m, err := mail.NewSMTP(cfg.SMTPURL, cfg.MailFrom)
		if err != nil {
			log.Error("email links off", "err", err)
			return nil
		}
		return m
	}
	if cfg.Dev {
		return mail.Log{Logger: log}
	}
	return nil
}

// serveDebug exposes the Go profiler on its own listener, never the public
// one: profiles reveal internals and can be costly to take.
func serveDebug(addr string, log *slog.Logger) {
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	log.Info("pprof listening", "addr", addr)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil {
		log.Error("pprof server", "err", err)
	}
}

func healthcheck(addr string) int {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	client := http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", res.StatusCode)
		return 1
	}
	return 0
}
