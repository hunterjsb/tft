package discord

import (
	"fmt"
	"net/http"

	"github.com/bwmarrin/discordgo"
	"github.com/hunterjsb/tft/internal/riot"
)

// Old patches stay hosted, so a pinned version only misses art added since.
const ddragon = "https://ddragon.leagueoflegends.com/cdn/15.17.1/img"

// PlayerLookupResult is a player resolved from the Riot ID a command was given.
type PlayerLookupResult struct {
	Account  *riot.Account
	Summoner *riot.Summoner // nil when that lookup failed; it only feeds icon and level
	Platform string         // where their TFT games are, e.g. "na1"
}

// LookupPlayer resolves the gamename and tagline options of a command. On
// failure it has already told Discord why.
func (b *DiscordBot) LookupPlayer(s *discordgo.Session, i *discordgo.InteractionCreate) (*PlayerLookupResult, error) {
	var gameName, tagLine string
	for _, option := range i.ApplicationCommandData().Options {
		switch option.Name {
		case "gamename":
			gameName = option.StringValue()
		case "tagline":
			tagLine = option.StringValue()
		}
	}
	if gameName == "" || tagLine == "" {
		b.sendError(s, i, "Invalid Input", "Player name and tagline are required")
		return nil, fmt.Errorf("missing Riot ID")
	}

	account, err := riot.GetAccountByRiotId(gameName, tagLine)
	if err != nil {
		b.sendError(s, i, "Player Not Found", fmt.Sprintf("Could not find player `%s#%s`", gameName, tagLine))
		return nil, fmt.Errorf("account lookup failed: %w", err)
	}

	platform, err := riot.GetActiveRegion(account.PUUID)
	if err != nil {
		b.sendError(s, i, "No TFT Account", fmt.Sprintf("`%s#%s` has no TFT region on record", gameName, tagLine))
		return nil, fmt.Errorf("region lookup failed: %w", err)
	}

	summoner, _ := riot.GetSummonerByPUUID(platform, account.PUUID)

	return &PlayerLookupResult{Account: account, Summoner: summoner, Platform: platform}, nil
}

// GetActiveGame fetches the game a player is in. On failure it has already
// told Discord why.
func (b *DiscordBot) GetActiveGame(s *discordgo.Session, i *discordgo.InteractionCreate, result *PlayerLookupResult) (*riot.CurrentGameInfo, error) {
	game, err := riot.GetActiveTFTGame(result.Platform, result.Account.PUUID)
	if riot.IsStatus(err, http.StatusNotFound) {
		b.sendError(s, i, "No Active Game", fmt.Sprintf("`%s` is not currently in a TFT game.", result.GetDisplayName()))
		return nil, err
	}
	if err != nil {
		b.sendError(s, i, "API Error", "Error fetching active game from Riot API")
		return nil, fmt.Errorf("active game lookup failed: %w", err)
	}
	return game, nil
}

// GetProfileIconURL returns the player's profile icon, or "" when unknown.
func (result *PlayerLookupResult) GetProfileIconURL() string {
	if result.Summoner == nil || result.Summoner.ProfileIconID <= 0 {
		return ""
	}
	return fmt.Sprintf("%s/profileicon/%d.png", ddragon, result.Summoner.ProfileIconID)
}

func (result *PlayerLookupResult) GetDisplayName() string {
	return fmt.Sprintf("%s#%s", result.Account.GameName, result.Account.TagLine)
}

// GetSummonerLevel returns the summoner level, or 0 when unknown.
func (result *PlayerLookupResult) GetSummonerLevel() int {
	if result.Summoner == nil {
		return 0
	}
	return result.Summoner.SummonerLevel
}
