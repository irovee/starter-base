#!/bin/sh
set -eu

ACTION="${1:-}"
MIGRATIONS_DIR="${MIGRATIONS_DIR:-}"
DB_DSN="${DB_DSN:-}"
VERSION="${VERSION:-}"
NAME="${NAME:-}"
DOCKER_RUN_OPTS="${DOCKER_RUN_OPTS:-}"
MIGRATE_LOG_FILE="${MIGRATE_LOG_FILE:-}"

if [ -n "${MIGRATE_VERBOSE:-}" ]; then
	set -x
fi

if [ -z "$ACTION" ]; then
	echo "usage: migrate.sh <up|down|force|create>" >&2
	exit 1
fi

if [ -z "$MIGRATIONS_DIR" ]; then
	MIGRATIONS_DIR="$(pwd)/migrations"
fi

MIGRATE_ARGS="${MIGRATE_ARGS:-}"
if [ -n "${MIGRATE_VERBOSE:-}" ]; then
	MIGRATE_ARGS="$MIGRATE_ARGS -verbose"
fi

echo "migrate.sh: action=$ACTION"
echo "migrate.sh: migrations_dir=$MIGRATIONS_DIR"
if [ -n "$MIGRATE_ARGS" ]; then
	echo "migrate.sh: migrate_args=$MIGRATE_ARGS"
fi
if [ -n "$DOCKER_RUN_OPTS" ]; then
	echo "migrate.sh: docker_run_opts=$DOCKER_RUN_OPTS"
fi
if [ -n "$MIGRATE_LOG_FILE" ]; then
	echo "migrate.sh: log_file=$MIGRATE_LOG_FILE"
fi

run_docker() {
	if [ -n "$MIGRATE_LOG_FILE" ]; then
		migration_output="$(mktemp "${TMPDIR:-/tmp}/monkgen-migrate.XXXXXX")"
		trap 'rm -f "$migration_output"' EXIT HUP INT TERM
		set +e
		docker run --rm $DOCKER_RUN_OPTS \
			-v "$MIGRATIONS_DIR:/migrations" \
			migrate/migrate:v4.17.1 \
			"$@" >"$migration_output" 2>&1
		migration_status=$?
		set -e
		tee -a "$MIGRATE_LOG_FILE" <"$migration_output"
		rm -f "$migration_output"
		trap - EXIT HUP INT TERM
		return "$migration_status"
	else
		docker run --rm $DOCKER_RUN_OPTS \
			-v "$MIGRATIONS_DIR:/migrations" \
			migrate/migrate:v4.17.1 \
			"$@"
	fi
}

case "$ACTION" in
	up)
		if [ -z "$DB_DSN" ]; then
			echo "DB_DSN is required: DB_DSN=postgres://... $0 up" >&2
			exit 1
		fi
		echo "migrate.sh: applying up migrations"
		run_docker -path /migrations -database "$DB_DSN" $MIGRATE_ARGS up
		;;
	down)
		if [ -z "$DB_DSN" ]; then
			echo "DB_DSN is required: DB_DSN=postgres://... $0 down" >&2
			exit 1
		fi
		echo "migrate.sh: rolling back 1 migration"
		run_docker -path /migrations -database "$DB_DSN" $MIGRATE_ARGS down 1
		;;
	force)
		if [ -z "$DB_DSN" ]; then
			echo "DB_DSN is required: DB_DSN=postgres://... $0 force" >&2
			exit 1
		fi
		if [ -z "$VERSION" ]; then
			echo "VERSION is required: VERSION=1 $0 force" >&2
			exit 1
		fi
		echo "migrate.sh: forcing version=$VERSION"
		run_docker -path /migrations -database "$DB_DSN" $MIGRATE_ARGS force "$VERSION"
		;;
	create)
		if [ -z "$NAME" ]; then
			echo "NAME is required: NAME=add_table $0 create" >&2
			exit 1
		fi
		echo "migrate.sh: creating migration name=$NAME"
		run_docker create -ext sql -dir /migrations -seq "$NAME"
		;;
	*)
		echo "unknown action: $ACTION" >&2
		exit 1
		;;
esac
