package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"mangahub/pb"
	"mangahub/shared"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"
)

type server struct {
	db    *sql.DB
	cat   pb.CatalogClient
	key   []byte
	admin string
	hub
	updates sync.Mutex
}

const schema = `
CREATE TABLE IF NOT EXISTS users(id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL,password_hash BLOB NOT NULL,created_at TEXT DEFAULT CURRENT_TIMESTAMP);
CREATE TABLE IF NOT EXISTS user_library(user_id INTEGER REFERENCES users(id), manga_id TEXT,status TEXT DEFAULT 'plan-to-read',current_chapter INTEGER DEFAULT 0,updated_at TEXT DEFAULT CURRENT_TIMESTAMP,version INTEGER DEFAULT 1,PRIMARY KEY(user_id,manga_id));`

func main() {
	conn, e := grpc.NewClient(shared.RPC, grpc.WithTransportCredentials(insecure.NewCredentials()))
	shared.Must(e)
	s := &server{db: shared.DB(shared.Env("USER_DB", "users.db"), schema), cat: pb.NewCatalogClient(conn), key: []byte(shared.Env("JWT_SECRET", rand.Text()+rand.Text())), admin: shared.Env("ADMIN_KEY", "")}
	if len(s.key) < 32 {
		panic("JWT_SECRET must be at least 32 bytes")
	}
	t, e := net.Listen("tcp", shared.TCP)
	shared.Must(e)
	u, e := net.ListenPacket("udp", shared.UDP)
	shared.Must(e)
	s.start(t, u)
	shared.Must(s.routes().Run(shared.HTTP))
}
func fail(c *gin.Context, n int, msg string) { c.AbortWithStatusJSON(n, gin.H{"error": msg}) }

var nameOK = regexp.MustCompile("^[a-zA-Z0-9_-]{3,32}$")

func (s *server) auth(c *gin.Context) {
	var a struct{ Username, Password string }
	if c.ShouldBindJSON(&a) != nil || !nameOK.MatchString(a.Username) || len(a.Password) < 8 || len(a.Password) > 72 {
		fail(c, 400, "Use 3–32 letters, digits, _ or - and an 8–72 byte password")
		return
	}
	if strings.HasSuffix(c.FullPath(), "register") {
		h, e := bcrypt.GenerateFromPassword([]byte(a.Password), bcrypt.DefaultCost)
		if e != nil {
			fail(c, 500, "Hash failed")
			return
		}
		res, e := s.db.Exec("INSERT INTO users(username,password_hash) VALUES(?,?) ON CONFLICT DO NOTHING", a.Username, h)
		if e != nil {
			fail(c, 500, "Registration failed")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			fail(c, 409, "Username taken")
			return
		}
		c.JSON(201, gin.H{"message": "Registered"})
		return
	}
	var hash []byte
	if s.db.QueryRow("SELECT password_hash FROM users WHERE username=?", a.Username).Scan(&hash) != nil || bcrypt.CompareHashAndPassword(hash, []byte(a.Password)) != nil {
		fail(c, 401, "Invalid credentials")
		return
	}
	claims := jwt.RegisteredClaims{Subject: a.Username, ID: rand.Text(), ExpiresAt: jwt.NewNumericDate(time.Now().Add(8 * time.Hour))}
	token, e := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	if e != nil {
		fail(c, 500, "Login failed")
		return
	}
	c.JSON(200, gin.H{"token": token})
}
func (s *server) verify(raw string) *jwt.RegisteredClaims {
	a := new(jwt.RegisteredClaims)
	_, e := jwt.ParseWithClaims(raw, a, func(*jwt.Token) (any, error) { return s.key, nil }, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
	if e != nil {
		return nil
	}
	return a
}
func (s *server) routes() *gin.Engine {
	r := gin.Default()
	r.GET("/api/health", func(c *gin.Context) { c.JSON(200, gin.H{"ok": true}) })
	r.POST("/api/auth/register", s.auth)
	r.POST("/api/auth/login", s.auth)
	r.POST("/api/admin/manga/:id/release", func(c *gin.Context) {
		if s.admin == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Admin-Key")), []byte(s.admin)) != 1 {
			fail(c, 403, "Admin key required")
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		m, e := s.cat.UpdateChapters(ctx, &pb.Query{Id: c.Param("id"), Increment: 1})
		if rpcError(c, e) {
			return
		}
		s.announce(shared.Event{Type: "new_chapter", ID: m.Id, Chapter: int(m.TotalChapters)})
		c.JSON(200, m)
	})
	r.Use(func(c *gin.Context) {
		raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		a := s.verify(raw)
		if !ok || a == nil {
			fail(c, 401, "Login required")
			return
		}
		c.Set("claims", a)
	})
	r.GET("/ws", s.chat)
	r.GET("/api/manga", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		list, e := s.cat.SearchManga(ctx, &pb.Query{Q: c.Query("q")})
		if rpcError(c, e) {
			return
		}
		if list.Items == nil {
			list.Items = []*pb.Manga{}
		}
		c.JSON(200, list.Items)
	})
	r.GET("/api/manga/:id", func(c *gin.Context) {
		if m := s.get(c, c.Param("id")); m != nil {
			c.JSON(200, m)
		}
	})
	r.GET("/api/library", s.library)
	r.POST("/api/library", s.save)
	r.PUT("/api/library/:id/progress", s.save)
	return r
}
func rpcError(c *gin.Context, e error) bool {
	if e == nil {
		return false
	}
	switch status.Code(e) {
	case codes.NotFound:
		fail(c, 404, "Unknown manga")
	case codes.InvalidArgument:
		fail(c, 400, "Invalid release")
	default:
		fail(c, 503, "Catalog unavailable")
	}
	return true
}
func (s *server) get(c *gin.Context, id string) *pb.Manga {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	m, e := s.cat.GetManga(ctx, &pb.Query{Id: id})
	rpcError(c, e)
	return m
}
func claims(c *gin.Context) *jwt.RegisteredClaims { return c.MustGet("claims").(*jwt.RegisteredClaims) }

