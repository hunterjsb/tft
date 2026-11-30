package analysis

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/hunterjsb/tft/internal/meta"
	"github.com/hunterjsb/tft/internal/riot"
	"github.com/hunterjsb/tft/internal/static"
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
	Units     []riot.UnitDto  // the final board
	Carries   []riot.UnitDto  // the one or two units the board was built around, main carry first
	Style     string          // how such a board is reached: "Reroll", "Fast 8", "Fast 9"
	Traits    []riot.TraitDto // active traits, most units first
	HasMeta   bool            // the game's set has a comp model
	Comp      *meta.Comp      // the meta comp the final board was; nil when none fits
}

// History lists a player's lobby games, oldest first. Boards from the
// model's set are named after their meta comp. model and data may be nil.
func History(puuid string, matches []*riot.MatchDto, model *meta.Model, data *static.Data) []Game {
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
			Mode:      Mode(match.Info),
			Set:       match.Info.TftSetNumber,
			Placement: player.Placement,
			Places:    8,
			Level:     player.Level,
			Units:     player.Units,
		}
		// Double Up reports partners as adjacent places: 1 and 2 are the winning team.
		if match.Info.TftGameType == "pairs" {
			game.Placement = (player.Placement + 1) / 2
			game.Places = 4
		}
		game.Carries = Carries(player.Units, data)
		game.Style = styleOf(game.Carries, func(id string) int {
			unit, _ := data.Unit(id)
			return unit.Cost
		})
		if model != nil && match.Info.TftSetCoreName == model.Set {
			game.HasMeta = true
			game.Comp = model.Classify(player)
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

// CompUse is a player's record on one meta comp.
type CompUse struct {
	Comp     *meta.Comp // nil gathers the boards no comp fits
	Games    int
	AvgPlace float64
}

// CompUses tallies the comps a player ended games on, most played first.
// Games from a set without a comp model are left out.
func CompUses(games []Game) []CompUse {
	index := make(map[*meta.Comp]int)
	var uses []CompUse
	for _, game := range games {
		if !game.HasMeta {
			continue
		}
		i, seen := index[game.Comp]
		if !seen {
			i = len(uses)
			index[game.Comp] = i
			uses = append(uses, CompUse{Comp: game.Comp})
		}
		uses[i].Games++
		uses[i].AvgPlace += float64(game.Placement)
	}
	for i := range uses {
		uses[i].AvgPlace /= float64(uses[i].Games)
	}
	slices.SortStableFunc(uses, func(a, b CompUse) int {
		// The unnamed boards are not one comp, so they never lead the list.
		if (a.Comp == nil) != (b.Comp == nil) {
			if a.Comp == nil {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(b.Games, a.Games), cmp.Compare(a.AvgPlace, b.AvgPlace))
	})
	return uses
}

// Mode names the kind of game a match was.
func Mode(info riot.InfoDto) string {
	if info.TftGameType == "pairs" {
		return "Double Up"
	}
	return QueueMode(info.QueueID)
}

// QueueMode names a queue. Riot's queue list names only these, so an unknown
// one shows its id.
func QueueMode(queue int) string {
	switch queue {
	case 1100:
		return "Ranked"
	case 1090:
		return "Normal"
	case 1160:
		return "Double Up"
	case 1210:
		return "Choncc's Treasure"
	}
	return fmt.Sprintf("Queue %d", queue)
}
