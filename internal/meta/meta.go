// Package meta names a final board after the meta comp it is closest to,
// using the comp model MetaTFT publishes for the current set.
package meta

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/hunterjsb/tft/internal/riot"
)

// A board less similar than this to every comp is no meta comp at all: an
// early exit, a mixed board, or something off the list.
const minFit = 0.5

// Comp is one meta comp: a cluster of similar final boards.
type Comp struct {
	ID       int
	Name     string   // its defining trait and carry, e.g. "Adaptor Master Yi"
	Named    []string // ids of the traits and units the name is made of
	Units    []string // ids of the usual final board, cheapest unit first
	Style    string   // how it levels: "Fast 8", "Reroll at 7", ...
	AvgPlace float64  // over the ranked games MetaTFT sampled; 0 when unknown

	centroid []float64
}

// Model is MetaTFT's comp clustering for one set. A board is a point with one
// coordinate per unit and trait, and each comp is the centroid of its boards.
type Model struct {
	Set   string // Riot's core name for the set, e.g. "TFTSet18"
	Comps []*Comp

	width       int
	unitColumn  map[string]int
	traitColumn map[string]int
	unit, trait weights
	names       map[string]string // unit and trait ids to display names
}

type weights struct {
	NumItems float64 `json:"num_items"`
	NumUnits float64 `json:"num_units"`
	Tier     float64 `json:"tier"`
	Constant float64 `json:"constant"`
}

// Classify returns the comp a final board belongs to, or nil when the board
// resembles none of them. A nil model classifies nothing.
func (m *Model) Classify(player *riot.ParticipantDto) *Comp {
	if m == nil {
		return nil
	}
	board := make([]float64, m.width)
	for _, unit := range player.Units {
		if col, ok := m.unitColumn[unit.CharacterID]; ok {
			weight := float64(len(unit.ItemNames))*m.unit.NumItems + float64(unit.Tier)*m.unit.Tier + m.unit.Constant
			// Two copies of a unit count once, as the stronger copy.
			board[col] = max(board[col], weight)
		}
	}
	for _, trait := range player.Traits {
		if col, ok := m.traitColumn[trait.Name]; ok && trait.TierCurrent > 0 {
			board[col] = float64(trait.NumUnits)*m.trait.NumUnits + float64(trait.TierCurrent)*m.trait.Tier + m.trait.Constant
		}
	}

	// The comp is chosen by direction, not distance: a half-built board is
	// still its comp, and by distance every weak board would fall to whichever
	// comp has the faintest centroid.
	var closest *Comp
	best := minFit
	for _, comp := range m.Comps {
		if fit := similarity(board, comp.centroid); fit >= best {
			closest, best = comp, fit
		}
	}
	return closest
}

// Name returns the display name of a unit or trait id from the model's set.
func (m *Model) Name(id string) (string, bool) {
	if m == nil {
		return "", false
	}
	name, ok := m.names[id]
	return name, ok
}

