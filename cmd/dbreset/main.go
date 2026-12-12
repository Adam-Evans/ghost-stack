// Command dbreset drops and recreates a local development database, for e2e runs
// and after task strip-demos. It refuses any host but this machine, so a
// production DATABASE_URL can't be wiped by accident.
//
//	go run ./cmd/dbreset [url]   (default $DATABASE_URL, then the dev default)
package main

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/Adam-Evans/ghost-stack/internal/config"
)

func main() {
	target := config.Load(os.Getenv).DatabaseURL
	if len(os.Args) > 1 {
		target = os.Args[1]
	}
	if err := reset(context.Background(), target); err != nil {
		fmt.Fprintln(os.Stderr, "dbreset:", err)
		os.Exit(1)
	}
}

func reset(ctx context.Context, target string) error {
	u, err := url.Parse(target)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname()) {
		return fmt.Errorf("refusing to reset a database on %s: only local databases", u.Hostname())
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" || name == "postgres" {
		return fmt.Errorf("refusing to reset %q", name)
	}
	admin := *u
	admin.Path = "/postgres"
	conn, err := sql.Open("pgx", admin.String())
	if err != nil {
		return err
	}
	defer conn.Close()
	id := pgx.Identifier{name}.Sanitize()
	if _, err := conn.ExecContext(ctx, "DROP DATABASE IF EXISTS "+id+" WITH (FORCE)"); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "CREATE DATABASE "+id); err != nil {
		return err
	}
	fmt.Println("reset", net.JoinHostPort(u.Hostname(), u.Port())+"/"+name)
	return nil
}
