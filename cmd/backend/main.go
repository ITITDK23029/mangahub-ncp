// Command backend is the MangaHub Gin backend: REST API, JWT auth and the
// gRPC client for the separate catalog service. TCP, UDP and WebSocket
// listeners are added in later steps.
package main

import (
	"log"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	pb "mangahub/gen/catalogpb"
)

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := getenv("BACKEND_ADDR", ":8080")
	dbPath := getenv("BACKEND_DB", "backend.db")
	catalogTarget := getenv("CATALOG_TARGET", "localhost:9092")

	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		log.Println("WARNING: JWT_SECRET is not set, using an insecure development secret")
		secret = "dev-secret-change-me"
	}

	db, err := openDB(dbPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	// grpc.NewClient does not connect immediately; calls fail fast with
	// "Unavailable" while the catalog service is down.
	conn, err := grpc.NewClient(catalogTarget, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatalf("catalog client: %v", err)
	}
	defer conn.Close()

	a := &app{db: db, catalog: pb.NewCatalogClient(conn), jwtSecret: []byte(secret)}
	log.Printf("backend listening on %s (catalog at %s, db %s)", addr, catalogTarget, dbPath)
	log.Fatal(a.routes().Run(addr))
}
