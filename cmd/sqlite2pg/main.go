// Command sqlite2pg copies an app's SQLite database into Postgres, once, when
// moving an existing deployment. Stop the app first so nothing writes during the
// copy, then start it on Postgres. See docs/postgres.md.
//
//	sqlite2pg -from /var/lib/app/app.db -to "postgres://app:...@host:5432/app"
//
// The target is migrated to the latest schema and must be empty; the SQLite file
// must be at the same migration version (run the old binary once to be sure).
// Everything is copied in one transaction, so a failure leaves the target empty.
package main

import (
	"cmp"
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/Adam-Evans/ghost-stack/internal/db"
)

func main() {
	from := flag.String("from", "", "SQLite database file")
	to := flag.String("to", os.Getenv("DATABASE_URL"), "Postgres URL (default $DATABASE_URL)")
	flag.Parse()
	if *from == "" || *to == "" {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(context.Background(), *from, *to); err != nil {
		fmt.Fprintln(os.Stderr, "sqlite2pg:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, from, to string) error {
	if _, err := os.Stat(from); err != nil {
		return err
	}
	src, err := sql.Open("sqlite", "file:"+from+"?mode=ro")
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := db.Open(ctx, to)
	if err != nil {
		return err
	}
	defer dst.Close()

	var srcVer, dstVer int64
	if err := src.QueryRowContext(ctx, "SELECT max(version_id) FROM goose_db_version WHERE is_applied").Scan(&srcVer); err != nil {
		return fmt.Errorf("read SQLite migration version: %w", err)
	}
	if err := dst.QueryRowContext(ctx, "SELECT max(version_id) FROM goose_db_version WHERE is_applied").Scan(&dstVer); err != nil {
		return err
	}
	// Postgres-only migrations (shared auth state) come after SQLite's last one.
	if srcVer > dstVer {
		return fmt.Errorf("SQLite is at migration %d but this build only knows %d", srcVer, dstVer)
	}

	tables, err := tablesInOrder(ctx, dst)
	if err != nil {
		return err
	}
	srcTables, err := sqliteTables(ctx, src)
	if err != nil {
		return err
	}

	conn, err := dst.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return conn.Raw(func(driverConn any) error {
		return copyAll(ctx, src, driverConn.(*stdlib.Conn).Conn(), tables, srcTables)
	})
}

func copyAll(ctx context.Context, src *sql.DB, pg *pgx.Conn, tables, srcTables []string) error {
	tx, err := pg.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	start := time.Now()
	total := 0
	for _, t := range tables {
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{t}.Sanitize()).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("target table %s already has %d rows; sqlite2pg only fills an empty database", t, n)
		}
		if !slices.Contains(srcTables, t) {
			continue // new in Postgres, e.g. auth_flows
		}
		copied, err := copyTable(ctx, src, tx, t)
		if err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
		fmt.Printf("%-14s %8d rows\n", t, copied)
		total += copied
	}
	if err := resetIdentities(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("copied %d rows in %s\n", total, time.Since(start).Round(time.Millisecond))
	return nil
}

type column struct{ name, typ string }

func copyTable(ctx context.Context, src *sql.DB, tx pgx.Tx, table string) (int, error) {
	cols, err := pgColumns(ctx, tx, table)
	if err != nil {
		return 0, err
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = c.name
	}
	rows, err := src.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %q", `"`+strings.Join(names, `","`)+`"`, table))
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	// Rows stream straight into COPY, so memory stays flat however big the table.
	var scanErr error
	n, err := tx.CopyFrom(ctx, pgx.Identifier{table}, names, pgx.CopyFromFunc(func() ([]any, error) {
		if !rows.Next() {
			return nil, rows.Err()
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if scanErr = rows.Scan(ptrs...); scanErr != nil {
			return nil, scanErr
		}
		for i, c := range cols {
			vals[i] = convert(vals[i], c.typ)
		}
		return vals, nil
	}))
	return int(n), cmp.Or(scanErr, err)
}

// convert bridges SQLite's loose types: booleans are stored as 0/1, and text and
// blobs can come back as either Go type.
func convert(v any, pgType string) any {
	switch pgType {
	case "boolean":
		if n, ok := v.(int64); ok {
			return n != 0
		}
	case "bytea":
		if s, ok := v.(string); ok {
			return []byte(s)
		}
	case "text", "citext":
		if b, ok := v.([]byte); ok {
			return string(b)
		}
	}
	return v
}

func pgColumns(ctx context.Context, tx pgx.Tx, table string) ([]column, error) {
	rows, err := tx.Query(ctx, `SELECT a.attname, format_type(a.atttypid, NULL)
		FROM pg_attribute a WHERE a.attrelid = $1::regclass AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attnum`, table)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (column, error) {
		var c column
		return c, r.Scan(&c.name, &c.typ)
	})
}

// tablesInOrder lists the app's tables with every table after the ones its
// foreign keys point at, so rows can be inserted without disabling checks.
func tablesInOrder(ctx context.Context, conn *sql.DB) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT c.relname,
		coalesce((SELECT string_agg(f.confrelid::regclass::text, ',') FROM pg_constraint f
		          WHERE f.conrelid = c.oid AND f.contype = 'f' AND f.confrelid <> c.oid), '')
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind = 'r' AND c.relname <> 'goose_db_version'
		ORDER BY c.relname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	deps := map[string][]string{}
	var names []string
	for rows.Next() {
		var name, refs string
		if err := rows.Scan(&name, &refs); err != nil {
			return nil, err
		}
		names = append(names, name)
		if refs != "" {
			deps[name] = strings.Split(refs, ",")
		}
	}
	var order []string
	done := map[string]bool{}
	var visit func(string, int) error
	visit = func(t string, depth int) error {
		if done[t] {
			return nil
		}
		if depth > len(names) {
			return fmt.Errorf("foreign keys form a cycle at %s", t)
		}
		for _, d := range deps[t] {
			if err := visit(d, depth+1); err != nil {
				return err
			}
		}
		done[t] = true
		order = append(order, t)
		return nil
	}
	for _, t := range names {
		if err := visit(t, 0); err != nil {
			return nil, err
		}
	}
	return order, rows.Err()
}

func sqliteTables(ctx context.Context, conn *sql.DB) ([]string, error) {
	rows, err := conn.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// resetIdentities moves each identity sequence past the copied ids, so the next
// row Postgres numbers doesn't collide with an imported one.
func resetIdentities(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT table_name, column_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND is_identity = 'YES'`)
	if err != nil {
		return err
	}
	type idcol struct{ table, col string }
	cols, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (idcol, error) {
		var c idcol
		return c, r.Scan(&c.table, &c.col)
	})
	if err != nil {
		return err
	}
	for _, c := range cols {
		t, col := pgx.Identifier{c.table}.Sanitize(), pgx.Identifier{c.col}.Sanitize()
		q := fmt.Sprintf("SELECT setval(pg_get_serial_sequence($1, $2), coalesce(max(%s), 0) + 1, false) FROM %s", col, t)
		if _, err := tx.Exec(ctx, q, c.table, c.col); err != nil {
			return fmt.Errorf("reset %s.%s: %w", c.table, c.col, err)
		}
	}
	return nil
}
