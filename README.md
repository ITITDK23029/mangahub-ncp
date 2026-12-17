# MangaHub · IT096IIU

Use Go 1.25+, CGO enabled, a C compiler (gcc), OpenSSL, curl, a Bash shell, and a terminal of at least 100 × 26 characters. SQLite is compiled by go-sqlite3. Generated Protobuf code is included. No Redis, external catalog or database server is needed.

Use a fresh project directory. Run each block from the extracted project root in a separate terminal. Allow network access for the first Go module download.

**1 · Catalog**
```sh
go run ./cmd/catalog
```

**2 · Backend** (leave this shell open for the release command)
```sh
export ADMIN_KEY="$(openssl rand -hex 24)"
go build -o ./backend ./cmd/backend
release_chapter() { curl -X POST -H "X-Admin-Key: $ADMIN_KEY" http://127.0.0.1:8080/api/admin/manga/after-rain/release; }
./backend &
backend_pid=$!
```

**3 · Client** (repeat in two more terminals)
```sh
go run ./cmd/tui
```

No accounts are preloaded. Register a demo user with 3–32 ASCII letters, digits, underscores or hyphens and an 8–72 byte password. Choose Login. Log in separately under the same name in B. Register another user in C. Use Tab, Shift+Tab, arrows and Enter. Ctrl+C exits.

- F1 · Tab to search, Enter to search or inspect a title, Ctrl+A to add. Try After Rain.
- F2 · Enter to edit, Tab through chapter, status and Save. Keep B and C on F2 to check private updates.
- F3 · Tab to Join, Enter, then type and press Enter. Use general in A/B and books in C. Room names follow username rules.
- F4 · Subscribe in A/B. Leave C unsubscribed. Wait for acknowledgements. Run `release_chapter` in terminal 2.
- F5 · Check connections. After restarting the backend, restart clients, log in and resubscribe.

Stop the backend with `kill "$backend_pid"` in terminal 2. Stop the catalog with Ctrl+C. Search while it is down to see HTTP 503.

Defaults are loopback HTTP/WS 8080, TCP 9090, UDP 9091 and gRPC 9092. Export matching addresses in every terminal. Users and catalog persist in users.db and catalog.db. Seed data loads once. Use only on a trusted local machine. Transport is plaintext, gRPC assumes local trust, chat has no history and UDP may lose packets. Login expires after eight hours.

Run `go test -count=1 ./...` or `MH_RACE=1 go test -race -count=1 -v ./...` on supported platforms. Integration tests build temporary services and use isolated databases and ephemeral loopback ports.

## Rehearsal and configuration

1. Try an incorrect password and check for 401. After login search for `rain`, inspect After Rain, and add it.
2. Set the status to reading and save chapter 5. Open F2 in B and C. Save chapter 12 in A. Only B should receive the update over TCP.
3. Subscribe A and B. Subscribe C and then unsubscribe it. Wait for each acknowledgement before running `release_chapter`. On a fresh catalog the new total is 21.
4. Send a message from A to B in general. C in books should see none. Exit B and send again.
5. Stop terminal 1 with Ctrl+C and search for rain to observe 503. Repeat the catalog command, allow a few seconds for reconnection and retry the search.
6. Stop and restart only the backend using the terminal 2 commands above. Restart the clients and log in. Verify chapter 12 survived. Saving 22 against a total of 21 should return 400.

Optional shell settings follow the defaults below. The backend generates a temporary signing key unless JWT_SECRET is set to at least 32 bytes. ADMIN_KEY must be set to enable releases. Keep both values private.

```sh
export HTTP_ADDR=127.0.0.1:8080 TCP_ADDR=127.0.0.1:9090
export UDP_ADDR=127.0.0.1:9091 RPC_ADDR=127.0.0.1:9092
export USER_DB=users.db CATALOG_DB=catalog.db
```
