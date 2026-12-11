#!/bin/sh
# Ship a build to a VPS: deploy/vps/deploy.sh user@host [arch]
# Uploads beside the live binary, swaps it in, restarts, and puts the previous
# binary back if the health check fails. The first run also installs the unit.
set -eu
host=$1
arch=${2:-amd64}
cd "$(dirname "$0")/../.."

GOOS=linux GOARCH=$arch task build
scp -q bin/app deploy/vps/app.service "$host:/tmp/"
ssh "$host" 'set -eu
	sudo install -m 0644 /tmp/app.service /etc/systemd/system/app.service
	sudo systemctl daemon-reload
	if [ -f /usr/local/bin/app ]; then sudo cp /usr/local/bin/app /usr/local/bin/app.previous; fi
	sudo install -m 0755 /tmp/app /usr/local/bin/app.new
	sudo mv /usr/local/bin/app.new /usr/local/bin/app
	sudo systemctl enable --quiet app
	sudo systemctl restart app
	for i in 1 2 3 4 5 6 7 8 9 10; do
		if ADDR=127.0.0.1:8080 /usr/local/bin/app healthcheck 2>/dev/null; then echo healthy; exit 0; fi
		sleep 1
	done
	echo "unhealthy: restoring the previous binary" >&2
	if [ -f /usr/local/bin/app.previous ]; then sudo mv /usr/local/bin/app.previous /usr/local/bin/app; sudo systemctl restart app; fi
	exit 1'
