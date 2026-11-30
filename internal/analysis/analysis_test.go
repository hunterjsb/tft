package analysis

import (
	"os"
	"testing"
	"time"

	"github.com/hunterjsb/tft/internal/dotenv"
	"github.com/hunterjsb/tft/internal/meta"
	"github.com/hunterjsb/tft/internal/riot"
)

func TestMain(m *testing.M) {
	_ = dotenv.Load("../../.env")
	os.Exit(m.Run())
}

func match(datetime int64, player riot.ParticipantDto) *riot.MatchDto {
	player.PUUID = "me"
	return &riot.MatchDto{Info: riot.InfoDto{
		GameDatetime: datetime,
		Participants: []riot.ParticipantDto{{PUUID: "someone-else", Placement: 4}, player},
	}}
}

// Riot lists matches newest first. Read in that order, an improving player
// looks like a declining one.
func TestBuildProfileReadsNewestLast(t *testing.T) {
	var newestFirst []*riot.MatchDto
	for i, placement := range []int{1, 2, 3, 6, 7, 8} {
		newestFirst = append(newestFirst, match(int64(100-i), riot.ParticipantDto{Placement: placement}))
	}

	profile := BuildProfile("me", newestFirst)

	form := profile.Performance.RecentForm
	if len(form) != 6 || form[0] != 8 || form[5] != 1 {
		t.Errorf("recent form = %v; want oldest (8) first and newest (1) last", form)
	}
	if profile.Performance.ClimbingTrend != "climbing" {
		t.Errorf("trend = %q; want climbing", profile.Performance.ClimbingTrend)
	}
	if profile.PlayStyle.AveragePlacement != 4.5 || profile.PlayStyle.TopFourRate != 0.5 {
		t.Errorf("average %.2f, top four %.2f; want 4.50, 0.50", profile.PlayStyle.AveragePlacement, profile.PlayStyle.TopFourRate)
	}
}

func TestBuildProfileCountsCompsAndItems(t *testing.T) {
	profile := BuildProfile("me", []*riot.MatchDto{
		match(1, riot.ParticipantDto{
			Placement: 2,
			Traits:    []riot.TraitDto{{Name: "Brawler", TierCurrent: 2}, {Name: "Unlit", TierCurrent: 0}},
			Units: []riot.UnitDto{
				{CharacterID: "Akali", ItemNames: []string{"Deathblade", "RedBuff"}},
				{CharacterID: "Yasuo", ItemNames: []string{"Deathblade"}},
			},
		}),
		match(2, riot.ParticipantDto{
			Placement: 5,
			Traits:    []riot.TraitDto{{Name: "Brawler", TierCurrent: 1}},
			Units:     []riot.UnitDto{{CharacterID: "Akali", ItemNames: []string{"Deathblade"}}},
		}),
	})

	traits := profile.CompPreference.FavoriteTraits
	if len(traits) != 1 || traits[0].Name != "Brawler" || traits[0].Frequency != 1 {
		t.Errorf("traits = %+v; want only Brawler, in every game", traits)
	}
	if units := profile.CompPreference.FavoriteUnits; units[0].CharacterID != "Akali" || units[0].Frequency != 1 || units[1].Frequency != 0.5 {
		t.Errorf("units = %+v; want Akali in every game, then Yasuo in half", units)
	}
	if items := profile.ItemPreference.FavoriteItems; items[0].Name != "Deathblade" || items[0].Frequency != 0.75 {
		t.Errorf("items = %+v; want Deathblade as 3 of 4 items", items)
	}
}

// Each set wraps ids differently, and a new shape shows up as raw ids in
// every display.
func TestCleanName(t *testing.T) {
	for id, want := range map[string]string{
		"TFT15_Jinx":            "Jinx",
		"TFT_Item_Deathblade":   "Deathblade",
		"DA_18_Yorick":          "Yorick",
		"DA_Primal18":           "Primal",
		"DA_GargoyleStoneplate": "GargoyleStoneplate",
		"Brawler":               "Brawler",
	} {
		if got := CleanName(id); got != want {
			t.Errorf("CleanName(%q) = %q; want %q", id, got, want)
		}
	}
}

func TestTTLMapExpires(t *testing.T) {
	fresh := newTTLMap[int](time.Hour)
	fresh.set("k", 1)
	if v, ok := fresh.get("k"); !ok || v != 1 {
		t.Errorf("fresh entry = %d, %v; want 1, true", v, ok)
	}

	stale := newTTLMap[int](-time.Second)
	stale.set("k", 1)
	if _, ok := stale.get("k"); ok {
		t.Error("an expired entry was returned")
	}
}

func TestAnalyzePlayerLive(t *testing.T) {
	if os.Getenv("RIOT_API_KEY") == "" {
		t.Skip("RIOT_API_KEY not set")
	}
	account, err := riot.GetAccountByRiotId("mubs", "NA1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}

	analyzer := NewAnalyzer()
	analyzer.MaxGames = 6 // enough to profile, light on the rate limit
	profile, err := analyzer.AnalyzePlayer("na1", account.PUUID)
	if err != nil {
		t.Fatalf("analyze: %v", err)
	}
	if profile.AnalyzedGames != 6 || profile.PlayStyle.AveragePlacement < 1 || profile.PlayStyle.AveragePlacement > 8 {
		t.Errorf("profile = %+v", profile)
	}
	if len(profile.CompPreference.FavoriteTraits) == 0 || len(profile.ItemPreference.FavoriteItems) == 0 {
		t.Errorf("no traits or no items read from live matches: %+v", profile)
	}
}

// A forecast is the player's last ForecastGames games, so a comp they have
// moved on from drops out of it.
func TestPredictLooksAtRecentGames(t *testing.T) {
	then, now := &meta.Comp{ID: 1, Style: "Fast 8"}, &meta.Comp{ID: 2, Style: "Reroll at 7"}
	games := []Game{{HasMeta: true, Comp: then}, {HasMeta: true, Comp: then}}
	for range ForecastGames - 1 {
		games = append(games, Game{HasMeta: true, Comp: now, Placement: 2, Places: 8})
	}
	games = append(games, Game{HasMeta: true}) // a board that was no comp
	games = append(games, Game{Comp: then})    // a set with no model says nothing

	f := Predict(games)
	if f.Games != ForecastGames || len(f.Comps) != 1 || f.Comps[0].Comp != now || f.Comps[0].AvgPlace != 2 || f.Styles[0].Style != "Reroll" {
		t.Fatalf("forecast = %+v", f)
	}
	if sum := f.Comps[0].Share + f.Unnamed; sum < 0.999 || sum > 1.001 {
		t.Errorf("shares sum to %v", sum)
	}
}
