package economy

import (
	"errors"
	"fmt"
	"math"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// ErrBalance reports balance numbers that are missing or make no sense.
var ErrBalance = errors.New("invalid economy balance")

// ErrContent reports buildings that this package cannot handle: far too many, or one that both extracts
// goods and runs recipes.
var ErrContent = errors.New("unsupported economy content")

// The most kinds of building, and the most options of one, that fit in a building.
const (
	maxKinds   = math.MaxUint16
	maxOptions = math.MaxUint8
)

// rules is what the content and the map say, in the form that the systems need. It never changes. A nation
// with technologies has a copy of its own, see [rules.with].
type rules struct {
	set                     *content.Set
	buildings               []buildingRule // In key order, so that a building can hold its position.
	food, luxuries          []Asset        // In key order.
	artisanCost, masterCost []amount       // Of training one worker.
	// stapleFood is the food that a nation starts with, and staples are the other goods.
	stapleFood Asset
	staples    []Asset                    // In key order.
	coins      []amount                   // The precious metals that become money, with the value of one unit.
	unitUpkeep map[string]kernel.Quantity // By key of the unit type, for lookup only.
	balance    balance
	// terrain and shore hold the terrain of the hexes of each province, and of those next to the sea, by
	// position in Economy.provinces.
	terrain, shore []terrainSet
	// routes is what the map and the rivers say about transport.
	routes routes
	// carriers are the types of unit that carry goods over sea, and soldiers those that are no civilians, both
	// for lookup only.
	carriers, soldiers map[string]bool
	// cultures holds the culture of each province by position, and nationCultures that of each nation.
	cultures       []string
	nationCultures map[world.NationID]string // For lookup only.
}

// balance holds the numbers from content/balance.
type balance struct {
	slots               int
	labourPerLaborer    kernel.Quantity
	labourPerArtisan    kernel.Quantity
	labourPerMaster     kernel.Quantity
	luxuriesPerArtisan  kernel.Quantity
	luxuriesPerMaster   kernel.Quantity
	foodPerPopulation   kernel.Quantity
	riotTicks           int64
	starveTicks         int64
	recovery            int64
	hungryLabourLoss    kernel.Quantity // From 0 to 1, like the next three.
	riotLabourLoss      kernel.Quantity
	riotTax             kernel.Quantity
	starvePercent       kernel.Quantity
	leastPopulation     kernel.Quantity
	growthPercent       int64
	taxPerPopulation    kernel.Quantity
	incomeHours         int64
	creditHours         int64
	evenReputation      int64
	creditPerReputation int64
	interestPercent     int64
	bankruptcy          kernel.Tick
	tariffIncome        int64
	startCapital        kernel.Quantity
	startProvince       kernel.Quantity
	startMoney          kernel.Quantity
	startStaples        kernel.Quantity
	startPaper          kernel.Quantity // For each hour that a game year lasts.
	startFoodTicks      int64
	startFoodPercent    int64
	startBuildingsLimit int
	surveyCost          amount
	surveyTicks         int64
	moveCost            amount // Of moving a capital.
	moveTicks           int64
	wagonsBase          int64
	wagonsPerRoad       int64
	shipsPerPort        int64
	perWagon, perShip   kernel.Quantity

	loadProvince, loadPopulation, loadDistanceHexes, loadNew, loadCulture int64
	seaDistance                                                           int64 // In percent.
	newFor                                                                kernel.Tick
	capacityBase, capacityPerSeat                                         int64
	leastTaxEfficiency, overextensionPerUnrest, overextensionPerUpkeep    int64
	rebellion, unrestDecay                                                int64
}

// terrainSet has one bit for each kind of terrain.
type terrainSet uint16

const anyTerrain = math.MaxUint16

type buildingRule struct {
	key      string
	requires []content.TechRef
	locked   bool // The nation lacks one of them.
	terrain  terrainSet
	shore    bool
	cost     []amount
	time     int64 // Economy ticks.
	upkeep   kernel.Quantity
	// road and port say what the building does for transport, governor that it is a governor's seat, and fort
	// that it fortifies its town.
	road, port, governor, fort bool
	// extracts says that the options are goods to extract and not recipes.
	extracts bool
	options  []option
}

// option is one thing that a building can do in an economy tick.
type option struct {
	inputs, outputs []amount
	labour          kernel.Quantity
	food            bool // It extracts food.
	deposit         bool // It needs a deposit of its output.
}

type amount struct {
	asset  Asset
	amount kernel.Quantity
}

func amounts(list []content.Ingredient) []amount {
	out := make([]amount, 0, len(list))
	for _, i := range list {
		out = append(out, amount{Asset(i.Good), kernel.Quantity(i.Amount)})
	}
	return out
}

func newRules(w *world.World, provinces int) (*rules, error) {
	set := w.Content()
	r := &rules{set: set, unitUpkeep: map[string]kernel.Quantity{}, carriers: map[string]bool{}, soldiers: map[string]bool{}}
	reader := balanceReader{set: set}
	r.balance = reader.balance()
	r.artisanCost, r.masterCost = reader.training("artisan"), reader.training("master")
	if r.balance.riotTicks > r.balance.starveTicks {
		reader.problems = append(reader.problems, fmt.Errorf("%w: people must riot before they starve", ErrBalance))
	}
	if len(reader.problems) > 0 {
		return nil, errors.Join(reader.problems...)
	}
	for key, g := range set.Goods.All() {
		if g.Tier == content.TierFood {
			r.food = append(r.food, Asset(key))
		}
		if g.Luxury {
			r.luxuries = append(r.luxuries, Asset(key))
		}
		if g.CoinValue > 0 {
			r.coins = append(r.coins, amount{Asset(key), kernel.Quantity(g.CoinValue)})
		}
		if g.Start == content.StartStaple && g.Tier == content.TierFood {
			r.stapleFood = Asset(key)
		} else if g.Start == content.StartStaple {
			r.staples = append(r.staples, Asset(key))
		}
	}
	for key, b := range set.Buildings.All() {
		r.buildings = append(r.buildings, newBuildingRule(set, key, b))
		if len(r.buildings) > maxKinds || len(b.Extracts)+len(b.Recipes) > maxOptions || len(b.Extracts) > 0 && len(b.Recipes) > 0 {
			return nil, fmt.Errorf("%w: building %s has too much to do", ErrContent, key)
		}
	}
	for key, u := range set.Units.All() {
		r.unitUpkeep[key] = kernel.Quantity(u.Upkeep)
		if u.Class == content.ClassTransport {
			r.carriers[key] = true
		}
		if u.Class != "" {
			r.soldiers[key] = true
		}
	}
	r.surveyLand(w, provinces)
	r.routes = newRoutes(w, provinces)
	r.surveyCultures(w, provinces)
	return r, nil
}

func newBuildingRule(set *content.Set, key string, b content.Building) buildingRule {
	rule := buildingRule{
		key: key, requires: b.Requires, locked: len(b.Requires) > 0,
		shore: b.Coast, extracts: len(b.Extracts) > 0, time: b.BuildTime, upkeep: kernel.Quantity(b.Upkeep),
	}
	rule.road, rule.port = b.Role == content.RoleRoad, b.Role == content.RolePort
	rule.governor, rule.fort = b.Role == content.RoleGovernor, b.Role == content.RoleFort
	rule.cost = append([]amount{{Money, kernel.Quantity(b.Cost.Money)}}, amounts(b.Cost.Goods)...)
	for i := range len(b.Terrain) {
		rule.terrain |= 1 << world.ParseTerrain(b.Terrain[i])
	}
	if b.Terrain == "" {
		rule.terrain = anyTerrain
	}
	for _, e := range b.Extracts {
		good, _ := set.Goods.Get(string(e.Good))
		rule.options = append(rule.options, option{
			outputs: amounts([]content.Ingredient{e.Ingredient}), labour: kernel.Quantity(e.Labour),
			food: good.Tier == content.TierFood, deposit: good.Deposit != "",
		})
	}
	for _, recipe := range b.Recipes {
		rule.options = append(rule.options, option{
			inputs: amounts(recipe.Inputs), outputs: amounts(recipe.Outputs), labour: kernel.Quantity(recipe.Labour),
		})
	}
	return rule
}

// surveyLand records the terrain of every province.
func (r *rules) surveyLand(w *world.World, provinces int) {
	r.terrain, r.shore = make([]terrainSet, provinces), make([]terrainSet, provinces)
	for row := range world.Height {
		for col := range world.Width {
			h, _ := world.HexAt(col, row) // Always on the map.
			tile := w.Tile(h)
			if tile.Terrain.IsSea() {
				continue
			}
			at := int(tile.Province) - 1
			r.terrain[at] |= 1 << tile.Terrain
			for _, n := range h.Neighbours() {
				if w.Tile(n).Terrain.IsSea() {
					r.shore[at] |= 1 << tile.Terrain
					break
				}
			}
		}
	}
}

// surveyCultures records the culture of every province and nation.
func (r *rules) surveyCultures(w *world.World, provinces int) {
	r.cultures, r.nationCultures = make([]string, provinces), map[world.NationID]string{}
	for p := range w.Provinces() {
		at, _ := r.set.Map.Get(p.Key)
		r.cultures[p.ID-1] = at.Culture
	}
	for n := range w.Nations() {
		nation, _ := r.set.Nations.Get(n.Key)
		r.nationCultures[n.ID] = nation.Culture
	}
}

// suits reports whether the land of a province has a place for the building.
func (r *rules) suits(at int, b *buildingRule) bool {
	land := r.terrain[at]
	if b.shore {
		land = r.shore[at]
	}
	return land&b.terrain != 0
}

// balanceReader reads balance numbers and collects the problems.
type balanceReader struct {
	set      *content.Set
	problems []error
}

// largeNumber is far above any sensible balance number, and small enough to multiply two of them.
const largeNumber = 1_000_000_000

func (r *balanceReader) number(key string, least, most int64) int64 {
	p, ok := r.set.Balance.Get(key)
	if !ok || p.Value < least || p.Value > most {
		r.problems = append(r.problems, fmt.Errorf("%w: %s must be from %d to %d", ErrBalance, key, least, most))
		return least
	}
	return p.Value
}

func (r *balanceReader) amount(key string) kernel.Quantity {
	return kernel.Quantity(r.number(key, 0, largeNumber))
}

// percent returns a percentage as a share from 0 to 1.
func (r *balanceReader) percent(key string) kernel.Quantity {
	return kernel.Quantity(r.number(key, 0, 100)) * kernel.One / 100
}

// training returns the cost of training one worker of a kind.
func (r *balanceReader) training(kind string) []amount {
	return []amount{{Money, r.amount("training_" + kind + "_money")}, {"paper", r.amount("training_" + kind + "_paper")}}
}

// TrainingCosts returns what it costs to train one artisan and one master. [New] checks the numbers.
func TrainingCosts(set *content.Set) (artisan, master []Amount) {
	reader := balanceReader{set: set}
	for _, c := range reader.training("artisan") {
		artisan = append(artisan, Amount{c.asset, c.amount})
	}
	for _, c := range reader.training("master") {
		master = append(master, Amount{c.asset, c.amount})
	}
	return artisan, master
}

func (r *balanceReader) balance() balance {
	surveyCost, surveyTicks := r.survey()
	moveCost, moveTicks := r.capitalMove()
	return balance{
		surveyCost:          surveyCost,
		surveyTicks:         surveyTicks,
		moveCost:            moveCost,
		moveTicks:           moveTicks,
		slots:               int(r.number("province_building_slots", 1, 100)),
		labourPerLaborer:    r.amount("labour_per_laborer"),
		labourPerArtisan:    r.amount("labour_per_artisan"),
		labourPerMaster:     r.amount("labour_per_master"),
		luxuriesPerArtisan:  r.amount("luxuries_per_artisan"),
		luxuriesPerMaster:   r.amount("luxuries_per_master"),
		foodPerPopulation:   kernel.Quantity(r.number("food_per_population", 1, largeNumber)),
		riotTicks:           r.number("hunger_riot_ticks", 1, math.MaxUint16),
		starveTicks:         r.number("hunger_starve_ticks", 1, math.MaxUint16),
		recovery:            r.number("hunger_recovery", 1, math.MaxUint16),
		hungryLabourLoss:    r.percent("hunger_labour_loss_percent"),
		riotLabourLoss:      r.percent("hunger_riot_labour_loss_percent"),
		riotTax:             r.percent("hunger_riot_tax_percent"),
		starvePercent:       r.percent("hunger_starve_percent"),
		leastPopulation:     r.amount("population_minimum"),
		growthPercent:       r.number("population_growth_percent", 0, 1000),
		taxPerPopulation:    r.amount("tax_per_population"),
		incomeHours:         r.number("income_average_hours", 1, 1000),
		creditHours:         r.number("credit_limit_hours", 0, 1000),
		evenReputation:      r.number("credit_even_reputation", 0, 1000),
		creditPerReputation: r.number("credit_percent_per_reputation", 0, 100),
		interestPercent:     r.number("debt_interest_percent", 0, 100),
		bankruptcy:          kernel.Tick(r.number("bankruptcy_hours", 1, 1000)) * kernel.Tick(kernel.Governance),
		tariffIncome:        r.number("tariff_income_percent", 0, 1000),
		startCapital:        r.amount("start_population_capital"),
		startProvince:       r.amount("start_population_province"),
		startMoney:          r.amount("start_money"),
		startStaples:        r.amount("start_staples"),
		startPaper: kernel.Quantity(r.number("start_paper_value", 0, 1_000_000) *
			r.number("research_paper_per_value", 0, 1_000_000)),
		startFoodTicks:      r.number("start_food_ticks", 0, largeNumber),
		startFoodPercent:    r.number("start_food_output_percent", 0, 1000),
		startBuildingsLimit: int(r.number("start_buildings_limit", 0, 100)),
		wagonsBase:          r.number("transport_wagons_base", 0, largeNumber),
		wagonsPerRoad:       r.number("transport_wagons_per_road", 0, largeNumber),
		shipsPerPort:        r.number("transport_ships_per_port", 0, largeNumber),
		perWagon:            r.amount("transport_per_wagon"),
		perShip:             r.amount("transport_per_merchant_ship"),

		loadProvince:           r.number("load_per_province", 0, largeNumber),
		loadPopulation:         r.number("load_per_population", 0, 1000),
		loadDistanceHexes:      r.number("load_distance_hexes", 1, largeNumber),
		seaDistance:            r.number("load_sea_distance_percent", 0, 100),
		loadNew:                r.number("load_new_province", 0, largeNumber),
		newFor:                 kernel.Tick(r.number("load_new_province_hours", 0, 100_000)) * kernel.Tick(kernel.Governance),
		loadCulture:            r.number("load_foreign_culture", 0, largeNumber),
		capacityBase:           r.number("capacity_base", 1, largeNumber),
		capacityPerSeat:        r.number("capacity_per_governor_seat", 0, largeNumber),
		leastTaxEfficiency:     r.number("tax_efficiency_minimum_percent", 0, 100),
		overextensionPerUnrest: r.number("overextension_per_unrest", 1, largeNumber),
		overextensionPerUpkeep: r.number("overextension_per_upkeep_percent", 1, largeNumber),
		rebellion:              r.number("unrest_rebellion", 1, 100),
		unrestDecay:            r.number("unrest_decay_per_hour", 0, 100),
	}
}
