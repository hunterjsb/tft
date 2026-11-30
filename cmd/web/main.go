package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/hunterjsb/tft/internal/dotenv"
	"github.com/hunterjsb/tft/internal/riot"
	"github.com/hunterjsb/tft/internal/store"
	"github.com/hunterjsb/tft/internal/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8377", "address to serve on")
	player := flag.String("player", "mubs#NA1", "Riot ID whose games to show")
	dataDir := flag.String("data", defaultDataDir(), "directory that holds stored matches")
	flag.Parse()

	_ = dotenv.LoadDefault()
	if os.Getenv("RIOT_API_KEY") == "" {
		log.Fatal("RIOT_API_KEY is not set (put it in .env or the environment)")
	}

	who, err := resolve(*dataDir, *player)
	if err != nil {
		log.Fatal(err)
	}

	matches, err := store.Open(filepath.Join(*dataDir, "matches"))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d matches on disk in %s", matches.Len(), *dataDir)

	server := web.New(matches, &who.Account, who.Platform, filepath.Join(*dataDir, "meta"))
	go server.Sync(context.Background())

	log.Printf("serving %s#%s at http://%s", who.Account.GameName, who.Account.TagLine, *addr)
	log.Fatal(http.ListenAndServe(*addr, server))
}

type player struct {
	Account  riot.Account `json:"account"`
	Platform string       `json:"platform"`
}

// resolve looks a Riot ID up once and remembers the answer, so later starts
// serve the stored history without waiting on Riot.
func resolve(dataDir, riotID string) (*player, error) {
	path := filepath.Join(dataDir, "players.json")
	known := make(map[string]*player)
	if raw, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(raw, &known); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if who, ok := known[riotID]; ok {
		return who, nil
	}

	name, tag, ok := strings.Cut(riotID, "#")
	if !ok {
		return nil, fmt.Errorf("-player %q is not a Riot ID like name#tag", riotID)
	}
	account, err := riot.GetAccountByRiotId(name, tag)
	if err != nil {
		return nil, fmt.Errorf("looking up %s: %w", riotID, err)
	}
	platform, err := riot.GetActiveRegion(account.PUUID)
	if err != nil {
		return nil, fmt.Errorf("finding the TFT region of %s: %w", riotID, err)
	}

	known[riotID] = &player{Account: *account, Platform: platform}
	raw, err := json.MarshalIndent(known, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	return known[riotID], os.WriteFile(path, raw, 0o644)
}

// defaultDataDir follows the XDG convention for data a program owns.
func defaultDataDir() string {
	if dir := os.Getenv("XDG_DATA_HOME"); dir != "" {
		return filepath.Join(dir, "tft")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "tft-data"
	}
	return filepath.Join(home, ".local", "share", "tft")
}
