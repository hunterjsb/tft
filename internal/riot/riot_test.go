package riot

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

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

// fakeClock replaces the package clock so pacing can be tested without waiting.
func fakeClock(t *testing.T) (elapsed func() time.Duration) {
	start := time.Unix(1_700_000_000, 0)
	clock := start
	realNow, realSleep := now, sleep
	now = func() time.Time { return clock }
	sleep = func(d time.Duration) { clock = clock.Add(d) }
	t.Cleanup(func() { now, sleep = realNow, realSleep })
	return func() time.Duration { return clock.Sub(start) }
}

func TestLimiterHoldsBothWindows(t *testing.T) {
	elapsed := fakeClock(t)
	l := &limiter{}

	for range 20 {
		l.wait()
	}
	if elapsed() != 0 {
		t.Fatalf("the first 20 requests waited %v; want none", elapsed())
	}
	l.wait()
	if elapsed() < time.Second {
		t.Fatalf("the 21st request went out after %v; want at least 1s", elapsed())
	}
	for range 79 {
		l.wait()
	}
	if elapsed() > 10*time.Second {
		t.Fatalf("100 requests took %v; the 2-minute window should not bind yet", elapsed())
	}
	l.wait()
	if elapsed() < 2*time.Minute {
		t.Fatalf("the 101st request went out after %v; want at least 2m", elapsed())
	}
}

func TestRateLimitedRequestRetries(t *testing.T) {
	fakeClock(t)
	var waited time.Duration
	clockSleep := sleep
	sleep = func(d time.Duration) { waited += d; clockSleep(d) }

	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"puuid":"p"}`))
	}))
	defer server.Close()

	var account Account
	if err := get(server.URL, &account); err != nil || account.PUUID != "p" {
		t.Fatalf("get = %+v, %v; want the retried answer", account, err)
	}
	if waited != 7*time.Second {
		t.Fatalf("waited %v before retrying; want the 7s Riot asked for", waited)
	}
}
