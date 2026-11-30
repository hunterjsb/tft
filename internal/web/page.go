package web

import (
	"bytes"
	"cmp"
	"embed"
	"fmt"
	"html/template"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hunterjsb/tft/internal/analysis"
	"github.com/hunterjsb/tft/internal/meta"
)

//go:embed *.html
var pageFS embed.FS

var templates = template.Must(template.ParseFS(pageFS, "*.html"))

const (
	rollingWindow  = 10 // games averaged into one point of the trend line
	rollingMinimum = 5  // games needed before the line starts
	recentRows     = 15 // games listed before the full table
	recentGames    = 20 // games behind each tile's "last 20" figure
	compRows       = 8  // comps listed before the full table
)

type view struct {
	Player string
	Ranks  []string
	Modes  []option
	Sets   []option

	Tiles   []tile
	Chart   *chart
	Places  []placeRow
	Comps   comps
	Games   []gameRow // newest first
	Recent  int
	Window  int
	Sync    string
	Reload  bool // the history is still arriving
	NoGames bool
}

type option struct {
	Value, Label string
	Selected     bool
}

type tile struct {
	Label, Value, Note string
}

// chart positions are percentages of the plot area, so the page lays it out
// at any width without measuring.
type chart struct {
	Path     string  // SVG path over a 100x100 box
	YTicks   []tick  // Pos from the top
	XTicks   []tick  // Pos from the left
	LobbyAvg *tick   // where an average player sits, if in view
	EndY     float64 // the line's last point, from the top
	EndLabel string
	Points   []point // read by the hover script
}

type tick struct {
	Pos   float64
	Label string
}

type point struct {
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Avg   string  `json:"avg"`
	Place string  `json:"place"`
	Date  string  `json:"date"`
}

type placeRow struct {
	Label  string
	Count  int
	Share  string  // of all games, e.g. "14%"
	Length float64 // bar length as a fraction of the longest bar
}

// comps is what a player ended their games on, by meta comp.
type comps struct {
	Rows    []compRow // most played first
	Games   int       // games the rows cover
	Styles  string    // share of games by how the comp levels
	Shown   int
	MetaAvg bool // MetaTFT's averages are comparable: the mode has eight places
}

type compRow struct {
	Name, Style string
	Games       int
	Share       string  // of the games covered
	Avg         string  // the player's average place on it
	Meta        string  // MetaTFT's average place; "" where it does not compare
	Length      float64 // bar length as a fraction of the longest bar
}

type gameRow struct {
	Date, Mode, Place, Comp, Avg string
	Level                        int
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/":
	case "/lobby":
		s.serveLobby(w)
		return
	default:
		http.NotFound(w, r)
		return
	}
	s.mu.RLock()
	model, data := s.model, s.static
	s.mu.RUnlock()
	games := analysis.History(s.account.PUUID, s.store.PlayerMatches(s.account.PUUID), model, data)
	v := s.buildView(games, model, r.URL.Query().Get("mode"), r.URL.Query().Get("set"))
	renderPage(w, "page.html", v)
}

// renderPage writes a whole page or none of it: a template that fails halfway
// must not leave half a page behind a 200.
func renderPage(w http.ResponseWriter, name string, view any) {
	var page bytes.Buffer
	if err := templates.ExecuteTemplate(&page, name, view); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "the page could not be rendered", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(page.Bytes())
}

func (s *Server) buildView(all []analysis.Game, model *meta.Model, wantMode, wantSet string) view {
	s.mu.RLock()
	status, ranks := s.status, s.ranks
	s.mu.RUnlock()

	v := view{
		Player: s.account.GameName + "#" + s.account.TagLine,
		Recent: recentRows,
		Window: rollingWindow,
		Reload: status.Total > 0,
	}
	for _, rank := range ranks {
		if rank.Tier == "" {
			continue
		}
		tier := strings.ToUpper(rank.Tier[:1]) + strings.ToLower(rank.Tier[1:])
		line := fmt.Sprintf("%s %s, %d LP", tier, rank.Rank, rank.LeaguePoints)
		switch rank.QueueType {
		case "RANKED_TFT":
			v.Ranks = append([]string{"Ranked: " + line}, v.Ranks...)
		case "RANKED_TFT_DOUBLE_UP":
			v.Ranks = append(v.Ranks, "Double Up: "+line)
		}
	}
	switch {
	case status.Total > 0:
		v.Sync = fmt.Sprintf("Fetching history: %d of %d matches", status.Done, status.Total)
	case status.Err != "":
		v.Sync = "Last sync failed: " + status.Err
	case !status.LastSync.IsZero():
		v.Sync = fmt.Sprintf("%d matches stored, synced %s", s.store.Len(), status.LastSync.Format("Jan 2 15:04"))
	}

	// Mode first, then set: a set only offers itself where that mode was played.
	mode := pick(wantMode, modesOf(all))
	games := filter(all, func(g analysis.Game) bool { return g.Mode == mode })
	sets := setsOf(games)
	set := pick(wantSet, append(sets, "all"))
	if set != "all" {
		games = filter(games, func(g analysis.Game) bool { return strconv.Itoa(g.Set) == set })
	}

	for _, m := range modesOf(all) {
		v.Modes = append(v.Modes, option{Value: m, Label: m, Selected: m == mode})
	}
	for _, n := range sets {
		v.Sets = append(v.Sets, option{Value: n, Label: "Set " + n, Selected: n == set})
	}
	v.Sets = append(v.Sets, option{Value: "all", Label: "All sets", Selected: set == "all"})

	if len(games) == 0 {
		v.NoGames = true
		return v
	}

	places := games[0].Places
	placements := make([]int, len(games))
	for i, game := range games {
		placements[i] = game.Placement
	}
	rolling := rollingAverage(placements)

	v.Tiles = tiles(placements, places)
	v.Chart = buildChart(games, rolling, places)
	v.Places = distribution(placements, places)
	v.Comps = compsPlayed(games, places)
	for i := len(games) - 1; i >= 0; i-- {
		game := games[i]
		row := gameRow{
			Date:  game.Played.Format("Jan 2, 2006"),
			Mode:  game.Mode,
			Place: ordinal(game.Placement),
			Level: game.Level,
			Comp:  comp(game, model),
		}
		if !math.IsNaN(rolling[i]) {
			row.Avg = fmt.Sprintf("%.2f", rolling[i])
		}
		v.Games = append(v.Games, row)
	}
	return v
}

