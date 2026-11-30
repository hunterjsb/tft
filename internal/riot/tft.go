package riot

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// GetTFTMatchIDsByPUUID lists a player's match ids, newest first, after
// skipping the first start of them.
func GetTFTMatchIDsByPUUID(platform, puuid string, start, count int) ([]string, error) {
	query := url.Values{"start": {strconv.Itoa(start)}, "count": {strconv.Itoa(count)}}

	var ids []string
	if err := get(regionalHost(platform)+"/tft/match/v1/matches/by-puuid/"+puuid+"/ids?"+query.Encode(), &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// GetTFTMatchJSON fetches a finished match as Riot sent it. The id's prefix
// names its platform ("NA1_5688796390").
func GetTFTMatchJSON(matchID string) ([]byte, error) {
	platform, _, _ := strings.Cut(matchID, "_")
	return getRaw(regionalHost(platform) + "/tft/match/v1/matches/" + matchID)
}

func GetTFTMatchByID(matchID string) (*MatchDto, error) {
	raw, err := GetTFTMatchJSON(matchID)
	if err != nil {
		return nil, err
	}
	var match MatchDto
	if err := json.Unmarshal(raw, &match); err != nil {
		return nil, err
	}
	return &match, nil
}

// GetActiveTFTGame returns the game a player is in right now. A 404 means
// they are not in one.
func GetActiveTFTGame(platform, puuid string) (*CurrentGameInfo, error) {
	var game CurrentGameInfo
	if err := get(platformHost(platform)+"/lol/spectator/tft/v5/active-games/by-puuid/"+puuid, &game); err != nil {
		return nil, err
	}
	return &game, nil
}

// GetLeagueEntries returns a player's current rank in each ranked TFT queue.
func GetLeagueEntries(platform, puuid string) ([]LeagueEntry, error) {
	var entries []LeagueEntry
	if err := get(platformHost(platform)+"/tft/league/v1/by-puuid/"+puuid, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}
