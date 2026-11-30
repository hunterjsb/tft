package analysis

import (
	"cmp"
	"slices"
	"strings"

	"github.com/hunterjsb/tft/internal/meta"
)

// ForecastGames is how far back a forecast looks. Weighting recent games
// more heavily inside that window was tried on eight players' histories and
// named the next comp no more often than a plain share does.
const ForecastGames = 20

// Forecast is what a player's recent games say they will play next.
type Forecast struct {
	Games   int          // games it rests on
	Comps   []Lean       // named comps, most likely first
	Unnamed float64      // share of boards that were no meta comp
	Styles  []StyleShare // how their named comps level, most likely first
}

// Lean is how strongly recent games point at one comp.
type Lean struct {
	Comp     *meta.Comp
	Share    float64 // of the games; all shares and Unnamed sum to 1
	Games    int
	AvgPlace float64 // over its eight-place games; 0 when there were none
}

type StyleShare struct {
	Style string  // "Reroll", "Fast 8", ...
	Share float64 // of the games on a named comp
}

// Predict forecasts from a player's games, oldest first: each comp's share
// of their last ForecastGames games. Only games from a set with a comp model
// count.
func Predict(games []Game) Forecast {
	var f Forecast
	leans := make(map[*meta.Comp]*Lean)
	placed := make(map[*meta.Comp]int) // games whose place is out of eight
	styles := make(map[string]float64)
	var named float64
	for i := len(games) - 1; i >= 0 && f.Games < ForecastGames; i-- {
		game := games[i]
		if !game.HasMeta {
			continue
		}
		f.Games++
		if game.Comp == nil {
			f.Unnamed++
		} else {
			lean := leans[game.Comp]
			if lean == nil {
				lean = &Lean{Comp: game.Comp}
				leans[game.Comp] = lean
			}
			lean.Share++
			lean.Games++
			// A Double Up place is a team's, out of four.
			if game.Places == 8 {
				lean.AvgPlace += float64(game.Placement)
				placed[game.Comp]++
			}
			// Which level a reroll stops on follows from the carry's cost.
			style, _, _ := strings.Cut(game.Comp.Style, " at ")
			styles[style]++
			named++
		}
	}
	if f.Games == 0 {
		return f
	}
	total := float64(f.Games)

	f.Unnamed /= total
	for _, lean := range leans {
		lean.Share /= total
		if n := placed[lean.Comp]; n > 0 {
			lean.AvgPlace /= float64(n)
		}
		f.Comps = append(f.Comps, *lean)
	}
	slices.SortFunc(f.Comps, func(a, b Lean) int {
		return cmp.Or(cmp.Compare(b.Share, a.Share), cmp.Compare(a.Comp.ID, b.Comp.ID))
	})
	for style, share := range styles {
		if style != "" {
			f.Styles = append(f.Styles, StyleShare{Style: style, Share: share / named})
		}
	}
	slices.SortFunc(f.Styles, func(a, b StyleShare) int {
		return cmp.Or(cmp.Compare(b.Share, a.Share), cmp.Compare(a.Style, b.Style))
	})
	return f
}
