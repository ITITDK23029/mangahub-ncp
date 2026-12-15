package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginStoresTokenAndSendsItLater(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			w.Write([]byte(`{"token":"abc123","user":{"id":1,"username":"alice"}}`))
		case "/api/library":
			if r.Header.Get("Authorization") != "Bearer abc123" {
				w.WriteHeader(401)
				w.Write([]byte(`{"error":"missing or malformed Authorization header"}`))
				return
			}
			w.Write([]byte(`{"library":[{"manga_id":"naruto","title":"Naruto","status":"reading","current_chapter":3,"total_chapters":700,"version":2}]}`))
		}
	}))
	defer srv.Close()

	c := newAPIClient(srv.URL)
	if _, err := c.Library(); err == nil {
		t.Fatal("library without a token should fail")
	}
	if err := c.Login("alice", "password123"); err != nil {
		t.Fatal(err)
	}
	if c.Token() != "abc123" {
		t.Fatalf("token = %q", c.Token())
	}
	lib, err := c.Library()
	if err != nil || len(lib) != 1 || lib[0].Title != "Naruto" || lib[0].Version != 2 {
		t.Fatalf("library = %+v, err = %v", lib, err)
	}
}

func TestBackendErrorMessageIsShownAsIs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		w.Write([]byte(`{"error":"current_chapter 701 is above total_chapters 700"}`))
	}))
	defer srv.Close()

	c := newAPIClient(srv.URL)
	_, err := c.UpdateProgress("naruto", 701, "reading")
	if err == nil || err.Error() != "current_chapter 701 is above total_chapters 700" {
		t.Fatalf("err = %v", err)
	}
}

func TestSearchEscapesTheQuery(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query().Get("q")
		w.Write([]byte(`{"manga":[]}`))
	}))
	defer srv.Close()

	if _, err := newAPIClient(srv.URL).Search("one piece & more"); err != nil {
		t.Fatal(err)
	}
	if got != "one piece & more" {
		t.Fatalf("server saw q = %q", got)
	}
}

func TestUnreachableBackendGivesClearError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens on this address any more

	err := newAPIClient(url).Health()
	if err == nil || !strings.Contains(err.Error(), "cannot reach the backend") {
		t.Fatalf("err = %v", err)
	}
}
