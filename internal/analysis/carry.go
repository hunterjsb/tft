package analysis

import (
	"cmp"
	"slices"

	"github.com/hunterjsb/tft/internal/riot"
	"github.com/hunterjsb/tft/internal/static"
)

// A three-star carry outranks a two-star one holding one more damage item:
// the unit a player rolled for is the one the board is built around.
const threeStarBonus = 1.5

// Carries picks the units a board is built around, main carry first: the
// one or two holding the most damage items. A second unit counts only with
// two or more, so a tank or an item holder is not a carry. When the items
// are not known at all (data may be nil), items of any kind count. A board
// with no damage items has no carries.
func Carries(units []riot.UnitDto, data *static.Data) []riot.UnitDto {
	known := false
	damage := make([]int, len(units))
	for i, unit := range units {
		for _, id := range unit.ItemNames {
			item, ok := data.Item(id)
			known = known || ok
			if item.Damage {
				damage[i]++
			}
		}
	}
	if !known {
		for i, unit := range units {
			damage[i] = len(unit.ItemNames)
		}
	}
	score := func(i int) float64 {
		s := float64(damage[i])
		if s > 0 && units[i].Tier >= 3 {
			s += threeStarBonus
		}
		return s
	}

	var order []int
	for i := range units {
		if damage[i] > 0 {
			order = append(order, i)
		}
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Or(
			cmp.Compare(score(b), score(a)),
			cmp.Compare(units[b].Tier, units[a].Tier),
			cmp.Compare(units[b].Rarity, units[a].Rarity),
		)
	})
	var carries []riot.UnitDto
	for n, i := range order {
		if n == 0 || (n == 1 && damage[i] >= 2) {
			carries = append(carries, units[i])
		}
	}
	return carries
}

// styleOf reads how a board is reached off what its carries cost: a cheap
// carry is rolled for, even when a dearer unit ends up holding more; else
// four-costs are levelled to 8 for, and five-costs to 9. cost looks a unit's
// cost up, 0 when unknown.
func styleOf(carries []riot.UnitDto, cost func(id string) int) string {
	if len(carries) == 0 || cost(carries[0].CharacterID) == 0 {
		return ""
	}
	for _, carry := range carries {
		if c := cost(carry.CharacterID); c >= 1 && c <= 3 {
			return "Reroll"
		}
	}
	if cost(carries[0].CharacterID) >= 5 {
		return "Fast 9"
	}
	return "Fast 8"
}

// usualItems returns the n items a carry held most often, most used first.
func usualItems(counts map[string]int, n int) []string {
	items := make([]string, 0, len(counts))
	for id := range counts {
		items = append(items, id)
	}
	slices.SortFunc(items, func(a, b string) int {
		return cmp.Or(cmp.Compare(counts[b], counts[a]), cmp.Compare(a, b))
	})
	return items[:min(n, len(items))]
}
