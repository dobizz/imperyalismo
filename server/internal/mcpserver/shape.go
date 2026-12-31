package mcpserver

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// Agents get the messages of the protocol, which browsers get too, as JSON. So a tool cannot say something that is not in the
// view, and a field cannot be forgotten: whoever adds one to a message that a tool returns adds it here as well.
//
//   - Fields keep their names. One that is not set, 0, false or empty is left out.
//   - Values of enums are the names without what all of an enum have in common, such as "solvent". The one that means nothing
//     in particular is left out.
//   - IDs are text, because most languages cannot hold 64 bits in a number of JSON.

// plain returns the fields of a message that are set, or only some of them if names are given.
func plain(m protoreflect.Message, only ...string) map[string]any {
	fields := map[string]any{}
	m.Range(func(f protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		if len(only) > 0 && !contains(only, string(f.Name())) {
			return true
		}
		if value, ok := plainField(f, v); ok {
			fields[string(f.Name())] = value
		}
		return true
	})
	return fields
}

func contains(names []string, name string) bool {
	for _, n := range names {
		if n == name {
			return true
		}
	}
	return false
}

// plainField returns the value of a field, and whether it says anything.
func plainField(f protoreflect.FieldDescriptor, v protoreflect.Value) (any, bool) {
	if !f.IsList() {
		return plainValue(f, v)
	}
	list := make([]any, 0, v.List().Len())
	for i := range v.List().Len() {
		if value, ok := plainValue(f, v.List().Get(i)); ok {
			list = append(list, value)
		}
	}
	return list, len(list) > 0
}

func plainValue(f protoreflect.FieldDescriptor, v protoreflect.Value) (any, bool) {
	switch {
	case f.Message() != nil:
		return plain(v.Message()), true
	case f.Enum() != nil:
		value := f.Enum().Values().ByNumber(v.Enum())
		if v.Enum() == 0 || value == nil {
			return nil, false
		}
		return enumName(value), true
	case isID(f):
		return v.String(), true
	}
	return v.Interface(), true
}

// isID reports whether a field holds IDs. Nothing else in the protocol has 64 bits without a sign.
func isID(f protoreflect.FieldDescriptor) bool {
	return f.Kind() == protoreflect.Fixed64Kind || f.Kind() == protoreflect.Uint64Kind
}

// enumName returns the name of a value without the part that the first one, which ends in UNSPECIFIED, shares with it.
func enumName(value protoreflect.EnumValueDescriptor) string {
	first := value.Parent().(protoreflect.EnumDescriptor).Values().ByNumber(0)
	return strings.ToLower(strings.TrimPrefix(string(value.Name()), strings.TrimSuffix(string(first.Name()), "UNSPECIFIED")))
}

// schema collects the JSON schemas of messages, each once.
type schema map[string]any

// message returns the schema of a message, or of some of its fields.
func (s schema) message(d protoreflect.MessageDescriptor, only ...string) map[string]any {
	name := string(d.Name())
	if len(only) > 0 {
		return s.object(d, only)
	}
	if _, ok := s[name]; !ok {
		s[name] = nil // So that a message inside itself would not go on for ever.
		s[name] = s.object(d, nil)
	}
	return map[string]any{"$ref": "#/$defs/" + name}
}

func (s schema) object(d protoreflect.MessageDescriptor, only []string) map[string]any {
	properties := map[string]any{}
	for i := range d.Fields().Len() {
		if f := d.Fields().Get(i); len(only) == 0 || contains(only, string(f.Name())) {
			properties[string(f.Name())] = s.field(f)
		}
	}
	return map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
}

// field returns the schema of a field, with what words says about it.
func (s schema) field(f protoreflect.FieldDescriptor, only ...string) map[string]any {
	value := s.value(f, only)
	if f.IsList() {
		value = map[string]any{"type": "array", "items": value}
	}
	if text := words[string(f.Parent().Name())+"."+string(f.Name())]; text != "" {
		value["description"] = text
	}
	return value
}

