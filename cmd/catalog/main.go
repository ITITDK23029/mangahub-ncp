package main

import (
	"context"
	"database/sql"
	_ "embed"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"log"
	"mangahub/pb"
	"mangahub/shared"
	"net"
	"strings"
)

//go:embed seed.txt
var seed string

type catalog struct {
	pb.UnimplementedCatalogServer
	db *sql.DB
}

func open(file string) *catalog {
	d := shared.DB(file, "CREATE TABLE IF NOT EXISTS manga(id TEXT PRIMARY KEY,title TEXT,author TEXT,genres TEXT,status TEXT,total_chapters INTEGER,description TEXT)")
	tx, e := d.Begin()
	shared.Must(e)
	defer tx.Rollback()
	var n int
	shared.Must(tx.QueryRow("SELECT count(*) FROM manga").Scan(&n))
	if n == 0 {
		for i, line := range strings.Split(strings.TrimSpace(seed), "\n") {
			f := strings.Split(line, "|")
			id := strings.ToLower(strings.ReplaceAll(f[0], " ", "-"))
			_, e = tx.Exec("INSERT INTO manga VALUES(?,?,?,?,?,?,?)", id, f[0], f[1], f[2], "Ongoing", 20+i, f[3])
			shared.Must(e)
		}
	}
	shared.Must(tx.Commit())
	return &catalog{db: d}
}
func scan(row interface{ Scan(...any) error }) (*pb.Manga, error) {
	m := new(pb.Manga)
	e := row.Scan(&m.Id, &m.Title, &m.Author, &m.Genres, &m.Status, &m.TotalChapters, &m.Description)
	if e == sql.ErrNoRows {
		return nil, status.Error(codes.NotFound, "Unknown manga")
	}
	if e != nil {
		return nil, status.Error(codes.Internal, "Catalog read failed")
	}
	return m, nil
}
func (c *catalog) SearchManga(ctx context.Context, q *pb.Query) (*pb.Results, error) {
	rows, e := c.db.QueryContext(ctx, "SELECT * FROM manga WHERE instr(lower(title),lower(?))>0 ORDER BY title", q.Q)
	if e != nil {
		return nil, status.Error(codes.Internal, "Search failed")
	}
	defer rows.Close()
	out := new(pb.Results)
	for rows.Next() {
		m, e := scan(rows)
		if e != nil {
			return nil, e
		}
		out.Items = append(out.Items, m)
	}
	return out, rows.Err()
}
func (c *catalog) GetManga(ctx context.Context, q *pb.Query) (*pb.Manga, error) {
	return scan(c.db.QueryRowContext(ctx, "SELECT * FROM manga WHERE id=?", q.Id))
}
func (c *catalog) UpdateChapters(ctx context.Context, q *pb.Query) (*pb.Manga, error) {
	if q.Increment != 1 {
		return nil, status.Error(codes.InvalidArgument, "Release one chapter at a time")
	}
	return scan(c.db.QueryRowContext(ctx, "UPDATE manga SET total_chapters=total_chapters+1 WHERE id=? RETURNING *", q.Id))
}
func main() {
	l, e := net.Listen("tcp", shared.RPC)
	shared.Must(e)
	s := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, r any, i *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		log.Print(i.FullMethod)
		return h(ctx, r)
	}))
	pb.RegisterCatalogServer(s, open(shared.Env("CATALOG_DB", "catalog.db")))
	log.Print(l.Addr())
	shared.Must(s.Serve(l))
}
