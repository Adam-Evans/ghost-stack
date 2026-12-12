#!/bin/sh
# Deletes the welcome page and every demo, leaving a starter home page.
# Demo files are listed below; demo code inside shared files sits between
# "demo:start" and "demo:end" comment markers, and "demo:replace <line>"
# becomes <line>. Everything is regenerated and tested at the end.
set -eu
cd "$(dirname "$0")/.."

rm -rf internal/todo internal/traffic internal/ops
for f in welcome todos traffic ops architecture; do
	rm -f "internal/view/$f.templ" "internal/view/${f}_templ.go"
done
for f in welcome todos traffic ops; do
	rm -f "internal/web/$f.go" "internal/web/${f}_test.go"
done
rm -f internal/db/migrations/00001_todos.sql e2e/demos.mjs

# The dev database already holds the demo tables and migration version 1, which
# your own first migration would collide with.
rm -f data/app.db data/app.db-wal data/app.db-shm

files=$(grep -rlE '(//|#|--|<!--) demo:(start|replace)' \
	--exclude-dir=.git --exclude-dir=node_modules --exclude-dir=bin --exclude-dir=scripts . || true)
for f in $files; do
	perl -0pi -e 's{^[ \t]*(?://|#|--|<!--) demo:start.*?demo:end[^\n]*\n}{}gms; s{^([ \t]*)(?://|#|--) demo:replace (.*)$}{$1$2}gm' "$f"
done

rm -f internal/store/*.go internal/api/todos.go internal/api/todos_test.go
go tool ogen --target internal/api/oas --package oas --clean api/openapi.yaml 2>/dev/null
go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate
go tool templ generate >/dev/null
gofmt -w cmd internal assets
task css >/dev/null

rm -f scripts/strip-demos.sh
rmdir scripts 2>/dev/null || true

# The demos' words go with them.
go test ./internal/i18n -run TestCataloguesAreComplete -args -prune >/dev/null

go vet ./...
go test ./...
echo "Demos removed. Run 'task dev' and open http://localhost:7331 to see your starter home page."
