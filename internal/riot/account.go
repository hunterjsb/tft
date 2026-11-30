package riot

import (
	"fmt"
	"net/url"
)

// Account lookups answer the same on every continent host.
const accountHost = "https://americas.api.riotgames.com"

// GetAccountByRiotId resolves a Riot ID such as mubs#NA1.
func GetAccountByRiotId(gameName, tagLine string) (*Account, error) {
	endpoint := fmt.Sprintf("/riot/account/v1/accounts/by-riot-id/%s/%s", url.PathEscape(gameName), url.PathEscape(tagLine))

	var account Account
	if err := get(accountHost+endpoint, &account); err != nil {
		return nil, err
	}
	return &account, nil
}

// GetActiveRegion returns the platform a player's TFT games are on, e.g. "na1".
func GetActiveRegion(puuid string) (string, error) {
	var out struct {
		Region string `json:"region"`
	}
	if err := get(accountHost+"/riot/account/v1/region/by-game/tft/by-puuid/"+puuid, &out); err != nil {
		return "", err
	}
	return out.Region, nil
}