const owner = "(SELECT id FROM users WHERE username=?)"

func (s *server) library(c *gin.Context) {
	rows, e := s.db.Query("SELECT manga_id,status,current_chapter,version FROM user_library WHERE user_id="+owner+" ORDER BY manga_id", claims(c).Subject)
	if e != nil {
		fail(c, 500, "Library unavailable")
		return
	}
	defer rows.Close()
	list := []shared.Event{}
	for rows.Next() {
		var v shared.Event
		if rows.Scan(&v.ID, &v.Status, &v.Chapter, &v.Version) != nil {
			fail(c, 500, "Read failed")
			return
		}
		list = append(list, v)
	}
	if rows.Err() != nil {
		fail(c, 500, "Read failed")
		return
	}
	c.JSON(200, list)
}
func (s *server) save(c *gin.Context) {
	var in struct {
		ID      string `json:"manga_id"`
		Chapter *int   `json:"chapter"`
		Status  string
	}
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "Invalid JSON")
		return
	}
	add := c.Request.Method == "POST"
	if !add {
		in.ID = c.Param("id")
	}
	if in.ID == "" {
		fail(c, 400, "Missing manga")
		return
	}
	m := s.get(c, in.ID)
	if m == nil {
		return
	}
	a := claims(c)
	// Preserve database version order when successive writers publish.
	s.updates.Lock()
	defer s.updates.Unlock()
	v := shared.Event{ID: m.Id, Type: "progress_updated", Version: 1, Status: "plan-to-read"}
	if add {
		res, e := s.db.Exec("INSERT INTO user_library(user_id,manga_id) VALUES("+owner+",?) ON CONFLICT DO NOTHING", a.Subject, m.Id)
		if e != nil {
			fail(c, 500, "Add failed")
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			fail(c, 409, "Already in library")
			return
		}
		c.JSON(201, v)
	} else {
		if in.Chapter == nil || *in.Chapter < 0 || *in.Chapter > int(m.TotalChapters) || (in.Status != "reading" && in.Status != "completed" && in.Status != "plan-to-read") {
			fail(c, 400, "Invalid chapter or status")
			return
		}
		v.Chapter = *in.Chapter
		v.Status = in.Status
		e := s.db.QueryRow("UPDATE user_library SET status=?,current_chapter=?,updated_at=CURRENT_TIMESTAMP,version=version+1 WHERE user_id="+owner+" AND manga_id=? RETURNING version", v.Status, v.Chapter, a.Subject, v.ID).Scan(&v.Version)
		if e == sql.ErrNoRows {
			fail(c, 404, "Add to library first")
			return
		}
		if e != nil {
			fail(c, 500, "Save failed")
			return
		}
		c.JSON(200, v)
	}
	s.broadcast(v, a)
}
