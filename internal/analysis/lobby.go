package analysis

import (
	"cmp"
	"slices"
	"sync"
	"time"

	"github.com/hunterjsb/tft/internal/riot"
)

// LobbyProfile is every player in a live game, profiled, plus what they share.
type LobbyProfile struct {
	GameID          int64            `json:"gameId"`
	Profiles        []*PlayerProfile `json:"profiles"`        // in the game's participant order
	ContestedTraits []TraitFrequency `json:"contestedTraits"` // share of the lobby favouring each trait
	AvgPlacement    float64          `json:"avgPlacement"`
	TopFourRate     float64          `json:"topFourRate"`
}

// AnalyzeLobby profiles every player in a live game. A player who cannot be
// profiled keeps their seat with AnalyzedGames 0.
func (a *Analyzer) AnalyzeLobby(game *riot.CurrentGameInfo) *LobbyProfile {
	profiles := make([]*PlayerProfile, len(game.Participants))

	var wg sync.WaitGroup
	slots := make(chan struct{}, 4)
	for i, participant := range game.Participants {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()

			profile, err := a.AnalyzePlayer(game.PlatformID, participant.PUUID)
			if err != nil {
				profile = &PlayerProfile{PUUID: participant.PUUID, LastUpdated: time.Now()}
			}
			profiles[i] = profile
		}()
	}
	wg.Wait()

	lobby := &LobbyProfile{GameID: game.GameID, Profiles: profiles}
	if len(profiles) == 0 {
		return lobby
	}

	profiled := 0
	favoured := make(map[string]int)
	for _, profile := range profiles {
		if profile.AnalyzedGames > 0 {
			lobby.AvgPlacement += profile.PlayStyle.AveragePlacement
			lobby.TopFourRate += profile.PlayStyle.TopFourRate
			profiled++
		}
		for _, trait := range profile.CompPreference.FavoriteTraits[:min(3, len(profile.CompPreference.FavoriteTraits))] {
			favoured[trait.Name]++
		}
	}
	if profiled > 0 {
		lobby.AvgPlacement /= float64(profiled)
		lobby.TopFourRate /= float64(profiled)
	}

	for name, count := range favoured {
		lobby.ContestedTraits = append(lobby.ContestedTraits, TraitFrequency{Name: name, Frequency: float64(count) / float64(len(profiles))})
	}
	slices.SortFunc(lobby.ContestedTraits, func(a, b TraitFrequency) int {
		return cmp.Or(cmp.Compare(b.Frequency, a.Frequency), cmp.Compare(a.Name, b.Name))
	})
	return lobby
}
