package analysis

import (
	"cmp"
	"slices"
)

// ForecastGames is how far back a forecast looks. Weighting recent games
// more heavily inside that window was tried on eight players' histories and
// named the next comp no more often than a plain share does.
const ForecastGames = 20

// Forecast is what a player's recent games say they will play next.
type Forecast struct {
	Games   int          // games it rests on
	Carries []Lean       // most likely first
	Styles  []StyleShare // most likely first
}

// Lean is how strongly recent games point at one unit as a carry.
type Lean struct {
	Carry    string   // unit id
	Share    float64  // of the games, those it was a carry in
	Games    int      // how many that is
	AvgPlace float64  // over its eight-place games; 0 when there were none
	Items    []string // the three items they most often put on it
}

type StyleShare struct {
	Style string  // "Reroll", "Fast 8", "Fast 9"
	Share float64 // of the games with a known style
}

// Predict forecasts from a player's games, oldest first: the share of their
// last ForecastGames games each unit was a carry in. A board with two
// carries counts for both, so the shares can pass 1 in sum. The caller
// passes games of one set.
func Predict(games []Game) Forecast {
	games = games[max(0, len(games)-ForecastGames):]
	f := Forecast{Games: len(games)}

	leans := make(map[string]*Lean)
	items := make(map[string]map[string]int)
	placed := make(map[string]int) // games whose place is out of eight
	styles := make(map[string]float64)
	var styled float64
	for _, game := range games {
		for _, carry := range game.Carries {
			id := carry.CharacterID
			lean := leans[id]
			if lean == nil {
				lean = &Lean{Carry: id}
				leans[id] = lean
				items[id] = make(map[string]int)
			}
			lean.Games++
			// A Double Up place is a team's, out of four.
			if game.Places == 8 {
				lean.AvgPlace += float64(game.Placement)
				placed[id]++
			}
			for _, item := range carry.ItemNames {
				items[id][item]++
			}
		}
		if game.Style != "" {
			styles[game.Style]++
			styled++
		}
	}

	for id, lean := range leans {
		lean.Share = float64(lean.Games) / float64(f.Games)
		if n := placed[id]; n > 0 {
			lean.AvgPlace /= float64(n)
		}
		lean.Items = usualItems(items[id], 3)
		f.Carries = append(f.Carries, *lean)
	}
	slices.SortFunc(f.Carries, func(a, b Lean) int {
		return cmp.Or(cmp.Compare(b.Games, a.Games), cmp.Compare(a.Carry, b.Carry))
	})
	for style, n := range styles {
		f.Styles = append(f.Styles, StyleShare{Style: style, Share: n / styled})
	}
	slices.SortFunc(f.Styles, func(a, b StyleShare) int {
		return cmp.Or(cmp.Compare(b.Share, a.Share), cmp.Compare(a.Style, b.Style))
	})
	return f
}
