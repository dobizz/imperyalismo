package planner

import (
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// payback is how many minutes a technology may take to earn back its price.
func (r *rules) payback() int64 { return r.level.ResearchPayback * 60 }

func (t *plan) cancelResearch(key string) {
	t.order(&pb.Command{Intention: &pb.Command_CancelResearch{CancelResearch: &pb.CancelResearch{Technology: key}}})
}

// research works on one technology at a time, the one that earns most for its price. It takes money bit by bit
// and never asks, so it is stopped when it eats into the reserve.
func (t *plan) research() {
	view := t.view.GetTechnology()
	if queue := view.GetQueue(); len(queue) > 0 {
		if t.money < t.budget.keep[money]/2 {
			t.cancelResearch(queue[0].GetTechnology())
		}
		return
	}
	if t.frozen || t.hungry || view.GetNeeded() == 0 {
		return
	}
	unknown := map[string]*pb.UnknownTechnology{}
	for _, u := range view.GetUnknown() {
		unknown[u.GetTechnology()] = u
	}
	year := content.StartYear + t.minute*t.rules.techYears/int64(view.GetNeeded())
	var best *pb.UnknownTechnology
	most := int64(0)
	for key, tech := range t.rules.set.Techs.All() {
		if unknown[key] == nil {
			continue
		}
		price, first, ok := t.chain(key, unknown, year)
		gain := (t.gain(tech) + t.rules.level.Curiosity) * t.rules.payback()
		if !ok || gain < price || !t.memory.allows("research "+first.GetTechnology(), t.minute) {
			continue
		}
		if score := gain * 100 / max(price, 1); score > most {
			best, most = first, score
		}
	}
	if best == nil || !t.canPay(best, int64(view.GetNeeded())) {
		return
	}
	t.order(&pb.Command{Intention: &pb.Command_QueueResearch{QueueResearch: &pb.QueueResearch{Technology: best.GetTechnology()}}})
}

// canPay reports whether the nation can afford a technology beside everything else: its paper at once, and its
// money from what it has or earns.
func (t *plan) canPay(u *pb.UnknownTechnology, minutes int64) bool {
	paperLeft := t.budget.have[paper] - paperKept
	if t.flow[paper] <= 0 && t.capacity-t.loadSoon() > 2*t.rules.seatCapacity {
		paperLeft = t.budget.have[paper] // No seat is needed for long.
	}
	moneyLeft := t.budget.have[money] - t.budget.keep[money]
	return paperLeft >= u.GetPaper() && moneyLeft > 0 && moneyLeft+t.net()*minutes/2 >= u.GetMoney()
}

// chain returns the price of a technology with all that has to come before it, and which of them is first.
func (t *plan) chain(key string, unknown map[string]*pb.UnknownTechnology, year int64) (int64, *pb.UnknownTechnology, bool) {
	tech, _ := t.rules.set.Techs.Get(key)
	if tech.AvailableFrom > year {
		return 0, nil, false
	}
	own := unknown[key]
	price := own.GetMoney() + own.GetPaper()*t.rules.worth[paper]/unit
	first := own
	for _, p := range tech.Prerequisites {
		if unknown[string(p)] == nil {
			continue
		}
		more, begin, ok := t.chain(string(p), unknown, year)
		if !ok {
			return 0, nil, false
		}
		price += more
		if first == own {
			first = begin
		}
	}
	return price, first, true
}

// gain estimates what a technology earns the nation in a minute, in thousandths of a ducat.
func (t *plan) gain(tech content.Tech) (total int64) {
	for _, e := range tech.Effects {
		switch {
		case e.Kind == content.TechEffectOutput && t.rules.food[string(e.Good)]:
			if made := t.made(string(e.Good)); t.canGovern(made * e.Percent / 100) {
				total += made * e.Percent / 100 * t.rules.tax / t.rules.eats
			}
		case e.Kind == content.TechEffectOutput:
			total += t.made(string(e.Good)) * e.Percent / 100 * t.rules.worth[string(e.Good)] / unit / 2
		case e.Kind == content.TechEffectBalance:
			switch e.Number {
			case "tax_per_population":
				total += t.people * t.rules.tax / unit * e.Percent / 100
			case "capacity_base":
				total += e.Percent * t.rules.tax // The base is 100 points, and each governs a unit of people.
			case "research_cost_percent":
				total += -e.Percent * researchWorth
			case "transport_per_wagon":
				if t.land < 2*carried {
					total += e.Percent * researchWorth
				}
			}
		}
	}
	return total
}

// researchWorth is what 1% off research, or 1% more wagons where they are short, is worth in a minute.
const researchWorth = 15

// canGovern reports whether there is room for governor's seats for the people whom more food would feed.
func (t *plan) canGovern(food int64) bool {
	missing := t.loadSoon() + food/t.rules.eats - t.capacity
	return missing <= 0 || int64(t.free)*t.rules.seatCapacity > missing && t.flow[lumber] > 0
}

// made returns how much of a good was made in the last minute.
func (t *plan) made(good string) (total int64) {
	for _, p := range t.view.GetEconomy().GetProvinces() {
		for _, b := range p.GetBuildings() {
			i := slices.IndexFunc(b.GetMade(), func(m *pb.Stock) bool { return m.GetGood() == good })
			if i >= 0 {
				total += b.GetMade()[i].GetAmount()
			}
		}
	}
	return total
}
