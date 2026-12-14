package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"

	pb "mangahub/gen/catalogpb"
)

var validStatuses = map[string]bool{"plan-to-read": true, "reading": true, "completed": true}

type libraryEntry struct {
	MangaID        string `json:"manga_id"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	CurrentChapter int64  `json:"current_chapter"`
	TotalChapters  int32  `json:"total_chapters"`
	Version        int64  `json:"version"`
	UpdatedAt      string `json:"updated_at"`
}

// fetchManga asks the catalog service for one manga. On failure it writes the
// HTTP error (404, 503, ...) itself and returns ok=false.
func (a *app) fetchManga(c *gin.Context, id string) (*pb.Manga, bool) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), catalogTimeout)
	defer cancel()
	m, err := a.catalog.GetManga(ctx, &pb.GetRequest{Id: id})
	if err != nil {
		respondCatalogError(c, err)
		return nil, false
	}
	return m, true
}

func (a *app) getEntry(ctx context.Context, userID int64, mangaID string) (libraryEntry, error) {
	var e libraryEntry
	err := a.db.QueryRowContext(ctx,
		`SELECT manga_id, status, current_chapter, version, updated_at
		 FROM user_library WHERE user_id = ? AND manga_id = ?`, userID, mangaID).
		Scan(&e.MangaID, &e.Status, &e.CurrentChapter, &e.Version, &e.UpdatedAt)
	return e, err
}

// GET /api/library: only the logged-in user's rows (user id comes from the token).
func (a *app) listLibrary(c *gin.Context) {
	userID := c.GetInt64("userID")
	rows, err := a.db.QueryContext(c.Request.Context(),
		`SELECT manga_id, status, current_chapter, version, updated_at
		 FROM user_library WHERE user_id = ? ORDER BY updated_at DESC, manga_id`, userID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	entries := []libraryEntry{}
	for rows.Next() {
		var e libraryEntry
		if err := rows.Scan(&e.MangaID, &e.Status, &e.CurrentChapter, &e.Version, &e.UpdatedAt); err != nil {
			rows.Close()
			c.JSON(500, gin.H{"error": "database error"})
			return
		}
		entries = append(entries, e)
	}
	rows.Close() // release the single DB connection before the gRPC calls below
	for i := range entries {
		m, ok := a.fetchManga(c, entries[i].MangaID)
		if !ok {
			return
		}
		entries[i].Title = m.GetTitle()
		entries[i].TotalChapters = m.GetTotalChapters()
	}
	c.JSON(200, gin.H{"library": entries})
}

// POST /api/library  {"manga_id": "naruto", "status": "reading"}
func (a *app) addToLibrary(c *gin.Context) {
	var in struct {
		MangaID string `json:"manga_id"`
		Status  string `json:"status"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid JSON body"})
		return
	}
	in.MangaID = strings.TrimSpace(in.MangaID)
	if in.MangaID == "" {
		c.JSON(400, gin.H{"error": "manga_id is required"})
		return
	}
	if in.Status == "" {
		in.Status = "plan-to-read"
	}
	if !validStatuses[in.Status] {
		c.JSON(400, gin.H{"error": "status must be plan-to-read, reading or completed"})
		return
	}
	m, ok := a.fetchManga(c, in.MangaID) // the manga must exist in the catalog
	if !ok {
		return
	}
	userID := c.GetInt64("userID")
	_, err := a.db.ExecContext(c.Request.Context(),
		`INSERT INTO user_library (user_id, manga_id, status) VALUES (?, ?, ?)`, userID, in.MangaID, in.Status)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			c.JSON(409, gin.H{"error": "manga is already in your library"})
			return
		}
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	e, err := a.getEntry(c.Request.Context(), userID, in.MangaID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	e.Title, e.TotalChapters = m.GetTitle(), m.GetTotalChapters()
	c.JSON(201, e)
}

// PUT /api/library/:mangaId/progress  {"current_chapter": 12, "status": "reading"}
// The chapter must be between 0 and the manga's total_chapters (from the catalog).
func (a *app) updateProgress(c *gin.Context) {
	mangaID := c.Param("mangaId")
	var in struct {
		CurrentChapter *int64  `json:"current_chapter"`
		Status         *string `json:"status"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid JSON body"})
		return
	}
	if in.CurrentChapter == nil {
		c.JSON(400, gin.H{"error": "current_chapter is required"})
		return
	}
	if *in.CurrentChapter < 0 {
		c.JSON(400, gin.H{"error": "current_chapter must not be negative"})
		return
	}
	if in.Status != nil && !validStatuses[*in.Status] {
		c.JSON(400, gin.H{"error": "status must be plan-to-read, reading or completed"})
		return
	}

	userID := c.GetInt64("userID")
	cur, err := a.getEntry(c.Request.Context(), userID, mangaID)
	if errors.Is(err, sql.ErrNoRows) {
		// Also what user B sees for user A's manga: it is not in B's library.
		c.JSON(404, gin.H{"error": "manga is not in your library"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	m, ok := a.fetchManga(c, mangaID)
	if !ok {
		return
	}
	if *in.CurrentChapter > int64(m.GetTotalChapters()) {
		c.JSON(400, gin.H{"error": fmt.Sprintf("current_chapter %d is above total_chapters %d",
			*in.CurrentChapter, m.GetTotalChapters())})
		return
	}
	newStatus := cur.Status
	if in.Status != nil {
		newStatus = *in.Status
	}
	_, err = a.db.ExecContext(c.Request.Context(),
		`UPDATE user_library
		 SET current_chapter = ?, status = ?, version = version + 1, updated_at = CURRENT_TIMESTAMP
		 WHERE user_id = ? AND manga_id = ?`, *in.CurrentChapter, newStatus, userID, mangaID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	e, err := a.getEntry(c.Request.Context(), userID, mangaID)
	if err != nil {
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	e.Title, e.TotalChapters = m.GetTitle(), m.GetTotalChapters()
	c.JSON(200, e)
	// Step 4 will publish the TCP "progress_updated" event here,
	// after the database update has succeeded.
}
