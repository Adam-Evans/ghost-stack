// Package db opens the Postgres database and applies embedded migrations.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// all: keeps the folder embeddable while it holds only .gitkeep.
//
//go:embed all:migrations
var migrations embed.FS

// Open connects to url (postgres://user:pass@host:5432/db?sslmode=require) and
// migrates it to the latest schema.
func Open(ctx context.Context, url string) (*sql.DB, error) {
	conn, err := sql.Open("pgx", url)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	// Postgres allows 100 connections by default, shared by every instance.
	// Recycling connections lets a managed failover's DNS change take effect.
	conn.SetMaxOpenConns(25)
	conn.SetMaxIdleConns(25)
	conn.SetConnMaxLifetime(5 * time.Minute)
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("connect db: %w", err)
	}
	if err := migrate(ctx, conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func migrate(ctx context.Context, conn *sql.DB) error {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	// Instances that start together would otherwise run the same migrations at
	// once; a Postgres advisory lock makes the rest wait for the first.
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, conn, sub, goose.WithSessionLocker(locker))
	if errors.Is(err, goose.ErrNoMigrations) {
		return nil // a fresh app with no tables yet
	}
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}

// Describe names the database for logs and the about page without its password.
func Describe(dbURL string) string {
	u, err := url.Parse(dbURL)
	if err != nil {
		return "postgres"
	}
	return u.Host + u.Path
}
