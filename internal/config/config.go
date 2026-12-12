// Package config reads runtime settings from the environment.
package config

import (
	"net"
	"net/url"
	"path/filepath"
	"strings"
)

// Config holds everything the server needs to start.
type Config struct {
	Addr      string // listen address, e.g. ":8080"
	DBPath    string // SQLite file path
	MediaDir  string // uploaded CMS images; back it up with the database
	Dev       bool   // serve assets from disk, verbose text logs
	Env       string // deployment name for error reports and traces
	SentryDSN string // report errors and panics to Sentry when set
	DebugAddr string // serve /debug/pprof here when set; keep it private

	PseudoLocales bool // offer the pretend test languages en-XA and ar-XB in the picker

	BaseURL    string // public origin; passkeys bind to its host, emailed links use it
	TrustProxy bool   // read the client IP from X-Forwarded-For (only behind a proxy)
	SMTPURL    string // smtp://user:pass@host:587; empty logs email in dev, disables links otherwise
	MailFrom   string

	OIDCIssuer, OIDCClientID, OIDCClientSecret, OIDCName string

	EditorEmails []string // who may use the CMS editor; empty turns the editor off
}

// Load reads settings through getenv so tests can inject their own.
func Load(getenv func(string) string) Config {
	dbPath := or(getenv("DB_PATH"), "data/app.db")
	return Config{
		Addr:      or(getenv("ADDR"), ":8080"),
		DBPath:    dbPath,
		MediaDir:  or(getenv("MEDIA_DIR"), filepath.Join(filepath.Dir(dbPath), "media")),
		Dev:       getenv("DEV") == "true",
		Env:       or(getenv("APP_ENV"), "production"),
		SentryDSN: getenv("SENTRY_DSN"),
		DebugAddr: getenv("DEBUG_ADDR"),

		PseudoLocales: getenv("PSEUDO_LOCALES") == "true",

		BaseURL:    or(getenv("BASE_URL"), "http://localhost:8080"),
		TrustProxy: getenv("TRUST_PROXY") == "true",
		SMTPURL:    getenv("SMTP_URL"),
		MailFrom:   getenv("MAIL_FROM"),

		OIDCIssuer:       getenv("OIDC_ISSUER"),
		OIDCClientID:     getenv("OIDC_CLIENT_ID"),
		OIDCClientSecret: getenv("OIDC_CLIENT_SECRET"),
		OIDCName:         getenv("OIDC_NAME"),

		EditorEmails: emails(getenv("EDITOR_EMAILS")),
	}
}

// emails splits a comma-separated list, trimmed and lower-cased.
func emails(list string) []string {
	var out []string
	for _, e := range strings.Split(list, ",") {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			out = append(out, e)
		}
	}
	return out
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// InsecureCookies reports whether BASE_URL is plain http to a host other than
// localhost, such as a dev server opened from a phone by IP or .local name.
// Browsers drop Secure cookies there; they accept them on localhost.
func (c Config) InsecureCookies() bool {
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	switch h := u.Hostname(); {
	case h == "localhost", strings.HasSuffix(h, ".localhost"):
		return false
	default:
		ip := net.ParseIP(h)
		return ip == nil || !ip.IsLoopback()
	}
}
