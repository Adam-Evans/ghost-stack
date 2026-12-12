// Package dbtest gives each test its own migrated Postgres database, dropped
// when the test ends, so tests run in parallel without sharing rows.
package dbtest

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/db"
)

// URL is the server tests create their databases on: TEST_DATABASE_URL, or the
// one `task db` starts.
func URL() string {
	if u := os.Getenv("TEST_DATABASE_URL"); u != "" {
		return u
	}
	return "postgres://app:app@localhost:5432/app?sslmode=disable"
}

// Open creates a fresh database, migrates it and returns a connection to it.
func Open(tb testing.TB) *sql.DB {
	tb.Helper()
	return Connect(tb, New(tb))
}

// Connect opens and migrates the database at url, closing it when the test ends.
// Two calls with one url act like two app processes sharing a database.
func Connect(tb testing.TB, url string) *sql.DB {
	tb.Helper()
	conn, err := db.Open(context.Background(), url)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { conn.Close() })
	return conn
}

// New creates an empty database, dropped when the test ends, and returns its URL.
func New(tb testing.TB) string {
	tb.Helper()
	ctx := context.Background()
	admin, err := sql.Open("pgx", URL())
	if err != nil {
		tb.Fatal(err)
	}
	defer admin.Close()

	b := make([]byte, 6)
	rand.Read(b)
	name := "test_" + hex.EncodeToString(b)
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		tb.Fatalf("create test database (is Postgres running? `task db` starts one): %v", err)
	}
	tb.Cleanup(func() {
		admin, err := sql.Open("pgx", URL())
		if err != nil {
			tb.Error(err)
			return
		}
		defer admin.Close()
		if _, err := admin.ExecContext(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			tb.Error(err)
		}
	})

	u, err := url.Parse(URL())
	if err != nil {
		tb.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}
