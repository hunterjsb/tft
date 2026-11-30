package riot

import (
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

// GetTFTMatchByID fetches a finished match. The id's prefix names its
// platform ("NA1_5688796390").
func GetTFTMatchByID(matchID string) (*MatchDto, error) {
	platform, _, _ := strings.Cut(matchID, "_")

	var match MatchDto
	if err := get(regionalHost(platform)+"/tft/match/v1/matches/"+matchID, &match); err != nil {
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
