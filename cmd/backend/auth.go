package main

import (
	"database/sql"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_]{3,32}$`)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type claims struct {
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// register: 201 created, 400 invalid input, 409 username already taken.
func (a *app) register(c *gin.Context) {
	var in credentials
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid JSON body"})
		return
	}
	in.Username = strings.TrimSpace(in.Username)
	if !usernameRe.MatchString(in.Username) {
		c.JSON(400, gin.H{"error": "username must be 3-32 letters, digits or underscores"})
		return
	}
	if len(in.Password) < 8 || len(in.Password) > 72 { // bcrypt only uses the first 72 bytes
		c.JSON(400, gin.H{"error": "password must be 8-72 characters"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(500, gin.H{"error": "could not hash password"})
		return
	}
	res, err := a.db.ExecContext(c.Request.Context(),
		"INSERT INTO users (username, password_hash) VALUES (?, ?)", in.Username, string(hash))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			c.JSON(409, gin.H{"error": "username already taken"})
			return
		}
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	id, _ := res.LastInsertId()
	c.JSON(201, gin.H{"id": id, "username": in.Username})
}

// login: 200 with a JWT, 401 for an unknown user or a wrong password
// (the same message for both, so attackers cannot probe usernames).
func (a *app) login(c *gin.Context) {
	var in credentials
	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(400, gin.H{"error": "invalid JSON body"})
		return
	}
	var id int64
	var hash string
	err := a.db.QueryRowContext(c.Request.Context(),
		"SELECT id, password_hash FROM users WHERE username = ?", strings.TrimSpace(in.Username)).Scan(&id, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(401, gin.H{"error": "invalid username or password"})
		return
	}
	if err != nil {
		c.JSON(500, gin.H{"error": "database error"})
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		c.JSON(401, gin.H{"error": "invalid username or password"})
		return
	}
	token, err := a.issueToken(id, strings.TrimSpace(in.Username))
	if err != nil {
		c.JSON(500, gin.H{"error": "could not create token"})
		return
	}
	c.JSON(200, gin.H{"token": token, "user": gin.H{"id": id, "username": strings.TrimSpace(in.Username)}})
}

func (a *app) issueToken(id int64, username string) (string, error) {
	now := time.Now()
	cl := claims{
		Username: username,
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(id, 10),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(24 * time.Hour)),
		},
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, cl).SignedString(a.jwtSecret)
}

func (a *app) parseToken(raw string) (*claims, error) {
	cl := &claims{}
	tok, err := jwt.ParseWithClaims(raw, cl,
		func(t *jwt.Token) (any, error) { return a.jwtSecret, nil },
		jwt.WithValidMethods([]string{"HS256"})) // reject tokens that claim another algorithm
	if err != nil || !tok.Valid {
		return nil, errors.New("invalid token")
	}
	return cl, nil
}

// requireAuth takes the user's identity from the verified token only.
// It never trusts a user id sent by the client.
func (a *app) requireAuth(c *gin.Context) {
	raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || raw == "" {
		c.AbortWithStatusJSON(401, gin.H{"error": "missing or malformed Authorization header"})
		return
	}
	cl, err := a.parseToken(raw)
	if err != nil {
		c.AbortWithStatusJSON(401, gin.H{"error": "invalid or expired token"})
		return
	}
	id, err := strconv.ParseInt(cl.Subject, 10, 64)
	if err != nil {
		c.AbortWithStatusJSON(401, gin.H{"error": "invalid token subject"})
		return
	}
	c.Set("userID", id)
	c.Set("username", cl.Username)
	c.Next()
}

func (a *app) me(c *gin.Context) {
	c.JSON(200, gin.H{"id": c.GetInt64("userID"), "username": c.GetString("username")})
}
