// Package analysis turns TFT match history into player and lobby profiles.
package analysis

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/hunterjsb/tft/internal/riot"
)

// PlayerProfile is what a player's recent games say about how they play.
type PlayerProfile struct {
	PUUID          string                `json:"puuid"`
	AnalyzedGames  int                   `json:"analyzedGames"`
	LastUpdated    time.Time             `json:"lastUpdated"`
	PlayStyle      PlayStyleProfile      `json:"playStyle"`
	CompPreference CompPreferenceProfile `json:"compPreference"`
	ItemPreference ItemPreferenceProfile `json:"itemPreference"`
	Performance    PerformanceProfile    `json:"performance"`
}

type PlayStyleProfile struct {
	EconomyStyle     string  `json:"economyStyle"`     // "greedy", "balanced", "aggressive"
	LevelingPattern  string  `json:"levelingPattern"`  // "fast", "slow", "adaptive"
	TopFourRate      float64 `json:"topFourRate"`      // 0-1
	AveragePlacement float64 `json:"averagePlacement"` // 1-8
}

type CompPreferenceProfile struct {
	FavoriteTraits []TraitFrequency `json:"favoriteTraits"`
	FavoriteUnits  []UnitFrequency  `json:"favoriteUnits"`
}

type ItemPreferenceProfile struct {
	FavoriteItems []ItemFrequency `json:"favoriteItems"`
}

type PerformanceProfile struct {
	RecentForm        []int   `json:"recentForm"`        // last 10 placements, oldest first
	ConsistencyScore  float64 `json:"consistencyScore"`  // 0-1, higher is steadier
	ClimbingTrend     string  `json:"climbingTrend"`     // "climbing", "stable", "declining"
	HighRollGames     int     `json:"highRollGames"`     // 1st or 2nd
	LowRollGames      int     `json:"lowRollGames"`      // 7th or 8th
	AverageGameLength float64 `json:"averageGameLength"` // seconds survived
}

// TraitFrequency is the share of games (0-1) in which a trait was active.
type TraitFrequency struct {
	Name      string  `json:"name"`
	Frequency float64 `json:"frequency"`
}

// UnitFrequency is the share of games (0-1) in which a unit was on the board.
type UnitFrequency struct {
	CharacterID string  `json:"characterId"`
	Frequency   float64 `json:"frequency"`
}

// ItemFrequency is an item's share (0-1) of all items the player built.
type ItemFrequency struct {
	Name      string  `json:"name"`
	Frequency float64 `json:"frequency"`
}

// Analyzer fetches match history and profiles players from it. One Analyzer
// is meant to be shared, so its caches spare the rate limit.
type Analyzer struct {
	MaxGames int // most recent games read per player
	MinGames int // fewer than this is too little to profile

	matches  *ttlMap[*riot.MatchDto] // by match id
	matchIDs *ttlMap[[]string]       // by PUUID
}

func NewAnalyzer() *Analyzer {
	return &Analyzer{
		MaxGames: 20,
		MinGames: 5,
		// A finished match never changes; its TTL only bounds memory.
		matches: newTTLMap[*riot.MatchDto](24 * time.Hour),
		// Games run 30+ minutes, so a list this old is still current within a lobby.
		matchIDs: newTTLMap[[]string](5 * time.Minute),
	}
}

// AnalyzePlayer profiles a player from their most recent games.
func (a *Analyzer) AnalyzePlayer(platform, puuid string) (*PlayerProfile, error) {
	ids, ok := a.matchIDs.get(puuid)
	if !ok {
		var err error
		ids, err = riot.GetTFTMatchIDsByPUUID(platform, puuid, 0, a.MaxGames)
		if err != nil {
			return nil, fmt.Errorf("match history: %w", err)
		}
		a.matchIDs.set(puuid, ids)
	}

	var matches []*riot.MatchDto
	var fetchErr error
	for _, id := range ids {
		match, ok := a.matches.get(id)
		if !ok {
			var err error
			match, err = riot.GetTFTMatchByID(id)
			if err != nil {
				fetchErr = err
				continue
			}
			a.matches.set(id, match)
		}
		matches = append(matches, match)
	}

	if len(matches) < a.MinGames {
		if fetchErr != nil {
			return nil, fmt.Errorf("fetching matches: %w", fetchErr)
		}
		return nil, fmt.Errorf("insufficient games for analysis: %d (minimum %d)", len(matches), a.MinGames)
	}
	return BuildProfile(puuid, matches), nil
}

// BuildProfile profiles a player from matches they played, given in any order.
func BuildProfile(puuid string, matches []*riot.MatchDto) *PlayerProfile {
	// Oldest first: recent form and trend read the tail as the present.
	sorted := slices.Clone(matches)
	slices.SortFunc(sorted, func(a, b *riot.MatchDto) int {
		return cmp.Compare(a.Info.GameDatetime, b.Info.GameDatetime)
	})

	var games []riot.ParticipantDto
	for _, match := range sorted {
		if player := match.Participant(puuid); player != nil {
			games = append(games, *player)
		}
	}

	profile := &PlayerProfile{PUUID: puuid, AnalyzedGames: len(games), LastUpdated: time.Now()}
	if len(games) == 0 {
		return profile
	}
	profile.PlayStyle = playStyle(games)
	profile.CompPreference = compPreference(games)
	profile.ItemPreference = itemPreference(games)
	profile.Performance = performance(games)
	return profile
}

