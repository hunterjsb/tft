package analysis

import (
	"regexp"

	"github.com/hunterjsb/tft/internal/riot"
)

var (
	idPrefix  = regexp.MustCompile(`^[A-Z]+\d*_(\d+_)?(Item_)?`)
	setSuffix = regexp.MustCompile(`\d+$`)
)

// CleanName strips the set markers Riot wraps around trait, unit and item
// ids. Their shape changes between sets: "TFT15_Jinx", "TFT_Item_Deathblade",
// "DA_18_Yorick", "DA_Primal18".
func CleanName(id string) string {
	return setSuffix.ReplaceAllString(idPrefix.ReplaceAllString(id, ""), "")
}

// MainCarry picks the unit a board was built around: the highest-starred
// one, and among those the one holding the most items.
func MainCarry(units []riot.UnitDto) (riot.UnitDto, bool) {
	var carry riot.UnitDto
	for _, unit := range units {
		if unit.Tier > carry.Tier || (unit.Tier == carry.Tier && len(unit.ItemNames) > len(carry.ItemNames)) {
			carry = unit
		}
	}
	return carry, carry.CharacterID != ""
}
