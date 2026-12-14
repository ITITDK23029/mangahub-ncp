# MangaHub (rebuild)

Work in progress.

- Step 1: gRPC Catalog Service (`cmd/catalog`)
- Step 2: Gin backend with register/login (JWT) and catalog search through gRPC (`cmd/backend`)
- Step 3: personal library and reading progress (`/api/library`)

```
go run ./cmd/catalog     # gRPC catalog on :9092 (SQLite file catalog.db)
go run ./cmd/backend     # Gin backend on :8080 (SQLite file backend.db)
go test ./...
```
