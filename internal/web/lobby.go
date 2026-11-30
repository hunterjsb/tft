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
	leanFloor       = 0.25 // share of recent games at which a player leans to a carry
	stripGames      = 6    // recent games shown at a glance, and in full on request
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
	Progress  string
	Reload    int // seconds until the page reloads itself
	Contested []contest
	Check     string // for a finished game: how the forecast compared with what was played
	Shown     int    // games behind each forecast
	Players   []playerCard
}

// contest is a carry more than one player leans to.
type contest struct {
	Carry   unitIcon
	Players string
}

type playerCard struct {
	Name, Tag string
	Self      bool
	Note      string // their main style and how many games it rests on
	Played    *board // what they played in the finished game
	Leans     []leanRow
	Recent    []board // newest first
}

type leanRow struct {
	Carry         unitIcon
	Share, Detail string
	Items         []icon // what they usually put on it
}

// board is one game. At a glance it is its carry and a place; in full it is
// the three best-equipped units with their items, and the main traits.
type board struct {
	Place, When, Detail string
	Carry               unitIcon
	Units               []unitIcon
	Traits              []traitChip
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

	v := lobbyView{Player: s.account.GameName + "#" + s.account.TagLine, Reload: 30, Shown: analysis.ForecastGames}
	if lob == nil {
		v.Title = "No game on, and none stored yet."
		return v
	}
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

	// Only the set being played says anything about the next game.
	set := 0
	leaning := make(map[string][]string)
	var checked, first, topThree int
	for i, puuid := range lob.PUUIDs {
		matches := s.store.PlayerMatches(puuid)
		games := analysis.History(puuid, matches, model, look.data)
		card := playerCard{Name: fmt.Sprintf("Player %d", i+1), Self: i == 0}
		if len(matches) > 0 {
			latest := matches[len(matches)-1].Participant(puuid)
			card.Name, card.Tag = latest.RiotIDGameName, latest.RiotIDGameName+"#"+latest.RiotIDTagline
		}
		if i == 0 && len(games) > 0 {
			set = games[len(games)-1].Set
		}

		// For a finished game the forecast is the one that stood going in, so
		// it can be held against what the player went on to play.
		var played *analysis.Game
		if !lob.Live {
			if at := slices.IndexFunc(games, func(g analysis.Game) bool { return g.MatchID == lob.ID }); at >= 0 {
				played, games = &games[at], games[:at]
			}
		}
		games = filter(games, func(g analysis.Game) bool { return g.Set == set })
		forecast := analysis.Predict(games)

		if played != nil {
			row := look.board(*played)
			card.Played = &row
			if len(played.Carries) > 0 && len(forecast.Carries) > 0 {
				checked++
				at := slices.IndexFunc(forecast.Carries, func(l analysis.Lean) bool { return l.Carry == played.Carries[0].CharacterID })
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
			card.Note = "last " + plural(forecast.Games, "game")
		}
		if len(forecast.Styles) > 0 {
			card.Note = fmt.Sprintf("%s %s · %s", forecast.Styles[0].Style, percent(forecast.Styles[0].Share), card.Note)
		}
		for _, lean := range forecast.Carries[:min(leansShown, len(forecast.Carries))] {
			row := leanRow{Carry: look.unit(lean.Carry), Share: percent(lean.Share), Detail: plural(lean.Games, "game")}
			if lean.AvgPlace > 0 {
				row.Detail += fmt.Sprintf(", average place %.1f", lean.AvgPlace)
			}
			for _, item := range lean.Items {
				row.Items = append(row.Items, look.item(item))
			}
			card.Leans = append(card.Leans, row)
			if lean.Share >= leanFloor {
				name := card.Name
				if card.Self {
					name = "you"
				}
				leaning[lean.Carry] = append(leaning[lean.Carry], fmt.Sprintf("%s %s", name, percent(lean.Share)))
			}
		}
		for n := len(games) - 1; n >= 0 && len(card.Recent) < stripGames; n-- {
			card.Recent = append(card.Recent, look.board(games[n]))
		}
		v.Players = append(v.Players, card)
	}

	for carry, players := range leaning {
		if len(players) > 1 {
			v.Contested = append(v.Contested, contest{Carry: look.unit(carry), Players: strings.Join(players, ", ")})
		}
	}
	slices.SortFunc(v.Contested, func(a, b contest) int {
		return cmp.Or(cmp.Compare(strings.Count(b.Players, ","), strings.Count(a.Players, ",")), cmp.Compare(a.Carry.Name, b.Carry.Name))
	})
	if checked > 0 {
		v.Check = fmt.Sprintf("Going into this game, the first pick was the carry played for %d of %d players, and the carry played was among the top %d for %d.",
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

// equipped is a unit as it stood on a board: its stars and its items.
func (c catalog) equipped(unit riot.UnitDto) unitIcon {
	shown := c.unit(unit.CharacterID)
	shown.Stars = strings.Repeat("★", unit.Tier)
	for _, item := range unit.ItemNames {
		shown.Items = append(shown.Items, c.item(item))
	}
	return shown
}

func (c catalog) board(game analysis.Game) board {
	row := board{Place: ordinal(game.Placement), When: game.Played.Format("Jan 2")}
	if game.Places != 8 {
		row.When += " · " + game.Mode
	}
	if len(game.Carries) > 0 {
		row.Carry = c.equipped(game.Carries[0])
	}
	row.Detail = strings.TrimSpace(fmt.Sprintf("%s %s, %s, %s", row.Carry.Name, row.Carry.Stars, row.Place, row.When))

	units := slices.Clone(game.Units)
	slices.SortStableFunc(units, func(a, b riot.UnitDto) int {
		return cmp.Or(cmp.Compare(len(b.ItemNames), len(a.ItemNames)), cmp.Compare(b.Tier, a.Tier), cmp.Compare(b.Rarity, a.Rarity))
	})
	for _, unit := range units[:min(carriesShown, len(units))] {
		if len(unit.ItemNames) > 0 {
			row.Units = append(row.Units, c.equipped(unit))
		}
	}
	for _, trait := range game.Traits[:min(3, len(game.Traits))] {
		row.Traits = append(row.Traits, traitChip{icon: c.trait(trait.Name), Count: trait.NumUnits})
	}
	return row
}
