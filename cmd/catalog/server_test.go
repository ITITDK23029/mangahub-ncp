package main

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "mangahub/gen/catalogpb"
)

func newTestServer(t *testing.T) *server {
	t.Helper()
	db, err := openDB(":memory:", "../../data/manga_seed.json")
	if err != nil {
		t.Fatalf("openDB: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return &server{db: db}
}

func wantCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if got := status.Code(err); got != want {
		t.Fatalf("got code %v (err=%v), want %v", got, err, want)
	}
}

func TestSeedHasEnoughManga(t *testing.T) {
	s := newTestServer(t)
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM manga").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n < 30 {
		t.Fatalf("seed has %d manga, want at least 30", n)
	}
}

func TestSearchFindsAndMisses(t *testing.T) {
	s := newTestServer(t)
	resp, err := s.SearchManga(context.Background(), &pb.SearchRequest{Query: "naruto"})
	if err != nil || len(resp.Manga) == 0 {
		t.Fatalf("expected a result for naruto, err=%v", err)
	}
	resp, err = s.SearchManga(context.Background(), &pb.SearchRequest{Query: "zzzz-no-such-manga"})
	if err != nil || len(resp.Manga) != 0 {
		t.Fatalf("expected empty result without error, got %d, err=%v", len(resp.Manga), err)
	}
}

func TestGetMangaErrors(t *testing.T) {
	s := newTestServer(t)
	_, err := s.GetManga(context.Background(), &pb.GetRequest{Id: "does-not-exist"})
	wantCode(t, err, codes.NotFound)
	_, err = s.GetManga(context.Background(), &pb.GetRequest{Id: ""})
	wantCode(t, err, codes.InvalidArgument)
}

func TestUpdateChapters(t *testing.T) {
	s := newTestServer(t)
	cur, err := s.GetManga(context.Background(), &pb.GetRequest{Id: "naruto"})
	if err != nil {
		t.Fatal(err)
	}
	// valid: raise the total by one
	up, err := s.UpdateChapters(context.Background(), &pb.UpdateChaptersRequest{Id: "naruto", TotalChapters: cur.TotalChapters + 1})
	if err != nil || up.TotalChapters != cur.TotalChapters+1 {
		t.Fatalf("valid update failed: %v", err)
	}
	// invalid: lower than the current total
	_, err = s.UpdateChapters(context.Background(), &pb.UpdateChaptersRequest{Id: "naruto", TotalChapters: 1})
	wantCode(t, err, codes.InvalidArgument)
	// invalid: negative
	_, err = s.UpdateChapters(context.Background(), &pb.UpdateChaptersRequest{Id: "naruto", TotalChapters: -5})
	wantCode(t, err, codes.InvalidArgument)
	// missing manga
	_, err = s.UpdateChapters(context.Background(), &pb.UpdateChaptersRequest{Id: "nope", TotalChapters: 10})
	wantCode(t, err, codes.NotFound)
}
