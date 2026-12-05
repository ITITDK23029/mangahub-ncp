# MangaHub

A manga catalogue web app built with Go. Browse and search about 100 titles imported from the MangaDex API, open a detail page, create an account, and keep a personal reading list. The whole stack runs in Docker Compose behind Nginx.

Course project for IT096IU (Network Centric Programming), HCMIU.
Author: NguyenDucToan (ITITDK23029)

## Features

- Manga list with portrait covers, click-to-expand descriptions, and a footer credit to MangaDex
- Search by title or author (navbar search box)
- Detail page for each manga
- Sign up, log in, log out (SuperKit auth plugin)
- Personal reading list: add and remove manga, view it at `/my-list`
- MangaDex importer that fetches metadata and downloads covers to the server (covers are served by us, not hotlinked)
- Redis cache for the manga list (5-minute TTL, cleared when the importer changes data)
- Production setup: Docker Compose, Nginx reverse proxy, health checks, deploy script with rollback

## Tech stack

| Layer | Technology |
|---|---|
| Language / web | Go, [SuperKit](https://github.com/anthdm/superkit) (MIT), chi router, [templ](https://templ.guide) views |
| Styling | Tailwind CSS, esbuild |
| Database | SQLite for local development, PostgreSQL 17 in Docker |
| ORM / migrations | Gorm, goose |
| Cache | Redis 7 |
| Front door | Nginx (reverse proxy, serves covers) |
| Packaging | Docker (multi-stage image), Docker Compose |

## Architecture (Docker)

```
Browser -> Nginx (:8080) -> app (Go, :3000) -> PostgreSQL
                                           -> Redis
                 Nginx also serves /public/covers/ from a shared volume
```

Only Nginx publishes a port to the host. The app, database and Redis are reachable only on the Compose network.

## Run it with Docker (recommended)

Requirements: Docker Desktop (Engine running).

1. Create a `.env` file in the project root with at least:
   ```
   POSTGRES_PASSWORD=choose_a_throwaway_password
   SUPERKIT_SECRET=a_random_string_of_32_or_more_characters
   ```
2. Build and start:
   ```
   docker compose up -d --build
   docker compose ps
   ```
   Wait until `db`, `redis` and `app` are healthy.
3. Import the manga data and covers (about a minute, rate-limited to respect the MangaDex API):
   ```
   docker compose exec app /app/importer
   ```
4. Open http://localhost:8080/manga

Stop everything with `docker compose down` (add `-v` to also delete the database and covers).

## Run it locally (development)

Requirements: Go, Node.js, Git, and `templ` (`go install github.com/a-h/templ/cmd/templ@latest`).

```
npm install
make db-up            # applies SQLite migrations
templ generate
go run ./cmd/import   # optional: fill the database from MangaDex
go run ./cmd/app
```

Open http://localhost:3000/manga. For development you can set `SUPERKIT_AUTH_SKIP_VERIFY=true` in `.env` so new accounts can log in without email verification.

## Production deploy script

`deploy.sh` backs up the current image, builds the new one, starts the stack with `docker-compose.prod.yml` (resource limits, restart policies, log rotation), checks the health URL, and rolls back to the previous image if the check fails.

Run it with Git Bash or any bash shell:

```
bash ./deploy.sh
```

Test the rollback by pointing the health check at a URL that fails:

```
HEALTH_URL=http://localhost:8080/nope bash ./deploy.sh
```

## Project layout

```
app/
  handlers/      HTTP handlers (manga list, detail, reading list)
  views/         templ views and layouts
  db/            Gorm models and migrations (SQLite in migrations/, PostgreSQL in migrations/postgres/)
  cache/         Redis helper
  routes.go      route definitions
cmd/
  app/           web server entry point
  import/        MangaDex importer
plugins/auth/    SuperKit authentication plugin
docker/          entrypoint.sh and nginx.conf
Dockerfile
docker-compose.yml
docker-compose.prod.yml
deploy.sh
```

## Data source and credits

- Manga metadata and cover art come from the [MangaDex API](https://api.mangadex.org/docs/). Titles and artwork belong to their creators and scanlation groups. MangaDex is credited in the site footer, and covers are downloaded and served from this project rather than hotlinked.
- Built on [SuperKit](https://github.com/anthdm/superkit) (MIT license).

## Known limitations

- Email verification cannot send real emails in this setup. In Docker the verification bypass is off by default, so accounts need `SUPERKIT_AUTH_SKIP_VERIFY=true` set in the app's environment to log in during a demo.
- The importer loads about 100 popular titles once. It is not a continuous sync.
- Search uses a simple `LIKE` query, not full-text search.
