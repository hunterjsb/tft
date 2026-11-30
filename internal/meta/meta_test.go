package meta

import (
	"testing"

	"github.com/hunterjsb/tft/internal/riot"
)

// Three comps over four columns: a Master Yi reroll, a Teemo board, and a
// faint centroid that lies nearest to any weak board.
const clusterInfo = `{"cluster_id":7,"cluster_info":{"cluster_details":{"tft_set":"TFTSet18","columns":4,
	"constants":{"units":{"num_items":1,"tier":0.5},"traits":{"num_units":0.4}},
	"column_mappings":{"U_Yi":{"value":0,"type":"unit"},"U_Vi":{"value":1,"type":"unit"},"U_Teemo":{"value":2,"type":"unit"},"T_Adaptor":{"value":3,"type":"trait"}},
	"unit_lookup":{"U_Yi":{"name":"Master Yi","unit_cost":3},"U_Vi":{"name":"Vi","unit_cost":2},"U_Teemo":{"name":"Teemo","unit_cost":2}},
	"trait_lookup":{"T_Adaptor":{"name":"Adaptor"}},
	"clusters":[
		{"Cluster":700,"centroid":[4,3,0,1.6],"name":[{"name":"T_Adaptor"},{"name":"U_Yi"}]},
		{"Cluster":701,"centroid":[0,0,4,0],"name":[{"name":"U_Teemo"}]},
		{"Cluster":702,"centroid":[0.2,0.2,0.2,0],"name":[{"name":"U_Vi"}]}]}}}`

const compsData = `{"results":{"data":{"cluster_id":7,"cluster_details":{
	"700":{"units_string":"U_Yi, U_Vi","levelling":"lvl 7","overall":{"avg":4.18}}}}}}`

func unit(id string, tier int, items ...string) riot.UnitDto {
	return riot.UnitDto{CharacterID: id, Tier: tier, ItemNames: items}
}

func TestClassify(t *testing.T) {
	model, err := Parse([]byte(clusterInfo), []byte(compsData))
	if err != nil {
		t.Fatal(err)
	}

	// A comp carries the description from its statistics.
	yi := model.Classify(&riot.ParticipantDto{
		Units:  []riot.UnitDto{unit("U_Yi", 3, "a", "b", "c"), unit("U_Vi", 3, "a", "b", "c"), unit("U_Unlisted", 1)},
		Traits: []riot.TraitDto{{Name: "T_Adaptor", NumUnits: 4, TierCurrent: 3}},
	})
	if yi == nil || yi.Name != "Adaptor Master Yi" || yi.Style != "Reroll at 7" || yi.AvgPlace != 4.18 || len(yi.Units) != 2 || yi.Units[0] != "U_Vi" || len(yi.Named) != 2 {
		t.Errorf("Master Yi board classified as %+v", yi)
	}
	// A half-built board is still its comp, though the faint centroid is nearer.
	if teemo := model.Classify(&riot.ParticipantDto{Units: []riot.UnitDto{unit("U_Teemo", 2, "a")}}); teemo == nil || teemo.ID != 701 {
		t.Errorf("Teemo board classified as %+v", teemo)
	}
	// A board with nothing in common with any comp is left unnamed.
	if odd := model.Classify(&riot.ParticipantDto{Units: []riot.UnitDto{unit("U_Unlisted", 3, "a", "b", "c")}}); odd != nil {
		t.Errorf("unknown board classified as %s", odd.Name)
	}
}
