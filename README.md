# mangahub-ncp

## Docker stack

The Docker Compose stack runs the production app behind Nginx, with PostgreSQL and Redis services. Redis is provisioned for the upcoming cache integration; the app does not use it yet.

Set `POSTGRES_PASSWORD` and `SUPERKIT_SECRET` in `.env` before starting the stack. `SUPERKIT_SECRET` must be at least 32 characters. The local `.env` currently enables `SUPERKIT_AUTH_SKIP_VERIFY` for demo sign-in; this is documented in `SECURITY-REVIEW.md`. Docker Compose always disables the verification bypass. Email verification delivery must be configured before production signups can complete.

Start the stack with:

```sh
docker compose up --build
```

Open the app at `http://localhost:8080`. The app container applies the PostgreSQL migrations before starting the server.