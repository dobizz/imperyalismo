package content

import "fmt"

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

// Place is a named location on the map.
type Place struct {
	Header
	Historical
}

// Nation is a playable or minor nation.
type Nation struct {
	Header
	Historical
	// HeadStart is the technology that only this nation has at the start, or empty for none.
	HeadStart TechRef `content:"head_start,optional"`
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
