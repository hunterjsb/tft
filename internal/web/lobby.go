package web

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hunterjsb/tft/internal/analysis"
	"github.com/hunterjsb/tft/internal/meta"
	"github.com/hunterjsb/tft/internal/riot"
	"github.com/hunterjsb/tft/internal/static"
)

const (
	scoutGames      = analysis.ForecastGames // games fetched for each player in the lobby
	lobbyCheckEvery = 20 * time.Second       // how stale "is a game on" may be
	leansShown      = 3
	leanFloor       = 0.25 // share of recent games at which a player leans to a comp
	boardsShown     = 6
	carriesShown    = 3
)

// lobby is the eight players the page is about: the live game when one is
// on, else the last game played.
type lobby struct {
	ID     string // the live game's id, or the finished match's
	Live   bool
	Mode   string
	When   time.Time // when a live game started (zero while it loads), or a finished one ended
	PUUIDs []string  // the page's own player first
}

type scoutStatus struct {
	LobbyID     string
	Done, Total int
	Running     bool
	Err         string
}

type lobbyView struct {
	Player    string
	Title     string
	Live      bool
	Progress  string
	Reload    int // seconds until the page reloads itself
	NoModel   bool
	Contested []contest
	Check     string // for a finished game: how the forecast compared with what was played
	Players   []playerCard
}

// contest is a comp more than one player leans to.
type contest struct {
	Name    string
	Named   []namedIcon
	Players string
}

type playerCard struct {
	Name, Tag string
	Self      bool
	Note      string
	Played    *board // what they played in the finished game
	Leans     []leanRow
	Unnamed   string
	Styles    string
	Recent    []board // newest first
}

type leanRow struct {
	Name, Share, Detail string
	Named               []namedIcon
	Units               []unitIcon // the comp's usual board; first lean only
}

type board struct {
	Place, Comp, When string
	Carries           []unitIcon
	Traits            []traitChip
}

type icon struct {
	URL, Name string
}

type unitIcon struct {
	icon
	Cost  int
	Stars string
	Items []icon
}

type traitChip struct {
	icon
	Count int
}

// namedIcon is one of the traits or units a comp is named after.
type namedIcon struct {
	icon
	Unit bool
	Cost int
}

func (s *Server) serveLobby(w http.ResponseWriter) {
	lob := s.currentLobby()
	if lob != nil {
		s.ensureScout(lob)
	}
	renderPage(w, "lobby.html", s.lobbyView(lob))
}

// currentLobby asks Riot whether a game is on, at most every lobbyCheckEvery.
func (s *Server) currentLobby() *lobby {
	s.mu.RLock()
	lob, checked := s.lobby, s.lobbyChecked
	s.mu.RUnlock()
	if time.Since(checked) < lobbyCheckEvery {
		return lob
	}

	lob = s.findLobby()
	s.mu.Lock()
	s.lobby, s.lobbyChecked = lob, time.Now()
	s.mu.Unlock()
	return lob
}

func (s *Server) findLobby() *lobby {
	me := s.account.PUUID
	game, err := s.live(s.platform, me)
	if err == nil {
		lob := &lobby{
			ID:     strconv.FormatInt(game.GameID, 10),
			Live:   true,
			Mode:   analysis.QueueMode(int(game.GameQueueConfigID)),
			PUUIDs: []string{me},
		}
		if game.GameStartTime > 0 {
			lob.When = time.UnixMilli(game.GameStartTime)
		}
		for _, player := range game.Participants {
			if player.PUUID != me {
				lob.PUUIDs = append(lob.PUUIDs, player.PUUID)
			}
		}
		return lob
	}
	if !riot.IsStatus(err, http.StatusNotFound) {
		log.Printf("live game lookup: %v", err)
	}

	// No game on: the last one stands in, so the page always has a lobby.
	matches := s.store.PlayerMatches(me)
	for i := len(matches) - 1; i >= 0; i-- {
		match := matches[i]
		if len(match.Info.Participants) < 2 {
			continue
		}
		lob := &lobby{
			ID:     match.Metadata.MatchID,
			Mode:   analysis.Mode(match.Info),
			When:   time.UnixMilli(match.Info.GameDatetime),
			PUUIDs: []string{me},
		}
		for _, player := range match.Info.Participants {
			if player.PUUID != me {
				lob.PUUIDs = append(lob.PUUIDs, player.PUUID)
			}
		}
		return lob
	}
	return nil
}