// similarity is the cosine between two boards: 1 for the same mix of units
// whatever their strength, 0 for nothing in common.
func similarity(a, b []float64) float64 {
	var dot, aa, bb float64
	for i := range a {
		dot += a[i] * b[i]
		aa += a[i] * a[i]
		bb += b[i] * b[i]
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / math.Sqrt(aa*bb)
}

// Parse builds a model from MetaTFT's two comp documents: the clustering
// itself, and the per-comp statistics that describe each cluster.
func Parse(clusterInfo, compsData []byte) (*Model, error) {
	var info struct {
		ClusterID   int `json:"cluster_id"`
		ClusterInfo struct {
			Details struct {
				Set       string `json:"tft_set"`
				Columns   int    `json:"columns"`
				Constants struct {
					Units  weights `json:"units"`
					Traits weights `json:"traits"`
				} `json:"constants"`
				ColumnMappings map[string]struct {
					Value int    `json:"value"`
					Type  string `json:"type"`
				} `json:"column_mappings"`
				UnitLookup map[string]struct {
					Name string `json:"name"`
					Cost int    `json:"unit_cost"`
				} `json:"unit_lookup"`
				TraitLookup map[string]struct {
					Name string `json:"name"`
				} `json:"trait_lookup"`
				Clusters []struct {
					ID       int       `json:"Cluster"`
					Centroid []float64 `json:"centroid"`
					Name     []struct {
						Name string `json:"name"`
					} `json:"name"`
				} `json:"clusters"`
			} `json:"cluster_details"`
		} `json:"cluster_info"`
	}
	if err := json.Unmarshal(clusterInfo, &info); err != nil {
		return nil, fmt.Errorf("comp clusters: %w", err)
	}
	var stats struct {
		Results struct {
			Data struct {
				ClusterID int `json:"cluster_id"`
				Details   map[string]struct {
					Units     string `json:"units_string"`
					Levelling string `json:"levelling"`
					Overall   struct {
						Avg float64 `json:"avg"`
					} `json:"overall"`
				} `json:"cluster_details"`
			} `json:"data"`
		} `json:"results"`
	}
	if err := json.Unmarshal(compsData, &stats); err != nil {
		return nil, fmt.Errorf("comp statistics: %w", err)
	}

	details := info.ClusterInfo.Details
	if details.Set == "" || details.Columns == 0 || len(details.Clusters) == 0 {
		return nil, errors.New("comp clusters: no clustering in the document")
	}
	m := &Model{
		Set:         details.Set,
		width:       details.Columns,
		unitColumn:  make(map[string]int),
		traitColumn: make(map[string]int),
		unit:        details.Constants.Units,
		trait:       details.Constants.Traits,
		names:       make(map[string]string),
	}
	for id, column := range details.ColumnMappings {
		if column.Value < 0 || column.Value >= m.width {
			return nil, fmt.Errorf("comp clusters: column %d of %s is outside the %d columns", column.Value, id, m.width)
		}
		switch column.Type {
		case "unit":
			m.unitColumn[id] = column.Value
		case "trait":
			m.traitColumn[id] = column.Value
		}
	}
	cost := make(map[string]int)
	for id, unit := range details.UnitLookup {
		m.names[id] = unit.Name
		cost[id] = unit.Cost
	}
	for id, trait := range details.TraitLookup {
		m.names[id] = trait.Name
	}

	// The statistics describe a clustering by its id; after MetaTFT reclusters,
	// a pair fetched across the change would describe different comps.
	described := stats.Results.Data.Details
	if stats.Results.Data.ClusterID != info.ClusterID {
		described = nil
	}
	for _, cluster := range details.Clusters {
		if len(cluster.Centroid) != m.width {
			return nil, fmt.Errorf("comp clusters: comp %d has %d coordinates, want %d", cluster.ID, len(cluster.Centroid), m.width)
		}
		comp := &Comp{ID: cluster.ID, centroid: cluster.Centroid}
		var parts []string
		for _, part := range cluster.Name {
			parts = append(parts, m.display(part.Name))
			comp.Named = append(comp.Named, part.Name)
		}
		comp.Name = strings.Join(parts, " ")

		if stat, ok := described[strconv.Itoa(cluster.ID)]; ok {
			comp.AvgPlace = stat.Overall.Avg
			comp.Style = style(stat.Levelling)
			if stat.Units != "" {
				comp.Units = strings.Split(stat.Units, ", ")
			}
			slices.SortStableFunc(comp.Units, func(a, b string) int { return cmp.Compare(cost[a], cost[b]) })
		}
		m.Comps = append(m.Comps, comp)
	}
	return m, nil
}

func (m *Model) display(id string) string {
	if name, ok := m.names[id]; ok {
		return name
	}
	return id
}

// style rewords MetaTFT's levelling tag: "lvl 7" marks a comp that stays on
// level 7 to roll for three-star units.
func style(levelling string) string {
	if level, ok := strings.CutPrefix(levelling, "lvl "); ok {
		return "Reroll at " + level
	}
	return levelling
}
