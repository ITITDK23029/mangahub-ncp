package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "mangahub/gen/catalogpb"
)

// fakeCatalog replaces the real gRPC catalog client in tests.
type fakeCatalog struct{ err error }

var narutoMsg = &pb.Manga{Id: "naruto", Title: "Naruto", Author: "Masashi Kishimoto",
	Genres: []string{"Action"}, Status: "completed", TotalChapters: 700, Description: "ninja"}

func (f fakeCatalog) SearchManga(_ context.Context, in *pb.SearchRequest, _ ...grpc.CallOption) (*pb.SearchResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	if strings.Contains(strings.ToLower(in.Query), "naruto") {
		return &pb.SearchResponse{Manga: []*pb.Manga{narutoMsg}}, nil
	}
	return &pb.SearchResponse{}, nil
}

func (f fakeCatalog) GetManga(_ context.Context, in *pb.GetRequest, _ ...grpc.CallOption) (*pb.Manga, error) {
	if f.err != nil {
		return nil, f.err
	}
	if in.Id == "naruto" {
		return narutoMsg, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}

func (f fakeCatalog) UpdateChapters(context.Context, *pb.UpdateChaptersRequest, ...grpc.CallOption) (*pb.Manga, error) {
	return nil, status.Error(codes.Unimplemented, "not used in these tests")
}

func newTestRouter(t *testing.T, cat pb.CatalogClient) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := openDB(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return (&app{db: db, catalog: cat, jwtSecret: []byte("test-secret")}).routes()
}

func do(t *testing.T, r http.Handler, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func wantStatus(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status = %d, want %d (body: %s)", w.Code, want, w.Body.String())
	}
}

func registerAndLogin(t *testing.T, r http.Handler, user string) string {
	t.Helper()
	body := `{"username":"` + user + `","password":"password123"}`
	wantStatus(t, do(t, r, "POST", "/api/auth/register", body, ""), 201)
	w := do(t, r, "POST", "/api/auth/login", body, "")
	wantStatus(t, w, 200)
	var out struct{ Token string }
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Token == "" {
		t.Fatalf("no token in login response: %s", w.Body.String())
	}
	return out.Token
}

func TestRegisterValidationAndDuplicates(t *testing.T) {
	r := newTestRouter(t, fakeCatalog{})
	wantStatus(t, do(t, r, "POST", "/api/auth/register", `{"username":"alice","password":"password123"}`, ""), 201)
	wantStatus(t, do(t, r, "POST", "/api/auth/register", `{"username":"alice","password":"password123"}`, ""), 409)
	wantStatus(t, do(t, r, "POST", "/api/auth/register", `{"username":"bob","password":"short"}`, ""), 400)
	wantStatus(t, do(t, r, "POST", "/api/auth/register", `{"username":"a b","password":"password123"}`, ""), 400)
	wantStatus(t, do(t, r, "POST", "/api/auth/register", `not json`, ""), 400)
}

func TestLoginWrongPasswordAndUnknownUser(t *testing.T) {
	r := newTestRouter(t, fakeCatalog{})
	wantStatus(t, do(t, r, "POST", "/api/auth/register", `{"username":"alice","password":"password123"}`, ""), 201)
	wantStatus(t, do(t, r, "POST", "/api/auth/login", `{"username":"alice","password":"wrong-password"}`, ""), 401)
	wantStatus(t, do(t, r, "POST", "/api/auth/login", `{"username":"nobody","password":"password123"}`, ""), 401)
}

func TestProtectedRouteNeedsValidToken(t *testing.T) {
	r := newTestRouter(t, fakeCatalog{})
	wantStatus(t, do(t, r, "GET", "/api/me", "", ""), 401)
	wantStatus(t, do(t, r, "GET", "/api/me", "", "not-a-real-token"), 401)
	token := registerAndLogin(t, r, "alice")
	w := do(t, r, "GET", "/api/me", "", token)
	wantStatus(t, w, 200)
	if !strings.Contains(w.Body.String(), `"username":"alice"`) {
		t.Fatalf("unexpected body: %s", w.Body.String())
	}
}

func TestSearchAndDetails(t *testing.T) {
	r := newTestRouter(t, fakeCatalog{})
	w := do(t, r, "GET", "/api/manga?q=naruto", "", "")
	wantStatus(t, w, 200)
	if !strings.Contains(w.Body.String(), `"title":"Naruto"`) {
		t.Fatalf("search body: %s", w.Body.String())
	}
	w = do(t, r, "GET", "/api/manga?q=zzz", "", "")
	wantStatus(t, w, 200)
	if !strings.Contains(w.Body.String(), `"manga":[]`) {
		t.Fatalf("no-result body should be an empty list: %s", w.Body.String())
	}
	wantStatus(t, do(t, r, "GET", "/api/manga/naruto", "", ""), 200)
	wantStatus(t, do(t, r, "GET", "/api/manga/unknown", "", ""), 404)
}

func TestCatalogUnavailableGives503(t *testing.T) {
	down := fakeCatalog{err: status.Error(codes.Unavailable, "connection refused")}
	r := newTestRouter(t, down)
	wantStatus(t, do(t, r, "GET", "/api/manga?q=naruto", "", ""), 503)
	wantStatus(t, do(t, r, "GET", "/api/manga/naruto", "", ""), 503)
	timeout := fakeCatalog{err: status.Error(codes.DeadlineExceeded, "deadline")}
	wantStatus(t, do(t, newTestRouter(t, timeout), "GET", "/api/manga?q=x", "", ""), 503)
}

func TestHealth(t *testing.T) {
	r := newTestRouter(t, fakeCatalog{})
	wantStatus(t, do(t, r, "GET", "/api/health", "", ""), 200)
}
