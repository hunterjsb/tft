// Package web serves one player's match history as a page.
package web

import (
	"context"
	"log"
	"sync"
	"time"

	"github.com/hunterjsb/tft/internal/meta"
	"github.com/hunterjsb/tft/internal/riot"
	"github.com/hunterjsb/tft/internal/store"
)

// A game ends at most this long before its match shows up on the page.
const refreshEvery = 2 * time.Minute

// MetaTFT's comp statistics move through the day; its clustering changes
// about once a patch. A day-old copy names boards the same.
const (
	metaMaxAge     = 24 * time.Hour
	metaCheckEvery = time.Hour
)

type Server struct {
	store    *store.Store
	source   store.Source
	account  *riot.Account
	platform string
	metaDir  string // where the comp model is kept; "" for no comps

	mu     sync.RWMutex
	status syncStatus
	ranks  []riot.LeagueEntry
	model  *meta.Model
}

type syncStatus struct {
	Done, Total int       // matches fetched in the running backfill; Total 0 when none runs
	LastSync    time.Time // zero until the first sync finishes
	Err         string
}

func New(st *store.Store, account *riot.Account, platform, metaDir string) *Server {
	return &Server{store: st, source: store.Riot, account: account, platform: platform, metaDir: metaDir}
}

// Sync keeps the store current until ctx ends: the whole history once, then
// the newest games on a timer.
func (s *Server) Sync(ctx context.Context) {
	s.loadMeta()
	s.loadRanks()
	added, err := s.store.Backfill(s.source, s.platform, s.account.PUUID, func(done, total int) {
		s.mu.Lock()
		s.status.Done, s.status.Total = done, total
		s.mu.Unlock()
	})
	log.Printf("backfill: %d matches added, %d stored", added, s.store.Len())
	s.finishSync(err)

	ticker := time.NewTicker(refreshEvery)
	defer ticker.Stop()
	metaTicker := time.NewTicker(metaCheckEvery)
	defer metaTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-metaTicker.C:
			s.loadMeta()
		case <-ticker.C:
			added, err := s.store.Refresh(s.source, s.platform, s.account.PUUID)
			if added > 0 {
				log.Printf("refresh: %d new matches", added)
			}
			s.finishSync(err)
		}
	}
}

func (s *Server) finishSync(err error) {
	s.loadRanks()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Done, s.status.Total = 0, 0
	s.status.Err = ""
	if err != nil {
		log.Printf("sync: %v", err)
		s.status.Err = err.Error()
		return
	}
	s.status.LastSync = time.Now()
}

// loadRanks keeps the last known ranks when Riot does not answer.
func (s *Server) loadRanks() {
	ranks, err := riot.GetLeagueEntries(s.platform, s.account.PUUID)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.ranks = ranks
	s.mu.Unlock()
}

// loadMeta keeps the comp model under a day old, and keeps the stored one
// when MetaTFT does not answer.
func (s *Server) loadMeta() {
	if s.metaDir == "" {
		return
	}
	model, fetched, err := meta.Read(s.metaDir)
	if err != nil || time.Since(fetched) > metaMaxAge {
		fresh, err := meta.Fetch(s.metaDir)
		if err != nil {
			log.Printf("meta comps: %v", err)
		} else {
			model = fresh
			log.Printf("meta comps: fetched %d comps for %s", len(model.Comps), model.Set)
		}
	}
	if model == nil {
		return
	}
	s.mu.Lock()
	s.model = model
	s.mu.Unlock()
}
