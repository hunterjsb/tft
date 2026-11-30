// Package store keeps finished matches on disk, exactly as Riot sent them.
// A finished match never changes, so a stored one is never fetched again.
package store

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/hunterjsb/tft/internal/riot"
)

// Match ids become file names, so their shape is checked first.
var validID = regexp.MustCompile(`^[A-Z0-9]+_[0-9]+$`)

type Store struct {
	dir string

	mu      sync.RWMutex
	matches map[string]*riot.MatchDto
}

// Open loads every match under dir, creating dir if it is missing.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}

	s := &Store{dir: dir, matches: make(map[string]*riot.MatchDto, len(files))}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var match riot.MatchDto
		if err := json.Unmarshal(raw, &match); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		s.matches[strings.TrimSuffix(filepath.Base(file), ".json")] = &match
	}
	return s, nil
}

func (s *Store) Has(id string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.matches[id]
	return ok
}

func (s *Store) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.matches)
}

// Put stores a match's raw JSON. The file is written whole or not at all.
func (s *Store) Put(id string, raw []byte) error {
	if !validID.MatchString(id) {
		return fmt.Errorf("match id %q is not a safe file name", id)
	}
	var match riot.MatchDto
	if err := json.Unmarshal(raw, &match); err != nil {
		return fmt.Errorf("match %s: %w", id, err)
	}

	path := filepath.Join(s.dir, id+".json")
	if err := os.WriteFile(path+".tmp", raw, 0o644); err != nil {
		return err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}

	s.mu.Lock()
	s.matches[id] = &match
	s.mu.Unlock()
	return nil
}

// PlayerMatches returns the stored matches a player was in, oldest first.
func (s *Store) PlayerMatches(puuid string) []*riot.MatchDto {
	s.mu.RLock()
	var matches []*riot.MatchDto
	for _, match := range s.matches {
		if match.Participant(puuid) != nil {
			matches = append(matches, match)
		}
	}
	s.mu.RUnlock()

	slices.SortFunc(matches, func(a, b *riot.MatchDto) int {
		return cmp.Compare(a.Info.GameDatetime, b.Info.GameDatetime)
	})
	return matches
}
