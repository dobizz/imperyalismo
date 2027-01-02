package content

import (
	"fmt"
	"slices"
	"strconv"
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
	KindTopics    Kind = "topics"
	// KindDeposits is a directory inside that of KindMap.
	KindDeposits Kind = "map/deposits"
	// KindRivers is one too.
	KindRivers Kind = "map/rivers"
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

// NationRef is the key of a [Nation]. Load rejects a key that does not exist.
type NationRef string

func (NationRef) refersTo() Kind { return KindNations }

// UnitRef is the key of a [Unit]. Load rejects a key that does not exist.
type UnitRef string

func (UnitRef) refersTo() Kind { return KindUnits }

// EventRef is the key of an [Event]. Load rejects a key that does not exist.
type EventRef string

func (EventRef) refersTo() Kind { return KindEvents }

// BuildingRef is the key of a [Building]. Load rejects a key that does not exist.
type BuildingRef string

func (BuildingRef) refersTo() Kind { return KindBuildings }

// BalanceRef is the key of a [Parameter]. Load rejects a key that does not exist.
type BalanceRef string

func (BalanceRef) refersTo() Kind { return KindBalance }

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

// Topic is a part of history that the encyclopedia describes because no rule of the game stands for it. It has no effect
// on a match.
type Topic struct {
	Header
	Historical
	// Text tells players what happened. A line break starts a new paragraph.
	Text string `content:"text"`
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
	// Text tells players about the nation around 1500, or is empty.
	Text string `content:"text,optional"`
	// Culture is the main culture of the nation, a value of [Province.Culture].
	Culture string `content:"culture"`
	// Minor marks a nation that no player can have. All of them are in every match.
	Minor bool `content:"minor,optional"`
	// Rulers lists who ruled at the start. There are several if they ruled together or if one
	// playable nation stands for several realms, and none if no single ruler is known.
	Rulers []Ruler `content:"rulers,optional"`
	// HeadStart is the technology that only this nation has at the start, or empty for none.
	HeadStart TechRef `content:"head_start,optional"`
	// Regional lists what the nation also knows at the start because its neighbours shared it.
	Regional []TechRef `content:"regional,optional"`
	// Capital is the province with the seat of government. It is one of Provinces.
	Capital ProvinceRef `content:"capital,optional"`
	// Provinces are the land provinces that the nation owns at the start.
	Provinces []ProvinceRef `content:"provinces,optional"`
	// Leaning is what a bot that plays the nation prefers. Every playable nation has one, and no minor nation.
	Leaning Leaning `content:"leaning,optional"`
}

// Leaning is what the policy of a state leaned towards around 1500. It says nothing about the character of a people. What it
// changes for a bot is in content/balance/leanings.yaml.
type Leaning struct {
	// Kind is one of [Leanings].
	Kind string `content:"kind"`
	// Reason is what the state did that shows the leaning.
	Reason string `content:"reason"`
	// Sources support the reason.
	Sources []string `content:"sources"`
}

// Leanings are all kinds of [Leaning].
var Leanings = []string{"caution", "diplomacy", "expansion", "learning", "trade"}

func (l Leaning) validate() []violation {
	if !slices.Contains(Leanings, l.Kind) {
		return []violation{{"kind", fmt.Sprintf("must be one of %s", strings.Join(Leanings, ", "))}}
	}
	return nil
}

func (n Nation) validate() []violation {
	out := n.Historical.validate()
	switch missing := n.Leaning.Kind == ""; {
	case missing && !n.Minor:
		out = append(out, violation{"leaning", "a nation that a player can have needs one"})
	case !missing && n.Minor:
		out = append(out, violation{"leaning", "a minor nation has no bot"})
	}
	if (n.Capital != "" || len(n.Provinces) > 0) && !slices.Contains(n.Provinces, n.Capital) {
		out = append(out, violation{"capital", "must be one of the nation's provinces"})
	}
	if !n.Minor {
		return out
	}
	if n.Capital == "" {
		out = append(out, violation{"capital", "a minor nation needs one"})
	}
	if n.HeadStart != "" {
		out = append(out, violation{"head_start", "a minor nation does no research"})
	}
	if len(n.Regional) > 0 {
		out = append(out, violation{"regional", "a minor nation does no research"})
	}
	return out
}

// Ruler is a head of state at the start of the match.
type Ruler struct {
	Name string `content:"name"`
	// Title is the office, with a modern gloss if it needs one.
	Title string `content:"title"`
	// From is the year in which the reign began.
	From int64 `content:"from"`
	// Circa marks an uncertain year.
	Circa bool `content:"circa,optional"`
}

func (r Ruler) validate() []violation {
	if r.From <= 0 {
		return []violation{{"from", "must be greater than 0"}}
	}
	return nil
}

// The tiers of goods. The first four are natural: buildings extract them from land or sea. The last
// two are made by recipes.
const (
	TierFood     = "food"
	TierRaw      = "raw"
	TierRegional = "regional"
	TierPrecious = "precious"
	TierMaterial = "material"
	TierFinished = "finished"
)

// Kinds of deposit.
const (
	// DepositVisible is a deposit that anyone who sees the land can see, such as wild horses.
	DepositVisible = "visible"
	// DepositHidden is a mineral deposit that stays hidden until prospected.
	DepositHidden = "hidden"
)

// What a start position is guaranteed to have within reach.
const (
	// StartStaple is a good that every start can extract. If the land does not suit it, the match gets a
	// deposit of it there. For food, any food will do.
	StartStaple = "staple"
	// StartSpeciality is one of the goods of which every start has at least one deposit.
	StartSpeciality = "speciality"
)

// Good is something that can be stockpiled and traded.
type Good struct {
	Header
	MaybeHistorical
	// Text tells players what the good was and why it mattered, or is empty. It needs sources.
	Text string `content:"text,optional"`
	// Tier is one of the Tier constants. Every unit of a TierFood good feeds the same.
	Tier string `content:"tier"`
	// Deposit is set if the good can be extracted only at a deposit placed by the match seed. A
	// natural good without it can be extracted wherever its building may stand.
	Deposit string `content:"deposit,optional"`
	// Luxury marks a good that artisans and masters consume.
	Luxury bool `content:"luxury,optional"`
	// CoinValue is the income from one unit of a precious metal, in thousandths of a ducat.
	CoinValue int64 `content:"coin_value,optional"`
	// Start is StartStaple, StartSpeciality or empty.
	Start string `content:"start,optional"`
}

// Natural reports whether the good is extracted and not made by a recipe.
func (g Good) Natural() bool {
	return g.Tier != TierMaterial && g.Tier != TierFinished
}

func (g Good) validate() []violation {
	var out []violation
	if g.Text != "" && len(g.Sources) == 0 {
		out = append(out, violation{"text", "a text about history needs sources"})
	}
	switch g.Tier {
	case TierFood, TierRaw:
	case TierRegional, TierPrecious:
		if g.Deposit == "" {
			out = append(out, violation{"deposit", fmt.Sprintf("a %s good needs a deposit", g.Tier)})
		}
	case TierMaterial, TierFinished:
		if g.Deposit != "" {
			out = append(out, violation{"deposit", "not allowed on a good that is made by a recipe"})
		}
	default:
		out = append(out, violation{"tier", "must be food, raw, regional, precious, material or finished"})
	}
	if g.Deposit != "" && g.Deposit != DepositVisible && g.Deposit != DepositHidden {
		out = append(out, violation{"deposit", fmt.Sprintf("must be %s or %s", DepositVisible, DepositHidden)})
	}
	switch {
	case g.Start != "" && g.Start != StartStaple && g.Start != StartSpeciality:
		out = append(out, violation{"start", fmt.Sprintf("must be %s or %s", StartStaple, StartSpeciality)})
	case g.Start == StartStaple && (g.Deposit != "" || !g.Natural()):
		out = append(out, violation{"start", "a staple must be a natural good that needs no deposit"})
	case g.Start == StartSpeciality && g.Deposit == "":
		out = append(out, violation{"start", "a speciality needs a deposit"})
	}
	if g.CoinValue < 0 {
		out = append(out, violation{"coin_value", "must not be negative"})
	}
	if g.CoinValue != 0 && g.Tier != TierPrecious {
		out = append(out, violation{"coin_value", "only allowed on precious goods"})
	}
	return out
}

// MaxDepositWeight is the largest weight and number of deposits of a [DepositRegion].
const MaxDepositWeight = 1000

// DepositRegion is a group of provinces where a match may place deposits of one good. A province that
// is in no region of a good never has a deposit of it.
type DepositRegion struct {
	Header
	Historical
	// Good must be one that needs a deposit.
	Good GoodRef `content:"good"`
	// Provinces are on land. A province is in at most one region of each good.
	Provinces []ProvinceRef `content:"provinces"`
	// Weight is the chance of each extra deposit, relative to the other regions of the good. With 0 the
	// good never appears here, which is the same as leaving the region out but can cite a source.
	Weight int64 `content:"weight"`
	// Min and Max limit the number of deposits in the region.
	Min int64 `content:"min"`
	Max int64 `content:"max"`
}

func (r DepositRegion) validate() []violation {
	out := r.Historical.validate()
	if r.Weight < 0 || r.Weight > MaxDepositWeight {
		out = append(out, violation{"weight", fmt.Sprintf("must be from 0 to %d", MaxDepositWeight)})
	}
	if r.Min < 0 {
		out = append(out, violation{"min", "must not be negative"})
	}
	if r.Max < r.Min || r.Max > MaxDepositWeight {
		out = append(out, violation{"max", fmt.Sprintf("must be from min to %d", MaxDepositWeight)})
	}
	if (r.Weight == 0) != (r.Max == 0) {
		out = append(out, violation{"max", "must be 0 exactly when the weight is 0"})
	}
	return out
}

// Building roles: what a building does that is not production. The rules find these buildings by
// role, not by key.
const (
	RoleGovernor = "governor" // adds administrative capacity
	RoleRoad     = "road"     // links its province by land
	RolePort     = "port"     // links its province by sea
	RoleFort     = "fort"     // fortifies its town
)

// Building is a structure that fills a province's building slot. It extracts goods, runs recipes
// or has a role.
type Building struct {
	Header
	MaybeHistorical
	Cost Cost `content:"cost"`
	// BuildTime is a number of economy ticks.
	BuildTime int64 `content:"build_time"`
	// Upkeep is in thousandths of a ducat per economy tick.
	Upkeep int64 `content:"upkeep,optional"`
	// Terrain holds the letters of the land that the building can stand on, or is empty for any.
	Terrain string `content:"terrain,optional"`
	// Coast is set if the building must stand on land next to the sea.
	Coast bool `content:"coast,optional"`
	// Extracts lists what the building can take from its site. If there is more than one, every good
	// needs a deposit, and the deposit under the building decides which it extracts.
	Extracts []Extraction `content:"extracts,optional"`
	// Recipes lists alternatives. The building is one workshop and runs one of them at a time.
	Recipes []Recipe `content:"recipes,optional"`
	// Role is one of the Role constants, or empty.
	Role string `content:"role,optional"`
	// Requires lists the technologies that a nation needs to construct the building. Each of them
	// has an [EffectUnlockBuilding] for it.
	Requires []TechRef `content:"requires,optional"`
}

func (b Building) validate() []violation {
	var out []violation
	if b.BuildTime <= 0 {
		out = append(out, violation{"build_time", "must be greater than 0"})
	}
	if b.Upkeep < 0 {
		out = append(out, violation{"upkeep", "must not be negative"})
	}
	for i, letter := range b.Terrain {
		if !strings.ContainsRune(landTerrain, letter) {
			out = append(out, violation{"terrain", fmt.Sprintf("%q is not a land terrain letter", letter)})
		} else if strings.ContainsRune(b.Terrain[:i], letter) {
			out = append(out, violation{"terrain", fmt.Sprintf("%q is listed more than once", letter)})
		}
	}
	switch b.Role {
	case "", RoleGovernor, RoleRoad, RolePort, RoleFort:
	default:
		out = append(out, violation{"role", "must be governor, road, port or fort"})
	}
	if len(b.Extracts) == 0 && len(b.Recipes) == 0 && b.Role == "" {
		out = append(out, violation{"", "a building needs extracts, recipes or a role"})
	}
	extracted := make([]Ingredient, 0, len(b.Extracts))
	for _, e := range b.Extracts {
		extracted = append(extracted, e.Ingredient)
	}
	return append(out, repeatedGoods("extracts", extracted)...)
}

// Cost is what a nation pays to construct a building or recruit a unit.
type Cost struct {
	// Money is in thousandths of a ducat.
	Money int64        `content:"money"`
	Goods []Ingredient `content:"goods,optional"`
}

func (c Cost) validate() []violation {
	out := repeatedGoods("goods", c.Goods)
	if c.Money <= 0 {
		out = append(out, violation{"money", "must be greater than 0"})
	}
	return out
}

// Extraction is what a building takes from its site per economy tick.
type Extraction struct {
	Ingredient
	// Labour is what full output needs, in thousandths.
	Labour int64 `content:"labour"`
}

func (e Extraction) validate() []violation { return positiveLabour(e.Labour) }

// Recipe turns inputs into outputs, per workshop and economy tick.
type Recipe struct {
	Inputs  []Ingredient `content:"inputs"`
	Outputs []Ingredient `content:"outputs"`
	// Labour is what full output needs, in thousandths.
	Labour int64 `content:"labour"`
}

func (r Recipe) validate() []violation {
	return slices.Concat(repeatedGoods("inputs", r.Inputs), repeatedGoods("outputs", r.Outputs), positiveLabour(r.Labour))
}

func positiveLabour(labour int64) []violation {
	if labour <= 0 {
		return []violation{{"labour", "must be greater than 0"}}
	}
	return nil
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

// Unit classes. Their matchups are balance numbers: see [MatchupPrefix].
const (
	ClassInfantry  = "infantry"
	ClassRanged    = "ranged"
	ClassCavalry   = "cavalry"
	ClassArtillery = "artillery"
	ClassNavy      = "navy"      // warships
	ClassTransport = "transport" // ships that carry goods and armies
)

var unitClasses = []string{ClassInfantry, ClassRanged, ClassCavalry, ClassArtillery, ClassNavy, ClassTransport}

// MaxCarries is the most land units that a ship can have aboard.
const MaxCarries = 20

// Unit is a military or civilian unit type. Enslaved people are never a unit: see "Difficult history" in
// docs/design/world-and-history.md.
type Unit struct {
	Header
	MaybeHistorical
	// Class is one of the Class constants, or empty for a civilian unit. With a class, every number
	// below must be above zero.
	Class string `content:"class,optional"`
	Cost  Cost   `content:"cost,optional"`
	// Population is how much of its province's population joins the unit, in thousandths.
	Population int64 `content:"population,optional"`
	// RecruitTime is a number of economy ticks.
	RecruitTime int64 `content:"recruit_time,optional"`
	// Upkeep is in thousandths of a ducat per economy tick.
	Upkeep int64 `content:"upkeep,optional"`
	// Food is in thousandths of any food per economy tick.
	Food int64 `content:"food,optional"`
	// Supplies lists what else the unit uses, per economy tick.
	Supplies []Ingredient `content:"supplies,optional"`
	// Speed is in thousandths of a hex per economy tick on the easiest terrain, or at sea for ships.
	Speed int64 `content:"speed,optional"`
	// Vision is how far the unit sees on open terrain, in hexes.
	Vision int64 `content:"vision,optional"`
	// Strength is that of a full unit, in thousandths.
	Strength int64 `content:"strength,optional"`
	// Carries is how many land units a ship can have aboard. It is 0 for a ship that carries none, and for
	// every other unit.
	Carries int64 `content:"carries,optional"`
	// Requires lists the technologies that a nation needs to recruit the unit. Each of them has an
	// [EffectUnlockUnit] for it. It leaves out what is only a prerequisite of these.
	Requires []TechRef `content:"requires,optional"`
}

// Naval reports whether the unit is a ship.
func (u Unit) Naval() bool { return u.Class == ClassNavy || u.Class == ClassTransport }

func (u Unit) validate() []violation {
	out := repeatedGoods("supplies", u.Supplies)
	if u.Class != "" && !slices.Contains(unitClasses, u.Class) {
		out = append(out, violation{"class", "must be " + strings.Join(unitClasses, ", ")})
	}
	if u.Class != "" && u.Cost.Money == 0 {
		out = append(out, violation{"cost", "a military unit needs a cost"})
	}
	for _, n := range []struct {
		field string
		value int64
	}{
		{"population", u.Population},
		{"recruit_time", u.RecruitTime},
		{"upkeep", u.Upkeep},
		{"food", u.Food},
		{"speed", u.Speed},
		{"vision", u.Vision},
		{"strength", u.Strength},
	} {
		if n.value < 0 {
			out = append(out, violation{n.field, "must not be negative"})
		} else if n.value == 0 && u.Class != "" {
			out = append(out, violation{n.field, "must be greater than 0 for a military unit"})
		}
	}
	switch {
	case u.Carries < 0 || u.Carries > MaxCarries:
		out = append(out, violation{"carries", "must be from 0 to " + strconv.Itoa(MaxCarries)})
	case u.Carries > 0 && !u.Naval():
		out = append(out, violation{"carries", "only a ship can carry units"})
	}
	return out
}

// Parameter is one balance number.
type Parameter struct {
	Key string `content:"key"`
	// Value is a whole number. A comment next to the key in the file gives its unit.
	Value int64 `content:"value"`
}

func (p Parameter) contentKey() string { return p.Key }
