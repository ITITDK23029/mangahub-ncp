package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "mangahub/gen/catalogpb"
)

// multiCatalog knows two manga with different chapter totals.
type multiCatalog struct{}

var libraryManga = map[string]*pb.Manga{
	"naruto":    {Id: "naruto", Title: "Naruto", TotalChapters: 700},
	"one-piece": {Id: "one-piece", Title: "One Piece", TotalChapters: 1100},
}

func (multiCatalog) SearchManga(context.Context, *pb.SearchRequest, ...grpc.CallOption) (*pb.SearchResponse, error) {
	return &pb.SearchResponse{}, nil
}
func (multiCatalog) GetManga(_ context.Context, in *pb.GetRequest, _ ...grpc.CallOption) (*pb.Manga, error) {
	if m, ok := libraryManga[in.Id]; ok {
		return m, nil
	}
	return nil, status.Error(codes.NotFound, "not found")
}
func (multiCatalog) UpdateChapters(context.Context, *pb.UpdateChaptersRequest, ...grpc.CallOption) (*pb.Manga, error) {
	return nil, status.Error(codes.Unimplemented, "not used")
}

func decodeEntries(t *testing.T, w *httptest.ResponseRecorder) []libraryEntry {
	t.Helper()
	var out struct {
		Library []libraryEntry `json:"library"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad library JSON: %v (%s)", err, w.Body.String())
	}
	return out.Library
}

func decodeEntry(t *testing.T, w *httptest.ResponseRecorder) libraryEntry {
	t.Helper()
	var e libraryEntry
	if err := json.Unmarshal(w.Body.Bytes(), &e); err != nil {
		t.Fatalf("bad entry JSON: %v (%s)", err, w.Body.String())
	}
	return e
}

func TestLibraryNeedsLogin(t *testing.T) {
	r := newTestRouter(t, multiCatalog{})
	wantStatus(t, do(t, r, "GET", "/api/library", "", ""), 401)
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":"naruto"}`, ""), 401)
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":1}`, ""), 401)
}

func TestAddAndListLibrary(t *testing.T) {
	r := newTestRouter(t, multiCatalog{})
	token := registerAndLogin(t, r, "alice")

	w := do(t, r, "POST", "/api/library", `{"manga_id":"naruto"}`, token)
	wantStatus(t, w, 201)
	if e := decodeEntry(t, w); e.Status != "plan-to-read" || e.CurrentChapter != 0 || e.Version != 1 || e.TotalChapters != 700 {
		t.Fatalf("unexpected new entry: %+v", e)
	}
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":"naruto"}`, token), 409)                 // duplicate
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":"nope"}`, token), 404)                   // not in catalog
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":""}`, token), 400)                       // missing id
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":"one-piece","status":"x"}`, token), 400) // bad status

	list := decodeEntries(t, do(t, r, "GET", "/api/library", "", token))
	if len(list) != 1 || list[0].Title != "Naruto" {
		t.Fatalf("unexpected library: %+v", list)
	}
}

func TestProgressValidation(t *testing.T) {
	r := newTestRouter(t, multiCatalog{})
	token := registerAndLogin(t, r, "alice")
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":"naruto"}`, token), 201)

	w := do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":12,"status":"reading"}`, token)
	wantStatus(t, w, 200)
	if e := decodeEntry(t, w); e.CurrentChapter != 12 || e.Status != "reading" || e.Version != 2 {
		t.Fatalf("unexpected entry after update: %+v", e)
	}
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":700}`, token), 200) // equal to total is allowed
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":701}`, token), 400) // above total
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":-1}`, token), 400)  // negative
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{}`, token), 400)                      // missing field
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":5,"status":"x"}`, token), 400)
	wantStatus(t, do(t, r, "PUT", "/api/library/one-piece/progress", `{"current_chapter":5}`, token), 404) // not in library
}

func TestUsersCannotSeeOrEditEachOther(t *testing.T) {
	r := newTestRouter(t, multiCatalog{})
	alice := registerAndLogin(t, r, "alice")
	bob := registerAndLogin(t, r, "bobby")
	wantStatus(t, do(t, r, "POST", "/api/library", `{"manga_id":"naruto"}`, alice), 201)
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":9}`, alice), 200)

	if got := decodeEntries(t, do(t, r, "GET", "/api/library", "", bob)); len(got) != 0 {
		t.Fatalf("bob sees %d entries, want 0", len(got))
	}
	wantStatus(t, do(t, r, "PUT", "/api/library/naruto/progress", `{"current_chapter":500}`, bob), 404)

	got := decodeEntries(t, do(t, r, "GET", "/api/library", "", alice))
	if len(got) != 1 || got[0].CurrentChapter != 9 {
		t.Fatalf("alice's entry changed: %+v", got)
	}
}