func playStyle(games []riot.ParticipantDto) PlayStyleProfile {
	placements, topFours := 0, 0
	for _, game := range games {
		placements += game.Placement
		if game.Placement <= 4 {
			topFours++
		}
	}
	n := float64(len(games))
	return PlayStyleProfile{
		AveragePlacement: float64(placements) / n,
		TopFourRate:      float64(topFours) / n,
		EconomyStyle:     economyStyle(games),
		LevelingPattern:  levelingPattern(games),
	}
}

func compPreference(games []riot.ParticipantDto) CompPreferenceProfile {
	traits := make(map[string]int)
	units := make(map[string]int)
	for _, game := range games {
		for _, trait := range game.Traits {
			if trait.TierCurrent > 0 {
				traits[trait.Name]++
			}
		}
		for _, unit := range game.Units {
			units[unit.CharacterID]++
		}
	}

	n := float64(len(games))
	var pref CompPreferenceProfile
	for name, count := range traits {
		pref.FavoriteTraits = append(pref.FavoriteTraits, TraitFrequency{Name: name, Frequency: float64(count) / n})
	}
	for id, count := range units {
		pref.FavoriteUnits = append(pref.FavoriteUnits, UnitFrequency{CharacterID: id, Frequency: float64(count) / n})
	}
	slices.SortFunc(pref.FavoriteTraits, func(a, b TraitFrequency) int {
		return cmp.Or(cmp.Compare(b.Frequency, a.Frequency), cmp.Compare(a.Name, b.Name))
	})
	slices.SortFunc(pref.FavoriteUnits, func(a, b UnitFrequency) int {
		return cmp.Or(cmp.Compare(b.Frequency, a.Frequency), cmp.Compare(a.CharacterID, b.CharacterID))
	})
	return pref
}

func itemPreference(games []riot.ParticipantDto) ItemPreferenceProfile {
	items := make(map[string]int)
	total := 0
	for _, game := range games {
		for _, unit := range game.Units {
			for _, name := range unit.ItemNames {
				items[name]++
				total++
			}
		}
	}

	var pref ItemPreferenceProfile
	for name, count := range items {
		pref.FavoriteItems = append(pref.FavoriteItems, ItemFrequency{Name: name, Frequency: float64(count) / float64(total)})
	}
	slices.SortFunc(pref.FavoriteItems, func(a, b ItemFrequency) int {
		return cmp.Or(cmp.Compare(b.Frequency, a.Frequency), cmp.Compare(a.Name, b.Name))
	})
	return pref
}

func performance(games []riot.ParticipantDto) PerformanceProfile {
	var perf PerformanceProfile
	survived := 0.0
	for _, game := range games {
		perf.RecentForm = append(perf.RecentForm, game.Placement)
		if game.Placement <= 2 {
			perf.HighRollGames++
		}
		if game.Placement >= 7 {
			perf.LowRollGames++
		}
		survived += game.TimeEliminated
	}
	if len(perf.RecentForm) > 10 {
		perf.RecentForm = perf.RecentForm[len(perf.RecentForm)-10:]
	}
	perf.AverageGameLength = survived / float64(len(games))
	perf.ConsistencyScore = consistencyScore(perf.RecentForm)
	perf.ClimbingTrend = climbingTrend(perf.RecentForm)
	return perf
}

// economyStyle reads gold left at the end of a game as a proxy for how much
// a player banks.
func economyStyle(games []riot.ParticipantDto) string {
	goldLeft, richGames := 0, 0
	for _, game := range games {
		goldLeft += game.GoldLeft
		if game.GoldLeft >= 20 {
			richGames++
		}
	}
	avgGold := float64(goldLeft) / float64(len(games))
	richRate := float64(richGames) / float64(len(games))

	switch {
	case avgGold >= 15 || richRate >= 0.6:
		return "greedy"
	case avgGold <= 5 && richRate <= 0.2:
		return "aggressive"
	}
	return "balanced"
}

func levelingPattern(games []riot.ParticipantDto) string {
	levels, highGames := 0, 0
	for _, game := range games {
		levels += game.Level
		if game.Level >= 9 {
			highGames++
		}
	}
	avgLevel := float64(levels) / float64(len(games))
	highRate := float64(highGames) / float64(len(games))

	switch {
	case avgLevel >= 8.5 || highRate >= 0.4:
		return "fast"
	case avgLevel <= 7.0 && highRate <= 0.1:
		return "slow"
	}
	return "adaptive"
}

// consistencyScore maps placement variance onto 0-1, where 1 is the same
// placement every game.
func consistencyScore(placements []int) float64 {
	if len(placements) < 2 {
		return 0
	}
	mean := average(placements)
	variance := 0.0
	for _, placement := range placements {
		variance += (float64(placement) - mean) * (float64(placement) - mean)
	}
	variance /= float64(len(placements))
	return 1 / (1 + variance/4)
}

// climbingTrend compares the older half of a chronological run to the newer
// half. Lower placements are better.
func climbingTrend(placements []int) string {
	if len(placements) < 5 {
		return "unknown"
	}
	mid := len(placements) / 2
	older, newer := average(placements[:mid]), average(placements[mid:])

	switch {
	case newer < older-0.5:
		return "climbing"
	case newer > older+0.5:
		return "declining"
	}
	return "stable"
}

func average(values []int) float64 {
	sum := 0
	for _, v := range values {
		sum += v
	}
	return float64(sum) / float64(len(values))
}
