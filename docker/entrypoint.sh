#!/bin/sh
set -eu

if [ "${DB_DRIVER:-}" = "postgres" ]; then
	export PGPASSWORD="${DB_PASSWORD}"
	goose -dir="${MIGRATION_DIR}" postgres \
		"host=${DB_HOST} port=${DB_PORT:-5432} user=${DB_USER} dbname=${DB_NAME} sslmode=${DB_SSLMODE:-disable}" up
fi

exec "$@"