func (s schema) value(f protoreflect.FieldDescriptor, only []string) map[string]any {
	switch {
	case f.Message() != nil:
		return s.message(f.Message(), only...)
	case f.Enum() != nil:
		names := make([]string, 0, f.Enum().Values().Len())
		for i := range f.Enum().Values().Len() {
			if value := f.Enum().Values().Get(i); value.Number() != 0 {
				names = append(names, enumName(value))
			}
		}
		return map[string]any{"type": "string", "enum": names}
	case isID(f), f.Kind() == protoreflect.StringKind:
		return map[string]any{"type": "string"}
	case f.Kind() == protoreflect.BoolKind:
		return map[string]any{"type": "boolean"}
	}
	return map[string]any{"type": "integer"}
}

// words explains the fields whose names do not say enough, by message and field.
var words = map[string]string{
	"ViewSnapshot.relations":          "How each nation of the match stands with yours. The relation between two others is unknown.",
	"ViewSnapshot.eliminated":         "The nations that have lost the game.",
	"ViewSnapshot.last_seen_units":    "Foreign units that stood on a hex when it was last visible. They may be elsewhere or gone.",
	"ViewSnapshot.congress":           "The vote of the nations. The votes of others are unknown until the result.",
	"ViewSnapshot.scoreboard":         "How the nations did some hours ago, roughly.",
	"ViewSnapshot.minor_nations":      "The minor nations that you know of.",
	"ViewSnapshot.embassies":          "Rounded figures about the nations where you have an embassy, taken once an hour.",
	"ViewSnapshot.contracts":          "Subsidies and loans that are not paid yet.",
	"Economy.stock":                   "What the nation has. Goods in thousandths of a unit.",
	"Economy.flows":                   "What moved in the last economy tick, by good and reason. No good means money.",
	"Economy.provinces":               "The provinces of the nation.",
	"Economy.unit_terms":              "What a new unit would take now.",
	"Finances.income":                 "Average per hour.",
	"Finances.credit_limit":           "The largest debt before the nation is insolvent.",
	"Finances.bankrupt_tick":          "When it is bankrupt if it stays insolvent.",
	"Governance.load":                 "Administrative load of all provinces. Above the capacity it costs taxes, upkeep and calm.",
	"Transport.land_used":             "Carried to the capital in the last economy tick.",
	"Transport.land":                  "What can be carried in an economy tick, by land.",
	"Transport.sea":                   "The same by sea.",
	"ProvinceEconomy.unrest":          "From 0 to 100. At 100 the province rebels.",
	"ProvinceEconomy.unfed":           "Share of the needed food that was missing, in thousandths.",
	"ProvinceEconomy.wanting":         "Share of the needed luxuries that was missing, in thousandths.",
	"ProvinceEconomy.can_build":       "What the province has a place for and the nation the technology for, even without a free slot.",
	"ProvinceEconomy.deposits":        "The deposits that the nation knows of.",
	"ProvinceEconomy.harbour":         "Whether ships can be recruited here.",
	"ProvinceEconomy.laborers":        "Population is in thousandths.",
	"Recruitment.wait":                "Why it does not go on. Not set if it does.",
	"Construction.wait":               "Why it does not go on. Not set if it does.",
	"Research.wait":                   "Why it does not go on. Not set if it does.",
	"Construction.done":               "Economy ticks of work, a minute each.",
	"Recruitment.done":                "Economy ticks of training, a minute each.",
	"Building.share":                  "Share of its full output that it made, in thousandths.",
	"Building.lacking":                "The input that was short.",
	"HexRun.terrain":                  "One for each hex from west to east, starting at the column.",
	"HexRun.visible":                  "Whether the hexes are in sight now. If not, the rest is what was seen last.",
	"HexRun.last_seen_tick":           "When they were last in sight.",
	"HexRun.owner":                    "The nation that owns the province.",
	"HexRun.occupier":                 "The nation that occupies the town on this hex.",
	"Unit.id":                         "Names the unit for you alone. A foreign unit gets another one when it comes back into sight.",
	"Unit.step":                       "Where it is going now. For a foreign unit only if that hex is in sight.",
	"Unit.route":                      "Only for your units.",
	"Unit.order":                      "Only for your units.",
	"Unit.stance":                     "Only for your units.",
	"Unit.strength":                   "For your units what is left, in thousandths. For foreign ones how many quarters are left, 1 to 4.",
	"Unit.morale":                     "From 0 to 1000. Only for your units.",
	"Unit.routed":                     "It flees and takes no orders.",
	"Unit.supply":                     "How short of supply your unit is. Not set if it is supplied.",
	"Unit.aboard":                     "The ID of the ship that your unit is aboard.",
	"Unit.lacks_goods":                "It lacks what it uses besides food, such as gunpowder.",
	"UnitRoute.hexes":                 "Hexes still to enter, each as row * 360 + column.",
	"UnitOrder.hexes":                 "Hexes, each as row * 360 + column.",
	"UnitOrder.target":                "The ID of a unit or ship.",
	"Market.offers":                   "Open offers of others that you may take part in.",
	"Market.cargo":                    "What you have bought and not received yet.",
	"Market.prices":                   "Averages by good and hour of the last 48 hours, from trades that were open to everyone.",
	"Offer.price":                     "The limit: the least that a seller must get after the tariff, or the most that a buyer pays with it.",
	"Offer.id":                        "Names the offer for you alone.",
	"OwnOffer.partners":               "The only nations that may take part. If there are none, all may.",
	"TradePartner.tariff":             "In percent, on what you buy there.",
	"TradePartner.tariff_abroad":      "In percent, on what they buy from you.",
	"TradePartner.embargo":            "You have closed trade.",
	"TradePartner.embargo_abroad":     "They have closed trade.",
	"Raid.lost":                       "You had bought the goods. Otherwise you took them.",
	"Treaty.number":                   "Names the treaty between the two nations.",
	"Treaty.proposed":                 "You made the proposal.",
	"Treaty.signed":                   "It is in force. Otherwise it is an open proposal.",
	"Treaty.clauses":                  "In the terms you are the sender.",
	"Contract.pays":                   "You pay. Otherwise you are paid.",
	"Contract.good":                   "Not set for money.",
	"Contract.left":                   "Still to be paid, in thousandths.",
	"Warfare.causes":                  "Nations against which you have a cause for war.",
	"Warfare.wars":                    "All wars. They are public.",
	"Pact.notice_ticks":               "How long after a declaration the war starts.",
	"WarNotice.given":                 "You gave the notice. Otherwise you received it.",
	"CallToWar.received":              "You were called. Otherwise you called.",
	"CallToWar.binding":               "To refuse costs relation, reputation and the pact.",
	"MinorNation.favour":              "The favour that it has for you.",
	"MinorNation.rank":                "Your favour next to the highest of any other nation.",
	"Technology.queue":                "Work goes on only at the first entry that can proceed.",
	"Technology.unknown":              "All technologies that the nation does not know, with what they would cost it now.",
	"Technology.needed":               "Economy ticks of work that any technology takes.",
	"Espionage.reports":               "The latest reports of your spies, and foreign spies that were caught.",
	"SpyChance.success_percent":       "The chance that the spy does its work.",
	"SpyChance.least_capture_percent": "The least that the chance of capture can be.",
	"StandingOrders.rules":            "The one with the highest priority first.",
	"StandingRule.outcome":            "What came of the last evaluation.",
	"HistoricalEvents.questions":      "Events that wait for a choice of your nation.",
	"HistoricalEvents.happened":       "Events that have happened, as far as you may know.",
	"AwayReport.lines":                "What mattered most comes first. At most 12.",
	"AwayReport.rest":                 "How often other things happened. At most 8.",
	"AwayReport.others":               "How many events are in neither list.",
	"AwayReport.to_tick":              "Ask for what comes after this one next time.",
	"AwayLine.going":                  "It is still so.",
	"AwayLine.times":                  "How often. What has happened often may be counted from a little before the time asked for.",
	"AwayLine.subject_count":          "How many subjects there are in all, of which at most 3 are listed.",
	"AwaySubject.thing":               "A good, building, unit, technology or historical event.",
	"AwaySubject.hex":                 "Where, as row * 360 + column + 1.",
	"Siege.progress":                  "Ticks of the needed time that are done.",
	"Occupation.occupying":            "You occupy it. Otherwise the other nation does.",
	"Occupation.transfer_tick":        "When the province goes to the occupier.",
	"Congress.silent_favour":          "What counts for you if you do not vote.",
}