// ensureScout fetches the lobby's histories in the background, once per lobby.
func (s *Server) ensureScout(lob *lobby) {
	s.mu.Lock()
	if s.scout.LobbyID == lob.ID {
		s.mu.Unlock()
		return
	}
	if s.stopScout != nil {
		s.stopScout()
	}
	ctx, stop := context.WithCancel(context.Background())
	s.stopScout = stop
	s.scout = scoutStatus{LobbyID: lob.ID, Running: true}
	s.mu.Unlock()

	go func() {
		err := s.store.Scout(ctx, s.source, s.platform, lob.PUUIDs, scoutGames, func(done, total int) {
			s.mu.Lock()
			if s.scout.LobbyID == lob.ID {
				s.scout.Done, s.scout.Total = done, total
			}
			s.mu.Unlock()
		})
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.scout.LobbyID != lob.ID {
			return
		}
		s.scout.Running = false
		if err != nil {
			log.Printf("scout: %v", err)
			s.scout.Err = err.Error()
		}
	}()
}

func (s *Server) lobbyView(lob *lobby) lobbyView {
	s.mu.RLock()
	model, scout := s.model, s.scout
	look := catalog{data: s.static, model: s.model}
	s.mu.RUnlock()

	v := lobbyView{Player: s.account.GameName + "#" + s.account.TagLine, Reload: 30, NoModel: model == nil}
	if lob == nil {
		v.Title = "No game on, and none stored yet."
		return v
	}
	v.Live = lob.Live
	switch {
	case lob.Live && lob.When.IsZero():
		v.Title = fmt.Sprintf("Live %s game, loading in", lob.Mode)
	case lob.Live:
		v.Title = fmt.Sprintf("Live %s game, started %s", lob.Mode, lob.When.Format("15:04"))
	default:
		v.Title = fmt.Sprintf("No game on. Showing your last one: %s, %s", lob.Mode, lob.When.Format("Jan 2 15:04"))
	}
	switch {
	case scout.Running && scout.Total == 0:
		v.Progress, v.Reload = "Listing each player's recent games", 3
	case scout.Running:
		v.Progress, v.Reload = fmt.Sprintf("Fetching histories: %d of %d matches", scout.Done, scout.Total), 4
	case scout.Err != "":
		v.Progress = "Some histories could not be fetched: " + scout.Err
	}

	leaning := make(map[*meta.Comp][]string)
	var checked, first, topThree int
	for i, puuid := range lob.PUUIDs {
		matches := s.store.PlayerMatches(puuid)
		games := analysis.History(puuid, matches, model)
		card := playerCard{Name: fmt.Sprintf("Player %d", i+1), Self: i == 0}
		if len(matches) > 0 {
			latest := matches[len(matches)-1].Participant(puuid)
			card.Name, card.Tag = latest.RiotIDGameName, latest.RiotIDGameName+"#"+latest.RiotIDTagline
		}

		// For a finished game the forecast is the one that stood going in, so
		// it can be held against what the player went on to play.
		var played *analysis.Game
		if !lob.Live {
			if at := slices.IndexFunc(games, func(g analysis.Game) bool { return g.MatchID == lob.ID }); at >= 0 {
				played, games = &games[at], games[:at]
			}
		}
		games = filter(games, func(g analysis.Game) bool { return g.HasMeta })
		forecast := analysis.Predict(games)

		if played != nil {
			row := look.board(*played)
			card.Played = &row
			if played.Comp != nil && len(forecast.Comps) > 0 {
				checked++
				at := slices.IndexFunc(forecast.Comps, func(l analysis.Lean) bool { return l.Comp == played.Comp })
				if at == 0 {
					first++
				}
				if at >= 0 && at < leansShown {
					topThree++
				}
			}
		}

		card.Note = "No games this set on record"
		if forecast.Games > 0 {
			card.Note = fmt.Sprintf("Last %s this set", plural(forecast.Games, "game"))
		}
		for n, lean := range forecast.Comps[:min(leansShown, len(forecast.Comps))] {
			row := leanRow{
				Name:   lean.Comp.Name,
				Share:  percent(lean.Share),
				Named:  look.named(lean.Comp),
				Detail: plural(lean.Games, "game"),
			}
			if lean.AvgPlace > 0 {
				row.Detail += fmt.Sprintf(", avg %.1f", lean.AvgPlace)
			}
			if lean.Comp.Style != "" {
				row.Detail = lean.Comp.Style + " · " + row.Detail
			}
			if n == 0 {
				for _, id := range lean.Comp.Units {
					row.Units = append(row.Units, look.unit(id))
				}
			}
			card.Leans = append(card.Leans, row)
			if lean.Share >= leanFloor {
				name := card.Name
				if card.Self {
					name = "you"
				}
				leaning[lean.Comp] = append(leaning[lean.Comp], fmt.Sprintf("%s %s", name, percent(lean.Share)))
			}
		}
		if forecast.Unnamed >= 0.1 {
			card.Unnamed = percent(forecast.Unnamed)
		}
		var styles []string
		for _, style := range forecast.Styles {
			styles = append(styles, fmt.Sprintf("%s %s", style.Style, percent(style.Share)))
		}
		card.Styles = strings.Join(styles, " · ")
		for n := len(games) - 1; n >= 0 && len(card.Recent) < boardsShown; n-- {
			card.Recent = append(card.Recent, look.board(games[n]))
		}
		v.Players = append(v.Players, card)
	}

	for comp, players := range leaning {
		if len(players) > 1 {
			v.Contested = append(v.Contested, contest{Name: comp.Name, Named: look.named(comp), Players: strings.Join(players, ", ")})
		}
	}
	slices.SortFunc(v.Contested, func(a, b contest) int {
		return cmp.Or(cmp.Compare(strings.Count(b.Players, ","), strings.Count(a.Players, ",")), cmp.Compare(a.Name, b.Name))
	})
	if checked > 0 {
		v.Check = fmt.Sprintf("Going into this game, the first pick was the comp played for %d of %d players, and the comp played was among the top %d for %d.",
			first, checked, leansShown, topThree)
	}
	return v
}

