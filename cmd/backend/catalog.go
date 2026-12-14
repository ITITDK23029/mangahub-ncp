package main

import (
	"context"
	"log"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "mangahub/gen/catalogpb"
)

// Every call to the catalog service has a deadline, so a stopped catalog
// gives a bounded 503 error instead of a hang.
const catalogTimeout = 2 * time.Second

type mangaJSON struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

func toJSON(m *pb.Manga) mangaJSON {
	genres := m.GetGenres()
	if genres == nil {
		genres = []string{}
	}
	return mangaJSON{
		ID: m.GetId(), Title: m.GetTitle(), Author: m.GetAuthor(), Genres: genres,
		Status: m.GetStatus(), TotalChapters: m.GetTotalChapters(), Description: m.GetDescription(),
	}
}

// GET /api/manga?q=...  ->  gRPC SearchManga
func (a *app) searchManga(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), catalogTimeout)
	defer cancel()
	resp, err := a.catalog.SearchManga(ctx, &pb.SearchRequest{Query: c.Query("q")})
	if err != nil {
		respondCatalogError(c, err)
		return
	}
	out := make([]mangaJSON, 0, len(resp.GetManga()))
	for _, m := range resp.GetManga() {
		out = append(out, toJSON(m))
	}
	c.JSON(200, gin.H{"manga": out}) // no results = 200 with an empty list
}

// GET /api/manga/:id  ->  gRPC GetManga
func (a *app) getManga(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), catalogTimeout)
	defer cancel()
	m, err := a.catalog.GetManga(ctx, &pb.GetRequest{Id: c.Param("id")})
	if err != nil {
		respondCatalogError(c, err)
		return
	}
	c.JSON(200, toJSON(m))
}

// respondCatalogError maps gRPC status codes to HTTP statuses.
func respondCatalogError(c *gin.Context, err error) {
	switch status.Code(err) {
	case codes.NotFound:
		c.JSON(404, gin.H{"error": "manga not found"})
	case codes.InvalidArgument:
		c.JSON(400, gin.H{"error": status.Convert(err).Message()})
	case codes.Unavailable, codes.DeadlineExceeded:
		c.JSON(503, gin.H{"error": "catalog service unavailable"})
	default:
		log.Printf("catalog error: %v", err)
		c.JSON(500, gin.H{"error": "internal error"})
	}
}
