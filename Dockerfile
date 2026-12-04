FROM node:22-alpine AS assets

WORKDIR /src
COPY package*.json ./
RUN npm ci
COPY . .
RUN npx tailwindcss -i app/assets/app.css -o public/assets/styles.css \
    && npx esbuild app/assets/index.js --bundle --outdir=public/assets

FROM golang:1.27-alpine AS build

WORKDIR /src
RUN go install github.com/a-h/templ/cmd/templ@v0.3.1118 \
    && go install github.com/pressly/goose/v3/cmd/goose@v3.24.1
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=assets /src/public/assets/ ./public/assets/
RUN templ generate \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/manga-hub ./cmd/app \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/importer ./cmd/import

FROM alpine:3.22

RUN apk add --no-cache ca-certificates \
    && addgroup -S app \
    && adduser -S -G app app
WORKDIR /app
COPY --from=build /out/manga-hub ./manga-hub
COPY --from=build /out/importer ./importer
COPY --from=build /go/bin/goose /usr/local/bin/goose
COPY app/db/migrations/postgres ./app/db/migrations/postgres
COPY docker/entrypoint.sh ./entrypoint.sh
RUN chmod 755 ./entrypoint.sh \
    && mkdir -p /covers \
    && chown -R app:app /app /covers
USER app
EXPOSE 3000
ENTRYPOINT ["/app/entrypoint.sh"]
CMD ["/app/manga-hub"]
