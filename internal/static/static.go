// Package static holds the game's static data: the display name and icon of
// every unit, trait and item, keyed by the ids match records use.
package static

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CommunityDragon republishes the game client's own files. This one document
// lists every set's units and traits, and all items, with their icon paths.
const (
	dataURL  = "https://raw.communitydragon.org/latest/cdragon/tft/en_us.json"
	iconBase = "https://raw.communitydragon.org/latest/game/"
	dataFile = "tft.json"
)

var client = &http.Client{Timeout: 2 * time.Minute}

// Entry is one unit, trait or item.
type Entry struct {
	Name   string
	Icon   string // URL of a square image
	Cost   int    // units only
	Damage bool   // items only: an item a carry holds, not a tank
}

// Data looks static data up by id. A nil Data knows nothing.
type Data struct {
	units, traits, items map[string]Entry
}

func (d *Data) Unit(id string) (Entry, bool) {
	if d == nil {
		return Entry{}, false
	}
	entry, ok := d.units[id]
	return entry, ok
}

func (d *Data) Trait(id string) (Entry, bool) {
	if d == nil {
		return Entry{}, false
	}
	entry, ok := d.traits[id]
	return entry, ok
}

func (d *Data) Item(id string) (Entry, bool) {
	if d == nil {
		return Entry{}, false
	}
	entry, ok := d.items[id]
	return entry, ok
}

// Parse reads CommunityDragon's TFT document.
func Parse(raw []byte) (*Data, error) {
	var doc struct {
		Items []struct {
			ID         string   `json:"apiName"`
			Name       string   `json:"name"`
			Icon       string   `json:"icon"`
			Components []string `json:"composition"`
			Tags       []string `json:"tags"`
		} `json:"items"`
		Sets map[string]struct {
			Champions []struct {
				ID   string `json:"apiName"`
				Name string `json:"name"`
				Cost int    `json:"cost"`
				Icon string `json:"tileIcon"`
			} `json:"champions"`
			Traits []struct {
				ID   string `json:"apiName"`
				Name string `json:"name"`
				Icon string `json:"icon"`
			} `json:"traits"`
		} `json:"sets"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("static data: %w", err)
	}
	if len(doc.Sets) == 0 || len(doc.Items) == 0 {
		return nil, fmt.Errorf("static data: no sets or items in the document")
	}

	d := &Data{units: make(map[string]Entry), traits: make(map[string]Entry), items: make(map[string]Entry)}
	for _, item := range doc.Items {
		d.items[item.ID] = Entry{Name: item.Name, Icon: iconURL(item.Icon), Damage: dealsDamage(item.Components, item.Tags)}
	}
	for _, set := range doc.Sets {
		for _, unit := range set.Champions {
			d.units[unit.ID] = Entry{Name: unit.Name, Icon: iconURL(unit.Icon), Cost: unit.Cost}
		}
		for _, trait := range set.Traits {
			d.traits[trait.ID] = Entry{Name: trait.Name, Icon: iconURL(trait.Icon)}
		}
	}
	return d, nil
}

// dealsDamage reports whether an item marks its holder as a carry: it is
// tagged with a damage stat, or built from damage components alone. Tank
// items, emblems and loose components are neither.
func dealsDamage(components, tags []string) bool {
	for _, tag := range tags {
		switch tag {
		case "AttackDamage", "AbilityPower", "AttackSpeed", "CritChance":
			return true
		}
	}
	if len(components) == 0 {
		return false
	}
	for _, component := range components {
		damage := false
		for _, kind := range []string{"BFSword", "RecurveBow", "NeedlesslyLargeRod", "TearOfTheGoddess", "SparringGloves"} {
			damage = damage || strings.HasSuffix(component, kind)
		}
		if !damage {
			return false
		}
	}
	return true
}

// iconURL turns a game asset path into the PNG CommunityDragon serves for it:
// same path, lower case, with the texture extension swapped.
func iconURL(asset string) string {
	if asset == "" {
		return ""
	}
	path := strings.ToLower(asset)
	return iconBase + strings.TrimSuffix(path, filepath.Ext(path)) + ".png"
}

// Read loads the data stored in dir and reports when it was fetched.
func Read(dir string) (*Data, time.Time, error) {
	path := filepath.Join(dir, dataFile)
	stat, err := os.Stat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := Parse(raw)
	return data, stat.ModTime(), err
}

// Fetch downloads the current data and stores it in dir. The stored copy is
// left alone unless the new one parses.
func Fetch(dir string) (*Data, error) {
	request, err := http.NewRequest(http.MethodGet, dataURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "personal-tft-stats")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 128<<20))
	_ = response.Body.Close()
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CommunityDragon answered %d for %s", response.StatusCode, dataURL)
	}
	data, err := Parse(raw)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, dataFile)
	if err := os.WriteFile(path+".tmp", raw, 0o644); err != nil {
		return nil, err
	}
	return data, os.Rename(path+".tmp", path)
}