// modesOf lists the modes played: Ranked first, as the default view, then
// the rest by games played.
func modesOf(games []analysis.Game) []string {
	counts := make(map[string]int)
	for _, game := range games {
		counts[game.Mode]++
	}
	modes := make([]string, 0, len(counts))
	for m := range counts {
		modes = append(modes, m)
	}
	slices.SortFunc(modes, func(a, b string) int {
		if a == "Ranked" {
			return -1
		}
		if b == "Ranked" {
			return 1
		}
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
	return modes
}

// setsOf lists the sets played, newest first.
func setsOf(games []analysis.Game) []string {
	var numbers []int
	for _, game := range games {
		if !slices.Contains(numbers, game.Set) {
			numbers = append(numbers, game.Set)
		}
	}
	slices.Sort(numbers)
	slices.Reverse(numbers)
	sets := make([]string, len(numbers))
	for i, n := range numbers {
		sets[i] = strconv.Itoa(n)
	}
	return sets
}

// pick returns want if it is on offer, else the first choice.
func pick(want string, choices []string) string {
	if slices.Contains(choices, want) || len(choices) == 0 {
		return want
	}
	return choices[0]
}

func filter(games []analysis.Game, keep func(analysis.Game) bool) []analysis.Game {
	var kept []analysis.Game
	for _, game := range games {
		if keep(game) {
			kept = append(kept, game)
		}
	}
	return kept
}

// rollingAverage gives, for each game, the mean placement of it and the games
// before it, up to rollingWindow. It is NaN until rollingMinimum games exist.
func rollingAverage(placements []int) []float64 {
	averages := make([]float64, len(placements))
	for i := range placements {
		start := max(0, i-rollingWindow+1)
		if i-start+1 < rollingMinimum {
			averages[i] = math.NaN()
			continue
		}
		sum := 0
		for _, p := range placements[start : i+1] {
			sum += p
		}
		averages[i] = float64(sum) / float64(i-start+1)
	}
	return averages
}

func tiles(placements []int, places int) []tile {
	topHalf := places / 2
	summarize := func(ps []int) (avg, top, wins float64) {
		for _, p := range ps {
			avg += float64(p)
			if p <= topHalf {
				top++
			}
			if p == 1 {
				wins++
			}
		}
		n := float64(len(ps))
		return avg / n, top / n * 100, wins / n * 100
	}

	avg, top, wins := summarize(placements)
	out := []tile{
		{Label: "Games", Value: strconv.Itoa(len(placements))},
		{Label: "Average placement", Value: fmt.Sprintf("%.2f", avg)},
		{Label: fmt.Sprintf("Top %d", topHalf), Value: fmt.Sprintf("%.0f%%", top)},
		{Label: "Wins", Value: fmt.Sprintf("%.0f%%", wins)},
	}
	if len(placements) > recentGames {
		avg, top, wins := summarize(placements[len(placements)-recentGames:])
		out[1].Note = fmt.Sprintf("%.2f over the last %d", avg, recentGames)
		out[2].Note = fmt.Sprintf("%.0f%% over the last %d", top, recentGames)
		out[3].Note = fmt.Sprintf("%.0f%% over the last %d", wins, recentGames)
	}
	return out
}

func distribution(placements []int, places int) []placeRow {
	counts := make([]int, places+1)
	for _, p := range placements {
		if p >= 1 && p <= places {
			counts[p]++
		}
	}
	most := slices.Max(counts)
	rows := make([]placeRow, 0, places)
	for place := 1; place <= places; place++ {
		rows = append(rows, placeRow{
			Label:  ordinal(place),
			Count:  counts[place],
			Share:  fmt.Sprintf("%.0f%%", float64(counts[place])/float64(len(placements))*100),
			Length: float64(counts[place]) / float64(most),
		})
	}
	return rows
}

func buildChart(games []analysis.Game, rolling []float64, places int) *chart {
	first := slices.IndexFunc(rolling, func(v float64) bool { return !math.IsNaN(v) })
	if first < 0 || len(rolling)-first < 2 {
		return nil
	}
	games, rolling = games[first:], rolling[first:]

	// Whole placements bound the view; first place sits at the top.
	lo, hi := math.Floor(slices.Min(rolling)), math.Ceil(slices.Max(rolling))
	if hi-lo < 2 {
		lo, hi = max(1, lo-1), min(float64(places), hi+1)
	}
	yOf := func(v float64) float64 { return (v - lo) / (hi - lo) * 100 }
	xOf := func(i int) float64 { return float64(i) / float64(len(rolling)-1) * 100 }

	c := &chart{}
	var path strings.Builder
	for i, avg := range rolling {
		command := "L"
		if i == 0 {
			command = "M"
		}
		fmt.Fprintf(&path, "%s%.2f %.2f ", command, xOf(i), yOf(avg))
		c.Points = append(c.Points, point{
			X:     xOf(i),
			Y:     yOf(avg),
			Avg:   fmt.Sprintf("%.2f", avg),
			Place: ordinal(games[i].Placement),
			Date:  games[i].Played.Format("Jan 2, 2006"),
		})
	}
	c.Path = strings.TrimSpace(path.String())

	for v := lo; v <= hi; v++ {
		c.YTicks = append(c.YTicks, tick{Pos: yOf(v), Label: strconv.Itoa(int(v))})
	}
	const xTicks = 5
	for t := range xTicks {
		i := t * (len(rolling) - 1) / (xTicks - 1)
		label := shortDate(games[i].Played, games[0].Played, games[len(games)-1].Played)
		// Games bunch into sessions, so neighbouring ticks often share a date.
		if n := len(c.XTicks); n > 0 && c.XTicks[n-1].Label == label {
			continue
		}
		c.XTicks = append(c.XTicks, tick{Pos: xOf(i), Label: label})
	}
	if avg := float64(places+1) / 2; avg > lo && avg < hi {
		c.LobbyAvg = &tick{Pos: yOf(avg), Label: fmt.Sprintf("%.1f", avg)}
	}
	c.EndY = yOf(rolling[len(rolling)-1])
	c.EndLabel = fmt.Sprintf("%.2f", rolling[len(rolling)-1])
	return c
}

// shortDate drops the year when the whole axis falls inside one.
func shortDate(t, first, last time.Time) string {
	if first.Year() == last.Year() {
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2006")
}

func compsPlayed(games []analysis.Game, places int) comps {
	uses := analysis.CompUses(games)
	c := comps{Shown: compRows, MetaAvg: places == 8}
	most := 0
	for _, use := range uses {
		c.Games += use.Games
		most = max(most, use.Games)
	}
	share := func(n int) string { return fmt.Sprintf("%.0f%%", float64(n)/float64(c.Games)*100) }

	var styles []string
	styleGames := make(map[string]int)
	for _, use := range uses {
		row := compRow{
			Name:   "No clear comp",
			Games:  use.Games,
			Share:  share(use.Games),
			Avg:    fmt.Sprintf("%.2f", use.AvgPlace),
			Length: float64(use.Games) / float64(most),
		}
		if c.MetaAvg {
			row.Meta = "–"
		}
		style := "no clear comp"
		if comp := use.Comp; comp != nil {
			row.Name, row.Style = comp.Name, comp.Style
			if c.MetaAvg && comp.AvgPlace > 0 {
				row.Meta = fmt.Sprintf("%.2f", comp.AvgPlace)
			}
			// Which level a reroll comp stops on follows from its carry's cost.
			style, _, _ = strings.Cut(comp.Style, " at ")
		}
		c.Rows = append(c.Rows, row)
		if style != "" {
			if styleGames[style] == 0 {
				styles = append(styles, style)
			}
			styleGames[style] += use.Games
		}
	}
	slices.SortStableFunc(styles, func(a, b string) int { return cmp.Compare(styleGames[b], styleGames[a]) })
	for i, style := range styles {
		styles[i] = fmt.Sprintf("%s %s", style, share(styleGames[style]))
	}
	c.Styles = strings.Join(styles, ", ")
	return c
}

// comp names a game's final board: its meta comp, or failing that its
// biggest traits.
func comp(game analysis.Game, model *meta.Model) string {
	if game.Comp != nil {
		return game.Comp.Name
	}
	var parts []string
	for _, trait := range game.Traits[:min(3, len(game.Traits))] {
		name, ok := model.Name(trait.Name)
		if !ok {
			name = analysis.CleanName(trait.Name)
		}
		parts = append(parts, fmt.Sprintf("%s %d", name, trait.NumUnits))
	}
	return strings.Join(parts, " · ")
}

func ordinal(n int) string {
	suffix := "th"
	switch {
	case n%100 >= 11 && n%100 <= 13:
	case n%10 == 1:
		suffix = "st"
	case n%10 == 2:
		suffix = "nd"
	case n%10 == 3:
		suffix = "rd"
	}
	return strconv.Itoa(n) + suffix
}
