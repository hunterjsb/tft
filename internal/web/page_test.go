package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hunterjsb/tft/internal/meta"
	"github.com/hunterjsb/tft/internal/riot"
	"github.com/hunterjsb/tft/internal/store"
)

func put(t *testing.T, st *store.Store, n int, gameType string, queue, set, placement int) {
	t.Helper()
	id := fmt.Sprintf("NA1_%d", n)
	raw := fmt.Sprintf(`{"metadata":{"match_id":%q},"info":{"game_datetime":%d,"queue_id":%d,"tft_game_type":%q,"tft_set_number":%d,"tft_set_core_name":"TFTSet%d",
		"participants":[{"puuid":"me","placement":%d,"level":8,"traits":[{"name":"DA_18_Brawler","num_units":4,"tier_current":2}],
			"units":[{"character_id":"DA_Vi18","tier":3,"itemNames":["DA_GuinsoosRageblade"]}]},{"puuid":"them","placement":8}]}}`,
		id, 1_700_000_000_000+int64(n)*3_600_000, queue, gameType, set, set, placement)
	if err := st.Put(id, []byte(raw)); err != nil {
		t.Fatal(err)
	}
}

func render(t *testing.T, st *store.Store, query string) string {
	t.Helper()
	return serve(t, New(st, &riot.Account{PUUID: "me", GameName: "mubs", TagLine: "NA1"}, "na1", ""), query)
}

func serve(t *testing.T, server *Server, query string) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/"+query, nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /%s = %d", query, recorder.Code)
	}
	return recorder.Body.String()
}

// The default view is ranked games of the newest set, and every figure on
// the page is computed from that same slice.
func TestPageScopesEverythingToTheFilter(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for n := range 12 {
		put(t, st, n, "standard", 1100, 18, 1+n%4) // ranked, set 18: places 1-4 three times each
	}
	put(t, st, 20, "standard", 1100, 17, 8) // ranked, older set
	put(t, st, 21, "pairs", 1160, 18, 8)    // Double Up, last team
	// A solo PvE run has no lobby, so it must not appear as a mode.
	if err := st.Put("NA1_22", []byte(`{"metadata":{"match_id":"NA1_22"},"info":{"game_datetime":1700090000000,"queue_id":1220,"tft_game_type":"pve","tft_set_number":18,"participants":[{"puuid":"me","placement":1}]}}`)); err != nil {
		t.Fatal(err)
	}

	page := render(t, st, "")
	for _, want := range []string{
		`<div class="tile-value">12</div>`,   // games
		`<div class="tile-value">2.50</div>`, // average placement
		`<div class="tile-value">100%</div>`, // top 4
		`<div class="tile-value">25%</div>`,  // wins
		`Brawler 4`,
		`<path d="M`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("default page is missing %s", want)
		}
	}

	// Double Up counts the team's place out of four.
	if page := render(t, st, "?mode=Double+Up"); !strings.Contains(page, `<td>4th</td>`) || !strings.Contains(page, "Top 2") {
		t.Errorf("Double Up page does not show a 4th-place team and a Top 2 tile")
	}
	if page := render(t, st, "?set=all"); !strings.Contains(page, `<div class="tile-value">13</div>`) {
		t.Errorf("all-sets page does not count the older ranked game")
	}
	if strings.Contains(page, "1220") {
		t.Errorf("the solo PvE game is offered as a mode")
	}
}

// brawlerModel is a Set 18 comp model with one comp, which every board the
// put helper stores belongs to.
func brawlerModel(t *testing.T) *meta.Model {
	t.Helper()
	model, err := meta.Parse(
		[]byte(`{"cluster_info":{"cluster_details":{"tft_set":"TFTSet18","columns":1,"constants":{"traits":{"num_units":0.4}},
			"column_mappings":{"DA_18_Brawler":{"value":0,"type":"trait"}},"trait_lookup":{"DA_18_Brawler":{"name":"Bruisers"}},
			"clusters":[{"Cluster":1,"centroid":[1.6],"name":[{"name":"DA_18_Brawler"}]}]}}}`),
		[]byte(`{"results":{"data":{"cluster_details":{"1":{"levelling":"lvl 7","overall":{"avg":4.2}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	return model
}

// With a comp model, boards of its set are named and tallied by comp; boards
// of other sets are not counted.
func TestPageNamesComps(t *testing.T) {
	model := brawlerModel(t)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put(t, st, 1, "standard", 1100, 18, 2)
	put(t, st, 2, "standard", 1100, 18, 4)
	put(t, st, 3, "standard", 1100, 17, 8)
	server := New(st, &riot.Account{PUUID: "me"}, "na1", "")
	server.model = model

	page := serve(t, server, "?set=all")
	for _, want := range []string{
		`<td class="comp-name">Bruisers</td>`,
		`>2<small>100%</small>`, // both set 18 games, and not the set 17 one
		`<td>3.00</td>`,         // the player's average on the comp
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page with a comp model is missing %s", want)
		}
	}
}

// With no game on, the lobby page shows the last game's players. Each
// forecast is the one that stood going into that game, so the game itself
// appears as what was played and not among the games it was forecast from.
func TestLobbyReviewsTheLastGame(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for n := range 3 {
		put(t, st, n, "standard", 1100, 18, 2)
	}
	server := New(st, &riot.Account{PUUID: "me"}, "na1", "")
	server.model = brawlerModel(t)
	server.source = noHistory{}
	server.live = func(platform, puuid string) (*riot.CurrentGameInfo, error) {
		return nil, &riot.APIError{Status: http.StatusNotFound}
	}

	page := serve(t, server, "lobby")
	// Two players, each with the game played and the two before it.
	if played, boards := strings.Count(page, `class="played"`), strings.Count(page, `class="board"`); played != 2 || boards != 4 {
		t.Errorf("lobby page shows %d games played and %d earlier boards, want 2 and 4", played, boards)
	}
	if !strings.Contains(page, `<span class="lean-name">Vi<`) || strings.Count(page, "last 2 games") != 2 {
		t.Errorf("lobby page does not forecast Vi from the two earlier games")
	}
}

// With a game on, the lobby is its players, own player first, and every
// stored game counts toward the forecasts: none of them is the game on.
func TestLobbyShowsTheLiveGame(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for n := range 3 {
		put(t, st, n, "standard", 1100, 18, 2)
	}
	server := New(st, &riot.Account{PUUID: "me"}, "na1", "")
	server.model = brawlerModel(t)
	server.source = noHistory{}
	server.live = func(platform, puuid string) (*riot.CurrentGameInfo, error) {
		return &riot.CurrentGameInfo{GameID: 7, GameQueueConfigID: 1100, Participants: []riot.CurrentGameParticipant{{PUUID: "them"}, {PUUID: "me"}}}, nil
	}

	page := serve(t, server, "lobby")
	if strings.Count(page, "last 3 games") != 2 || strings.Count(page, `class="board"`) != 6 || strings.Contains(page, `class="played"`) {
		t.Errorf("live lobby does not show two players with three games each and nothing played yet")
	}
	if self, other := strings.Index(page, `class="card player self"`), strings.Index(page, `class="card player"`); self < 0 || other < self {
		t.Errorf("live lobby does not put the page's own player first")
	}
}

// noHistory is a Riot with nothing to add to what is stored.
type noHistory struct{}

func (noHistory) MatchIDs(platform, puuid string, start, count int) ([]string, error) {
	return nil, nil
}

func (noHistory) MatchJSON(id string) ([]byte, error) {
	return nil, errors.New("no match " + id)
}
