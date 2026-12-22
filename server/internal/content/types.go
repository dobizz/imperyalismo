package content

import (
	"fmt"
	"slices"
	"strings"
)

// Kind is a category of content. Its value is the name of the directory that holds it.
type Kind string

// The kinds of content.
const (
	KindMap       Kind = "map"
	KindNations   Kind = "nations"
	KindGoods     Kind = "goods"
	KindBuildings Kind = "buildings"
	KindUnits     Kind = "units"
	KindTechs     Kind = "techs"
	KindEvents    Kind = "events"
	KindBalance   Kind = "balance"
)

// GoodRef is the key of a [Good]. Load rejects a key that does not exist.
type GoodRef string

func (GoodRef) refersTo() Kind { return KindGoods }

// TechRef is the key of a [Tech]. Load rejects a key that does not exist.
type TechRef string

func (TechRef) refersTo() Kind { return KindTechs }

// ProvinceRef is the key of a [Province]. Load rejects a key that does not exist.
type ProvinceRef string

func (ProvinceRef) refersTo() Kind { return KindMap }

// reference is implemented by string types that hold the key of another entry.
type reference interface{ refersTo() Kind }

// validator is implemented by structs with rules that field types alone cannot express.
type validator interface{ validate() []violation }

// violation is a broken rule. The field is the content name of the field at fault.
type violation struct{ field, message string }

// Header identifies an entry.
type Header struct {
	// Key is unique within its kind and is how other entries and the database refer to this one.
	Key string `content:"key"`
	// Name is the text shown to players. Places use the period name with a modern gloss.
	Name string `content:"name"`
}

func (h Header) contentKey() string { return h.Key }

// Accuracy says how an entry relates to the historical record.
type Accuracy struct {
	// Circa marks an uncertain date.
	Circa bool `content:"circa,optional"`
	// Ahistorical marks a game rule that differs from history. Explanation then says how.
	Ahistorical bool   `content:"ahistorical,optional"`
	Explanation string `content:"explanation,optional"`
}

func (a Accuracy) validate() []violation {
	switch {
	case a.Ahistorical && a.Explanation == "":
		return []violation{{"ahistorical", "an ahistorical entry needs an explanation"}}
	case !a.Ahistorical && a.Explanation != "":
		return []violation{{"explanation", "only allowed when ahistorical is true"}}
	}
	return nil
}

// Historical is embedded in entries that must cite at least one source.
type Historical struct {
	Sources []string `content:"sources"`
	Accuracy
}

// MaybeHistorical is embedded in entries that may make a historical claim but need not.
type MaybeHistorical struct {
	Sources []string `content:"sources,optional"`
	Accuracy
}

// The size of the map in hexes. The layout is described in docs/design/architecture.md.
const (
	MapWidth  = 360
	MapHeight = 150
)

// Province types.
const (
	ProvinceLand = "land"
	ProvinceSea  = "sea"
)

// Terrain letters, as used in [TileRun]. Coast is shallow sea next to land.
const (
	landTerrain = "pafjhmdts" // plains, farmland, forest, jungle, hills, mountains, desert, tundra, swamp
	seaTerrain  = "co"        // coast, ocean
)

// Province is an area of the map: land with one town, or a sea zone. Load checks each province by
// itself. That the provinces together cover every hex exactly once is checked by sim/world.
type Province struct {
	Header
	Historical
	// Type is ProvinceLand or ProvinceSea.
	Type string `content:"type"`
	// Culture is the main culture of a land province.
	Culture string `content:"culture,optional"`
	// Town is required on land and not allowed at sea.
	Town  Town      `content:"town,optional"`
	Tiles []TileRun `content:"tiles"`
}

func (p Province) validate() []violation {
	out := p.Historical.validate()
	terrain, other := landTerrain, ProvinceSea
	switch p.Type {
	case ProvinceLand:
		if p.Culture == "" {
			out = append(out, violation{"culture", "a land province needs a culture"})
		}
		if p.Town == (Town{}) {
			out = append(out, violation{"town", "a land province needs a town"})
		} else if !p.contains(p.Town.Row, p.Town.Col) {
			out = append(out, violation{"town", "the town is not on a tile of its province"})
		}
	case ProvinceSea:
		terrain, other = seaTerrain, ProvinceLand
		if p.Culture != "" {
			out = append(out, violation{"culture", "only allowed on land"})
		}
		if p.Town != (Town{}) {
			out = append(out, violation{"town", "only allowed on land"})
		}
	default:
		return append(out, violation{"type", fmt.Sprintf("must be %s or %s", ProvinceLand, ProvinceSea)})
	}
	for _, run := range p.Tiles {
		if strings.Trim(run.Terrain, terrain) != "" && strings.Trim(run.Terrain, landTerrain+seaTerrain) == "" {
			out = append(out, violation{"tiles", fmt.Sprintf("row %d has %s terrain in a %s province", run.Row, other, p.Type)})
		}
	}
	return out
}

