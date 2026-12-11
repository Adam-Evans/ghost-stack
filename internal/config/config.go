// Package config reads runtime settings from the environment.
package config

// Config holds everything the server needs to start.
type Config struct {
	Addr      string // listen address, e.g. ":8080"
	DBPath    string // SQLite file path
	Dev       bool   // serve assets from disk, verbose text logs
	Env       string // deployment name for error reports and traces
	SentryDSN string // report errors and panics to Sentry when set
	DebugAddr string // serve /debug/pprof here when set; keep it private
}

// Load reads settings through getenv so tests can inject their own.
func Load(getenv func(string) string) Config {
	return Config{
		Addr:      or(getenv("ADDR"), ":8080"),
		DBPath:    or(getenv("DB_PATH"), "data/app.db"),
		Dev:       getenv("DEV") == "true",
		Env:       or(getenv("APP_ENV"), "production"),
		SentryDSN: getenv("SENTRY_DSN"),
		DebugAddr: getenv("DEBUG_ADDR"),
	}
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
