#!/bin/bash
set -e

COMPOSE="docker compose -f docker-compose.yml -f docker-compose.prod.yml"
IMAGE="manga-hub-app"
HEALTH_URL="${HEALTH_URL:-http://localhost:8080/manga}"
TRIES=15

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; NC='\033[0m'
say()  { echo -e "${GREEN}✓ $1${NC}"; }
warn() { echo -e "${YELLOW}! $1${NC}"; }
fail() { echo -e "${RED}✗ $1${NC}"; }

check_docker() {
  docker info >/dev/null 2>&1 || { fail "Docker is not running"; exit 1; }
  say "Docker is running"
}

backup_images() {
  if docker image inspect "$IMAGE:latest" >/dev/null 2>&1; then
    BACKUP_IMAGE_ID=$(docker image inspect "$IMAGE:latest" --format '{{.Id}}')
    docker tag "$BACKUP_IMAGE_ID" "$IMAGE:previous"
    HAVE_BACKUP=1
    say "Images backed up ($IMAGE:previous)"
  else
    HAVE_BACKUP=0
    BACKUP_IMAGE_ID=
    warn "No previous image, first deploy"
  fi
}

build_images() {
  $COMPOSE build
  say "Images built successfully"
}

deploy_services() {
  $COMPOSE up -d
  $COMPOSE restart nginx
  say "Services started"
}

health_probe() {
  if command -v curl.exe >/dev/null 2>&1; then
    curl.exe -4 -fsS "$HEALTH_URL" >/dev/null 2>&1
  else
    curl -4 -fsS "$HEALTH_URL" >/dev/null 2>&1
  fi
}

health_check() {
  for i in $(seq 1 $TRIES); do
    if health_probe; then
      say "Health check passed"
      return 0
    fi
    warn "Health check $i/$TRIES failed, waiting..."
    sleep 3
  done
  return 1
}

rollback() {
  fail "Deployment failed, rolling back"
  if [ "$HAVE_BACKUP" = "1" ]; then
    docker tag "$BACKUP_IMAGE_ID" "$IMAGE:latest"
    $COMPOSE up -d --no-build --force-recreate app
    $COMPOSE restart nginx
    say "Rolled back to previous version"
  else
    warn "No previous version to roll back to"
  fi
}

show_status() {
  echo "=== Service Status ==="
  $COMPOSE ps
}

echo "=== MangaHub Deployment ==="
check_docker
backup_images
build_images
deploy_services
if health_check; then
  say "Deployment successful"
  show_status
else
  rollback
  show_status
  exit 1
fi
