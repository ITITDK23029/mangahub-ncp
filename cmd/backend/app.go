package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/gin-gonic/gin"

	pb "mangahub/gen/catalogpb"
)

// app holds the backend's dependencies. The catalog is an interface-typed
// gRPC client, so tests can replace it with a fake.
type app struct {
	db        *sql.DB
	catalog   pb.CatalogClient
	jwtSecret []byte
}

func (a *app) routes() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	api := r.Group("/api")
	api.GET("/health", a.health)
	api.POST("/auth/register", a.register)
	api.POST("/auth/login", a.login)
	api.GET("/manga", a.searchManga)  // data comes from the gRPC catalog service
	api.GET("/manga/:id", a.getManga) // data comes from the gRPC catalog service

	authed := api.Group("", a.requireAuth) // everything below needs a valid JWT
	authed.GET("/me", a.me)
	authed.GET("/library", a.listLibrary)
	authed.POST("/library", a.addToLibrary)
	authed.PUT("/library/:mangaId/progress", a.updateProgress)
	return r
}

func (a *app) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
	defer cancel()
	if err := a.db.PingContext(ctx); err != nil {
		c.JSON(503, gin.H{"status": "database unavailable"})
		return
	}
	c.JSON(200, gin.H{"status": "ok"})
}