func percent(share float64) string { return fmt.Sprintf("%.0f%%", share*100) }

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// catalog resolves ids to what the page shows for them. Either source may be
// missing; an id nothing knows shows as its cleaned-up self, without an icon.
type catalog struct {
	data  *static.Data
	model *meta.Model
}

func (c catalog) name(id string, entry static.Entry, known bool) string {
	if known && entry.Name != "" {
		return entry.Name
	}
	if name, ok := c.model.Name(id); ok {
		return name
	}
	return analysis.CleanName(id)
}

func (c catalog) unit(id string) unitIcon {
	entry, ok := c.data.Unit(id)
	return unitIcon{icon: icon{URL: entry.Icon, Name: c.name(id, entry, ok)}, Cost: entry.Cost}
}

func (c catalog) trait(id string) icon {
	entry, ok := c.data.Trait(id)
	return icon{URL: entry.Icon, Name: c.name(id, entry, ok)}
}

func (c catalog) item(id string) icon {
	entry, ok := c.data.Item(id)
	return icon{URL: entry.Icon, Name: c.name(id, entry, ok)}
}

func (c catalog) named(comp *meta.Comp) []namedIcon {
	var icons []namedIcon
	for _, id := range comp.Named {
		if _, isTrait := c.data.Trait(id); isTrait {
			icons = append(icons, namedIcon{icon: c.trait(id)})
			continue
		}
		unit := c.unit(id)
		icons = append(icons, namedIcon{icon: unit.icon, Unit: true, Cost: unit.Cost})
	}
	return icons
}

// board is a game as one row: where it placed, what it was, and the units
// that carried it with their items.
func (c catalog) board(game analysis.Game) board {
	row := board{
		Place: ordinal(game.Placement),
		Comp:  "No clear comp",
		When:  game.Played.Format("Jan 2"),
	}
	if game.Comp != nil {
		row.Comp = game.Comp.Name
	}
	if game.Places != 8 {
		row.When += " · " + game.Mode
	}

	units := slices.Clone(game.Units)
	slices.SortStableFunc(units, func(a, b riot.UnitDto) int {
		return cmp.Or(cmp.Compare(len(b.ItemNames), len(a.ItemNames)), cmp.Compare(b.Tier, a.Tier), cmp.Compare(b.Rarity, a.Rarity))
	})
	for _, unit := range units[:min(carriesShown, len(units))] {
		// An itemless unit is no carry, unless the board has nothing better.
		if len(unit.ItemNames) == 0 && len(row.Carries) > 0 {
			break
		}
		carry := c.unit(unit.CharacterID)
		carry.Stars = strings.Repeat("★", unit.Tier)
		for _, item := range unit.ItemNames {
			carry.Items = append(carry.Items, c.item(item))
		}
		row.Carries = append(row.Carries, carry)
	}
	for _, trait := range game.Traits[:min(3, len(game.Traits))] {
		row.Traits = append(row.Traits, traitChip{icon: c.trait(trait.Name), Count: trait.NumUnits})
	}
	return row
}
