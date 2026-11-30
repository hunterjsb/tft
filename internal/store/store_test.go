package store

import (
	"context"
	"fmt"
	"slices"
	"testing"
)

// fakeSource serves a history of n matches, newest first, and records what
// was asked of it.
type fakeSource struct {
	n       int
	fetched []string
}

func (f *fakeSource) MatchIDs(platform, puuid string, start, count int) ([]string, error) {
	var ids []string
	for i := start; i < min(start+count, f.n); i++ {
		ids = append(ids, fmt.Sprintf("NA1_%d", f.n-i))
	}
	return ids, nil
}

func (f *fakeSource) MatchJSON(id string) ([]byte, error) {
	f.fetched = append(f.fetched, id)
	var datetime int
	_, _ = fmt.Sscanf(id, "NA1_%d", &datetime)
	return fmt.Appendf(nil, `{"metadata":{"match_id":%q},"info":{"game_datetime":%d,"participants":[{"puuid":"me","placement":3}]}}`, id, datetime), nil
}

// A history longer than one page must be walked to its end, and a second
// pass must cost no match fetches.
func TestBackfillFetchesEachMatchOnce(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{n: pageSize + 5}

	added, err := s.Backfill(src, "na1", "me", nil)
	if err != nil || added != pageSize+5 {
		t.Fatalf("first backfill added %d, %v; want %d", added, err, pageSize+5)
	}
	added, err = s.Backfill(src, "na1", "me", nil)
	if err != nil || added != 0 || len(src.fetched) != pageSize+5 {
		t.Fatalf("second backfill added %d (%d fetches in all), %v; want nothing new", added, len(src.fetched), err)
	}

	// What was written is what a fresh process reads back, oldest first.
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	matches := reopened.PlayerMatches("me")
	if len(matches) != pageSize+5 || matches[0].Metadata.MatchID != "NA1_1" {
		t.Fatalf("reopened store has %d matches starting at %q; want %d starting at NA1_1", len(matches), matches[0].Metadata.MatchID, pageSize+5)
	}
}

func TestRefreshPicksUpNewGames(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := &fakeSource{n: 30}
	if _, err := s.Backfill(src, "na1", "me", nil); err != nil {
		t.Fatal(err)
	}

	src.n = 32 // two games played since
	added, err := s.Refresh(src, "na1", "me")
	if err != nil || added != 2 || s.Len() != 32 {
		t.Fatalf("refresh added %d (store holds %d), %v; want 2 and 32", added, s.Len(), err)
	}
}

func TestPutRejectsUnsafeIDs(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put("../escape", []byte(`{}`)); err == nil {
		t.Fatal("a path-like match id was accepted")
	}
}

// historySource serves each player their own list of match ids, newest first.
type historySource struct {
	fakeSource
	histories map[string][]string
}

func (h *historySource) MatchIDs(platform, puuid string, start, count int) ([]string, error) {
	return h.histories[puuid], nil
}

// The rate limit can stop a scout at any point, so it must not finish one
// player before starting the next; and a match two players share is one fetch.
func TestScoutTakesTurns(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	src := &historySource{histories: map[string][]string{
		"a": {"NA1_30", "NA1_25", "NA1_10"},
		"b": {"NA1_25", "NA1_11"},
	}}
	if err := s.Scout(context.Background(), src, "na1", []string{"a", "b"}, 20, func(done, total int) {}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"NA1_30", "NA1_11", "NA1_25", "NA1_10"}; !slices.Equal(src.fetched, want) {
		t.Errorf("fetched %v, want %v", src.fetched, want)
	}
}
