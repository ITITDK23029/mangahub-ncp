// Command catalog is the Manga Catalog Service: a separate gRPC process
// that owns the manga table in its own SQLite database.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	_ "modernc.org/sqlite"

	pb "mangahub/gen/catalogpb"
)

const schema = `
CREATE TABLE IF NOT EXISTS manga (
	id             TEXT PRIMARY KEY,
	title          TEXT NOT NULL,
	author         TEXT NOT NULL,
	genres         TEXT NOT NULL,
	status         TEXT NOT NULL,
	total_chapters INTEGER NOT NULL CHECK (total_chapters >= 0),
	description    TEXT NOT NULL
);`

type seedManga struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

type server struct {
	pb.UnimplementedCatalogServer
	db *sql.DB
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// openDB opens the SQLite file, creates the table and imports the seed
// file only when the table is empty (as the project specification asks).
func openDB(path, seedPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer, avoids "database is locked"
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM manga").Scan(&count); err != nil {
		return nil, err
	}
	if count == 0 {
		if err := importSeed(db, seedPath); err != nil {
			return nil, err
		}
	}
	return db, nil
}

func importSeed(db *sql.DB, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read seed file: %w", err)
	}
	var items []seedManga
	if err := json.Unmarshal(raw, &items); err != nil {
		return fmt.Errorf("parse seed file: %w", err)
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, m := range items {
		_, err := tx.Exec(
			`INSERT INTO manga (id, title, author, genres, status, total_chapters, description)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			m.ID, m.Title, m.Author, strings.Join(m.Genres, ","), m.Status, m.TotalChapters, m.Description)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

type scanner interface{ Scan(dest ...any) error }

func scanManga(s scanner) (*pb.Manga, error) {
	var m pb.Manga
	var genres string
	if err := s.Scan(&m.Id, &m.Title, &m.Author, &genres, &m.Status, &m.TotalChapters, &m.Description); err != nil {
		return nil, err
	}
	if genres != "" {
		m.Genres = strings.Split(genres, ",")
	}
	return &m, nil
}

const selectCols = `SELECT id, title, author, genres, status, total_chapters, description FROM manga`

func (s *server) SearchManga(ctx context.Context, req *pb.SearchRequest) (*pb.SearchResponse, error) {
	q := "%" + strings.TrimSpace(req.GetQuery()) + "%"
	rows, err := s.db.QueryContext(ctx,
		selectCols+` WHERE title LIKE ? OR author LIKE ? ORDER BY title LIMIT 50`, q, q)
	if err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	defer rows.Close()
	resp := &pb.SearchResponse{}
	for rows.Next() {
		m, err := scanManga(rows)
		if err != nil {
			return nil, status.Error(codes.Internal, "database error")
		}
		resp.Manga = append(resp.Manga, m)
	}
	return resp, rows.Err() // no results = empty list, not an error
}

func (s *server) GetManga(ctx context.Context, req *pb.GetRequest) (*pb.Manga, error) {
	if strings.TrimSpace(req.GetId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "id is required")
	}
	m, err := scanManga(s.db.QueryRowContext(ctx, selectCols+` WHERE id = ?`, req.GetId()))
	if err == sql.ErrNoRows {
		return nil, status.Errorf(codes.NotFound, "manga %q not found", req.GetId())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	return m, nil
}

// UpdateChapters sets a new (higher or equal) total chapter count. The backend
// calls it when an admin triggers a chapter release.
func (s *server) UpdateChapters(ctx context.Context, req *pb.UpdateChaptersRequest) (*pb.Manga, error) {
	if strings.TrimSpace(req.GetId()) == "" {
		return nil, status.Error(codes.InvalidArgument, "id is required")
	}
	if req.GetTotalChapters() < 0 {
		return nil, status.Error(codes.InvalidArgument, "total_chapters must not be negative")
	}
	current, err := s.GetManga(ctx, &pb.GetRequest{Id: req.GetId()})
	if err != nil {
		return nil, err
	}
	if req.GetTotalChapters() < current.TotalChapters {
		return nil, status.Errorf(codes.InvalidArgument,
			"total_chapters %d is lower than the current %d", req.GetTotalChapters(), current.TotalChapters)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE manga SET total_chapters = ? WHERE id = ?`, req.GetTotalChapters(), req.GetId()); err != nil {
		return nil, status.Error(codes.Internal, "database error")
	}
	return s.GetManga(ctx, &pb.GetRequest{Id: req.GetId()})
}

func main() {
	addr := getenv("CATALOG_ADDR", ":9092")
	dbPath := getenv("CATALOG_DB", "catalog.db")
	seedPath := getenv("CATALOG_SEED", "data/manga_seed.json")

	db, err := openDB(dbPath, seedPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer db.Close()

	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen on %s: %v", addr, err)
	}
	grpcServer := grpc.NewServer()
	pb.RegisterCatalogServer(grpcServer, &server{db: db})
	reflection.Register(grpcServer) // lets grpcurl list and call the RPCs

	log.Printf("catalog gRPC service listening on %s (db: %s)", addr, dbPath)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("serve: %v", err)
	}
}
