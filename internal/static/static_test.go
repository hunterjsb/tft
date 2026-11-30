package static

import "testing"

// Ids resolve to a name and to the URL of the icon, which is the asset path
// lower-cased with its texture extension swapped for .png.
func TestParse(t *testing.T) {
	data, err := Parse([]byte(`{
		"items":[{"apiName":"DA_GuinsoosRageblade","name":"Guinsoo's Rageblade","icon":"ASSETS/Maps/TFT/Icons/Items/Hexcore/TFT_Item_GuinsoosRageblade.tex"}],
		"sets":{"18":{
			"champions":[{"apiName":"DA_Vi18","name":"Vi","cost":3,"tileIcon":"ASSETS/Characters/TFT18_Vi/TFT18_Vi_Square.tex"}],
			"traits":[{"apiName":"DA_Primal18","name":"Primal","icon":"ASSETS/UX/TraitIcons/Trait_Icon_18_Primal.tex"}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	const base = "https://raw.communitydragon.org/latest/game/assets/"
	if vi, ok := data.Unit("DA_Vi18"); !ok || vi.Name != "Vi" || vi.Cost != 3 || vi.Icon != base+"characters/tft18_vi/tft18_vi_square.png" {
		t.Errorf("unit = %+v", vi)
	}
	if item, _ := data.Item("DA_GuinsoosRageblade"); item.Icon != base+"maps/tft/icons/items/hexcore/tft_item_guinsoosrageblade.png" {
		t.Errorf("item = %+v", item)
	}
	if trait, _ := data.Trait("DA_Primal18"); trait.Name != "Primal" {
		t.Errorf("trait = %+v", trait)
	}
	if _, ok := data.Unit("DA_Primal18"); ok {
		t.Error("a trait id resolved as a unit")
	}
	var none *Data
	if _, ok := none.Item("DA_GuinsoosRageblade"); ok {
		t.Error("nil data resolved an id")
	}
}
