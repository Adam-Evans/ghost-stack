// Package config reads runtime settings from the environment.
package config

// Config holds everything the server needs to start.
type Config struct {
	Addr   string // listen address, e.g. ":8080"
	DBPath string // SQLite file path
	Dev    bool   // serve assets from disk, verbose text logs
}

// Load reads settings through getenv so tests can inject their own.
func Load(getenv func(string) string) Config {
	return Config{
		Addr:   or(getenv("ADDR"), ":8080"),
		DBPath: or(getenv("DB_PATH"), "data/app.db"),
		Dev:    getenv("DEV") == "true",
	}
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