func (p Province) contains(row, col int64) bool {
	for _, run := range p.Tiles {
		if run.Row == row && col >= run.Col && col < run.Col+int64(len(run.Terrain)) {
			return true
		}
	}
	return false
}

// Town is the settlement of a land province.
type Town struct {
	// Name is the period name with a modern gloss.
	Name string `content:"name"`
	Row  int64  `content:"row"`
	Col  int64  `content:"col"`
}

// TileRun is a stretch of tiles from west to east in one row, with one terrain letter for each:
//
//	p plains  a farmland  f forest  j jungle  h hills  m mountains  d desert  t tundra  s swamp
//	c coast (shallow sea)  o ocean
//
// A stretch that crosses the edge of the map is written as two runs.
type TileRun struct {
	Row     int64  `content:"row"`
	Col     int64  `content:"col"`
	Terrain string `content:"terrain"`
}

func (r TileRun) validate() []violation {
	var out []violation
	if r.Row < 0 || r.Row >= MapHeight {
		out = append(out, violation{"row", fmt.Sprintf("must be from 0 to %d", MapHeight-1)})
	}
	if r.Col < 0 || r.Col >= MapWidth {
		out = append(out, violation{"col", fmt.Sprintf("must be from 0 to %d", MapWidth-1)})
	} else if r.Col+int64(len(r.Terrain)) > MapWidth {
		out = append(out, violation{"terrain", "runs past the eastern edge of the map"})
	}
	if strings.Trim(r.Terrain, landTerrain+seaTerrain) != "" {
		out = append(out, violation{"terrain", "has an unknown terrain letter"})
	}
	return out
}

// Nation is a playable or minor nation.
type Nation struct {
	Header
	Historical
	// HeadStart is the technology that only this nation has at the start, or empty for none.
	HeadStart TechRef `content:"head_start,optional"`
	// Capital is the province with the seat of government. It is one of Provinces.
	Capital ProvinceRef `content:"capital,optional"`
	// Provinces are the land provinces that the nation owns at the start.
	Provinces []ProvinceRef `content:"provinces,optional"`
}

func (n Nation) validate() []violation {
	out := n.Historical.validate()
	if (n.Capital != "" || len(n.Provinces) > 0) && !slices.Contains(n.Provinces, n.Capital) {
		out = append(out, violation{"capital", "must be one of the nation's provinces"})
	}
	return out
}

// Good is something that can be stockpiled and traded.
type Good struct {
	Header
	MaybeHistorical
}

// Building is a structure that fills a province's building slot.
type Building struct {
	Header
	MaybeHistorical
	Recipes []Recipe `content:"recipes,optional"`
}

// Recipe turns inputs into outputs, per workshop and economy tick.
type Recipe struct {
	Inputs  []Ingredient `content:"inputs"`
	Outputs []Ingredient `content:"outputs"`
}

func (r Recipe) validate() []violation {
	return append(repeatedGoods("inputs", r.Inputs), repeatedGoods("outputs", r.Outputs)...)
}

func repeatedGoods(field string, list []Ingredient) []violation {
	var out []violation
	seen := make(map[GoodRef]bool, len(list))
	for _, in := range list {
		if in.Good != "" && seen[in.Good] {
			out = append(out, violation{field, fmt.Sprintf("good %q is listed more than once", in.Good)})
		}
		seen[in.Good] = true
	}
	return out
}

// Ingredient is an amount of one good.
type Ingredient struct {
	Good GoodRef `content:"good"`
	// Amount is in thousandths of a unit, as everywhere in the simulation.
	Amount int64 `content:"amount"`
}

func (i Ingredient) validate() []violation {
	if i.Amount <= 0 {
		return []violation{{"amount", "must be greater than 0"}}
	}
	return nil
}

// Unit is a military or civilian unit type.
type Unit struct {
	Header
	MaybeHistorical
}

// Tech is a technology.
type Tech struct {
	Header
	Historical
	// AvailableFrom is the historical year before which nothing can unlock the technology.
	AvailableFrom int64     `content:"available_from"`
	Prerequisites []TechRef `content:"prerequisites,optional"`
}

// Event is a historical event.
type Event struct {
	Header
	Historical
}

// Parameter is one balance number.
type Parameter struct {
	Key string `content:"key"`
	// Value is a whole number. The code that reads the parameter defines its unit.
	Value int64 `content:"value"`
}

func (p Parameter) contentKey() string { return p.Key }
