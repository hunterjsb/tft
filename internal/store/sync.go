package store

import (
	"context"

	"github.com/hunterjsb/tft/internal/riot"
)

// Riot's largest page of match ids.
const pageSize = 200

// Source is where matches come from: the Riot API outside of tests.
type Source interface {
	MatchIDs(platform, puuid string, start, count int) ([]string, error)
	MatchJSON(id string) ([]byte, error)
}

// Riot is the live Source.
var Riot Source = riotSource{}

type riotSource struct{}

func (riotSource) MatchIDs(platform, puuid string, start, count int) ([]string, error) {
	return riot.GetTFTMatchIDsByPUUID(platform, puuid, start, count)
}

func (riotSource) MatchJSON(id string) ([]byte, error) {
	return riot.GetTFTMatchJSON(id)
}

// Backfill stores every match of a player's history that is not on disk yet
// and returns how many it added. It walks the whole history, so one that
// was interrupted picks up where it stopped. progress may be nil.
func (s *Store) Backfill(src Source, platform, puuid string, progress func(done, total int)) (int, error) {
	var missing []string
	for start := 0; ; start += pageSize {
		ids, err := src.MatchIDs(platform, puuid, start, pageSize)
		if err != nil {
			return 0, err
		}
		for _, id := range ids {
			if !s.Has(id) {
				missing = append(missing, id)
			}
		}
		if len(ids) < pageSize {
			break
		}
	}
	return s.fetch(src, missing, progress)
}

// Refresh stores a player's newest matches. It reads one small page of
// history, which makes it cheap enough to poll.
func (s *Store) Refresh(src Source, platform, puuid string) (int, error) {
	ids, err := src.MatchIDs(platform, puuid, 0, 20)
	if err != nil {
		return 0, err
	}
	var missing []string
	for _, id := range ids {
		if !s.Has(id) {
			missing = append(missing, id)
		}
	}
	return s.fetch(src, missing, nil)
}

// Scout stores the newest count matches of each of several players. It
// fetches in rounds, every player's newest missing match first, so that when
// the rate limit cuts in each of them has about as many games as the others.
// One player or match that fails does not stop the rest; the first error is
// returned at the end.
func (s *Store) Scout(ctx context.Context, src Source, platform string, puuids []string, count int, progress func(done, total int)) error {
	var failed error
	missing := make([][]string, len(puuids))
	queued := make(map[string]bool) // lobby mates share matches
	total := 0
	for i, puuid := range puuids {
		ids, err := src.MatchIDs(platform, puuid, 0, count)
		if err != nil {
			if failed == nil {
				failed = err
			}
			continue
		}
		for _, id := range ids {
			if !s.Has(id) && !queued[id] {
				queued[id] = true
				missing[i] = append(missing[i], id)
				total++
			}
		}
	}
	progress(0, total)

	done := 0
	for round := range count {
		for _, ids := range missing {
			if round >= len(ids) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			raw, err := src.MatchJSON(ids[round])
			if err == nil {
				err = s.Put(ids[round], raw)
			}
			if err != nil && failed == nil {
				failed = err
			}
			done++
			progress(done, total)
		}
	}
	return failed
}

func (s *Store) fetch(src Source, ids []string, progress func(done, total int)) (int, error) {
	for i, id := range ids {
		raw, err := src.MatchJSON(id)
		if err != nil {
			return i, err
		}
		if err := s.Put(id, raw); err != nil {
			return i, err
		}
		if progress != nil {
			progress(i+1, len(ids))
		}
	}
	return len(ids), nil
}
