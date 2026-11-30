package analysis

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/hunterjsb/tft/internal/riot"
)

// Game is one player's result in one lobby game.
type Game struct {
	MatchID   string
	Played    time.Time
	Mode      string // "Ranked", "Normal", "Double Up", or a named oddity
	Set       int
	Placement int // 1 is best; in Double Up, the team's place
	Places    int // places the lobby had: 8, or 4 teams in Double Up
	Level     int
	Traits    []riot.TraitDto // active traits, most units first
}

// History lists a player's lobby games, oldest first.
func History(puuid string, matches []*riot.MatchDto) []Game {
	sorted := slices.Clone(matches)
	slices.SortFunc(sorted, func(a, b *riot.MatchDto) int {
		return cmp.Compare(a.Info.GameDatetime, b.Info.GameDatetime)
	})

	var games []Game
	for _, match := range sorted {
		player := match.Participant(puuid)
		// A solo PvE mode has no lobby to place in.
		if player == nil || len(match.Info.Participants) < 2 {
			continue
		}

		game := Game{
			MatchID:   match.Metadata.MatchID,
			Played:    time.UnixMilli(match.Info.GameDatetime),
			Mode:      mode(match.Info),
			Set:       match.Info.TftSetNumber,
			Placement: player.Placement,
			Places:    8,
			Level:     player.Level,
		}
		// Double Up reports partners as adjacent places: 1 and 2 are the winning team.
		if match.Info.TftGameType == "pairs" {
			game.Placement = (player.Placement + 1) / 2
			game.Places = 4
		}
		for _, trait := range player.Traits {
			if trait.TierCurrent > 0 {
				game.Traits = append(game.Traits, trait)
			}
		}
		slices.SortStableFunc(game.Traits, func(a, b riot.TraitDto) int {
			return cmp.Compare(b.NumUnits, a.NumUnits)
		})
		games = append(games, game)
	}
	return games
}

func mode(info riot.InfoDto) string {
	switch {
	case info.TftGameType == "pairs":
		return "Double Up"
	case info.TftGameType == "standard" && info.QueueID == 1100:
		return "Ranked"
	case info.TftGameType == "standard" && info.QueueID == 1090:
		return "Normal"
	case info.QueueID == 1210:
		return "Choncc's Treasure"
	}
	// Riot's queue list names no others, so an unknown one shows its id.
	return fmt.Sprintf("Queue %d", info.QueueID)
}
