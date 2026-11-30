package riot

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/hunterjsb/tft/internal/dotenv"
)

func TestMain(m *testing.M) {
	_ = dotenv.Load("../../.env")
	os.Exit(m.Run())
}

func requireKey(t *testing.T) {
	t.Helper()
	if os.Getenv("RIOT_API_KEY") == "" {
		t.Skip("RIOT_API_KEY not set")
	}
}

// One pass over the chain every feature rides on, to spend few requests:
// Riot ID -> region -> summoner -> history -> match -> live game.
func TestLiveLookupChain(t *testing.T) {
	requireKey(t)

	account, err := GetAccountByRiotId("mubs", "NA1")
	if err != nil {
		t.Fatalf("account: %v", err)
	}
	platform, err := GetActiveRegion(account.PUUID)
	if err != nil || platform != "na1" {
		t.Fatalf("region = %q, %v; want na1", platform, err)
	}
	summoner, err := GetSummonerByPUUID(platform, account.PUUID)
	if err != nil || summoner.SummonerLevel <= 0 {
		t.Fatalf("summoner = %+v, %v", summoner, err)
	}
	ids, err := GetTFTMatchIDsByPUUID(platform, account.PUUID, 0, 3)
	if err != nil || len(ids) != 3 {
		t.Fatalf("match ids = %v, %v; want 3", ids, err)
	}
	match, err := GetTFTMatchByID(ids[0])
	if err != nil {
		t.Fatalf("match %s: %v", ids[0], err)
	}
	if player := match.Participant(account.PUUID); player == nil || player.Placement < 1 || player.Placement > 8 {
		t.Fatalf("player in %s = %+v", ids[0], player)
	}
	if _, err := GetActiveTFTGame(platform, account.PUUID); err != nil && !IsStatus(err, http.StatusNotFound) {
		t.Fatalf("active game: %v", err)
	}
}

func TestUnknownPlayerIsNotFound(t *testing.T) {
	requireKey(t)

	_, err := GetAccountByRiotId("ThisPlayerDoesNotExist123456", "NA1")
	if !IsStatus(err, http.StatusNotFound) {
		t.Fatalf("err = %v; want a 404", err)
	}
}

// The wrong continent answers 200 with no games, so a routing slip reads as
// an empty history rather than an error.
func TestRegionalHost(t *testing.T) {
	for platform, continent := range map[string]string{
		"na1": "americas", "NA1": "americas", "br1": "americas",
		"euw1": "europe", "kr": "asia", "oc1": "sea", "sg2": "sea",
	} {
		if host := regionalHost(platform); !strings.Contains(host, "//"+continent+".") {
			t.Errorf("regionalHost(%q) = %s; want %s", platform, host, continent)
		}
	}
}

// The spectator call only answers during a game, so its shape is checked
// against a payload captured from one.
func TestDecodeActiveGame(t *testing.T) {
	raw, err := os.ReadFile("testdata/active_game.json")
	if err != nil {
		t.Fatal(err)
	}
	var game CurrentGameInfo
	if err := json.Unmarshal(raw, &game); err != nil {
		t.Fatal(err)
	}
	if game.PlatformID != "NA1" || len(game.Participants) != 8 || game.Participants[7].PUUID == "" {
		t.Fatalf("decoded %+v", game)
	}
}
