package hostile

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// invented is an ID that nobody has given to anything.
const invented = 0xdeadbeefdeadbeef

// often is how many times more often something is chosen that has a chance to work.
const often = 4

// Study returns what an attacker knows: the public game data, and what is in the views that it has. More than one view stands
// for one who has the IDs of other players too. Most things that it names are its own or take part in the match, or hardly
// any message would get past the first check.
func Study(set *content.Set, own *pb.ViewSnapshot, others ...*pb.ViewSnapshot) Known {
	var nations, goods, events, choices, provinces []string
	for key := range set.Nations.All() {
		nations = append(nations, key)
	}
	for key := range set.Goods.All() {
		goods = append(goods, key)
	}
	for key, event := range set.Events.All() {
		events = append(events, key)
		for _, choice := range event.Choices {
			choices = append(choices, string(choice.Key))
		}
	}
	words := map[string][]string{
		"good": goods, "event": events, "choice": choices, "technology": slices.Collect(keys(set.Techs.All())),
		"building": slices.Collect(keys(set.Buildings.All())), "unit": slices.Collect(keys(set.Units.All())), "body": {"hello"},
	}
	var mine, playing []string
	for _, p := range own.GetEconomy().GetProvinces() {
		mine = append(mine, p.GetProvince())
	}
	for key := range set.Map.All() {
		provinces = append(provinces, key)
	}
	for _, r := range own.GetRelations() {
		playing = append(playing, r.GetNation())
	}
	words["province"] = weigh(provinces, mine)
	for _, field := range []string{"nation", "partner", "recipient", "caller", "enemy", "proposer"} {
		words[field] = weigh(nations, playing)
	}
	numbers := map[string][]int64{
		"hours": {24, 48, 72, 168}, "every_hours": {1, 6, 24}, "after_hours": {0, 1, 24}, "times": {1, 3, 10}, "instalments": {1, 3, 10},
		"quantity": {1000, 2000, 10_000}, "amount": {1000, 5000, 100_000}, "money": {0, 1000, 100_000}, "repayment": {1000, 6000, 110_000},
		"price": {1, 100, 2000}, "column": {0}, "row": {0}, "ducats": {1, 100, 1000}, "artisans": {0, 1, 2}, "masters": {0, 1, 2},
	}
	for _, u := range own.GetUnits() {
		numbers["column"] = append(numbers["column"], int64(u.GetColumn()))
		numbers["row"] = append(numbers["row"], int64(u.GetRow()))
	}
	var ids, ownIDs []uint64
	for _, view := range append([]*pb.ViewSnapshot{own}, others...) {
		for _, u := range slices.Concat(view.GetUnits(), view.GetLastSeenUnits()) {
			ids = append(ids, u.GetId())
			if view == own && u.GetOwner() == own.GetNation() {
				ownIDs = append(ownIDs, u.GetId())
			}
		}
		for _, o := range view.GetMarket().GetOwnOffers() {
			ids = append(ids, o.GetId())
		}
		for _, o := range view.GetMarket().GetOffers() {
			ids = append(ids, o.GetId())
		}
	}
	return Known{Words: words, Numbers: numbers, IDs: weigh(append(ids, invented), ownIDs)}
}

// weigh returns a list from which a random choice is one of the favoured ones much more often than one of the others.
func weigh[T any](all, favoured []T) []T {
	list := slices.Clone(all)
	for len(favoured) > 0 && len(list) < (1+often)*len(all) {
		list = append(list, favoured...)
	}
	return list
}

func keys[T any](all func(func(string, T) bool)) func(func(string) bool) {
	return func(yield func(string) bool) {
		for key := range all {
			if !yield(key) {
				return
			}
		}
	}
}
