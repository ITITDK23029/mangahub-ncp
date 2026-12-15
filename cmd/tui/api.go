package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"
)

// apiClient talks to the Gin backend over HTTP/JSON. It never touches a
// database and never calls the gRPC catalog: the TUI only knows the backend.
type apiClient struct {
	base  string
	http  *http.Client
	mu    sync.RWMutex // the token is read from network goroutines
	token string
}

func newAPIClient(base string) *apiClient {
	return &apiClient{base: base, http: &http.Client{Timeout: 5 * time.Second}}
}

func (c *apiClient) Token() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.token
}

func (c *apiClient) SetToken(t string) {
	c.mu.Lock()
	c.token = t
	c.mu.Unlock()
}

// apiError carries the backend's JSON error message and HTTP status.
type apiError struct {
	Status  int
	Message string
}

func (e *apiError) Error() string { return e.Message }

type manga struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Author        string   `json:"author"`
	Genres        []string `json:"genres"`
	Status        string   `json:"status"`
	TotalChapters int32    `json:"total_chapters"`
	Description   string   `json:"description"`
}

type libEntry struct {
	MangaID        string `json:"manga_id"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	CurrentChapter int64  `json:"current_chapter"`
	TotalChapters  int32  `json:"total_chapters"`
	Version        int64  `json:"version"`
	UpdatedAt      string `json:"updated_at"`
}

func (c *apiClient) do(method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok := c.Token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach the backend at %s (is it running?)", c.base)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return &apiError{Status: resp.StatusCode, Message: e.Error}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *apiClient) Register(user, pass string) error {
	return c.do("POST", "/api/auth/register", map[string]string{"username": user, "password": pass}, nil)
}

// Login stores the JWT so that every later request is authenticated.
func (c *apiClient) Login(user, pass string) error {
	var out struct {
		Token string `json:"token"`
	}
	if err := c.do("POST", "/api/auth/login", map[string]string{"username": user, "password": pass}, &out); err != nil {
		return err
	}
	c.SetToken(out.Token)
	return nil
}

func (c *apiClient) Health() error { return c.do("GET", "/api/health", nil, nil) }

func (c *apiClient) Search(q string) ([]manga, error) {
	var out struct {
		Manga []manga `json:"manga"`
	}
	if err := c.do("GET", "/api/manga?q="+url.QueryEscape(q), nil, &out); err != nil {
		return nil, err
	}
	return out.Manga, nil
}

func (c *apiClient) GetManga(id string) (*manga, error) {
	var m manga
	if err := c.do("GET", "/api/manga/"+url.PathEscape(id), nil, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func (c *apiClient) Library() ([]libEntry, error) {
	var out struct {
		Library []libEntry `json:"library"`
	}
	if err := c.do("GET", "/api/library", nil, &out); err != nil {
		return nil, err
	}
	return out.Library, nil
}

func (c *apiClient) AddToLibrary(mangaID string) (*libEntry, error) {
	var e libEntry
	if err := c.do("POST", "/api/library", map[string]string{"manga_id": mangaID}, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

func (c *apiClient) UpdateProgress(mangaID string, chapter int64, status string) (*libEntry, error) {
	var e libEntry
	in := map[string]any{"current_chapter": chapter, "status": status}
	if err := c.do("PUT", "/api/library/"+url.PathEscape(mangaID)+"/progress", in, &e); err != nil {
		return nil, err
	}
	return &e, nil
}
