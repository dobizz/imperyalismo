package planner

import (
	"slices"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	// peoplePerLuxury is how many people there are for each building that makes luxuries.
	peoplePerLuxury = 60 * unit
	mostTraining    = 2 // Workers in one order.
)

// grow spends what is left on what pays: precious metals, farms, surveys, luxuries and training.
func (t *plan) grow() {
	if t.frozen || t.hungry {
		return
	}
	t.mine()
	t.addFarm()
	t.prospect()
	t.addLuxury()
	t.train()
	t.educate()
}

// mine digs for the metals that become coins, the best first.
func (t *plan) mine() {
	var best step
	most := int64(0)
	for _, kind := range t.rules.buildings {
		for _, w := range kind.works {
			out := w.outputs[0]
			pays := out.amount * t.rules.coin[out.good] / unit
			if !kind.extracts || pays <= most {
				continue
			}
			// A mine at half its output still pays more than anything else.
			if at := t.site(kind, out.good, w.labour/2); at != nil {
				best, most = step{kind, out.good, at}, pays
			}
		}
	}
	if best.at != nil {
		t.build(best, false)
	}
}

// prospect surveys one province at a time, the one with the most room for a mine first.
func (t *plan) prospect() {
	var best *province
	done := int64(0)
	for _, p := range t.provinces {
		if s := p.view.GetSurvey(); s != nil {
			if !s.GetFinished() {
				return
			}
			done++
			continue
		}
		if p.linked && p.free > 0 && t.memory.allows("survey "+p.key, t.minute) && (best == nil || p.spare > best.spare) {
			best = p
		}
	}
	if best != nil && done < t.rules.level.Surveys && t.budget.spend([]amount{{money, t.rules.survey}}, false) {
		t.order(&pb.Command{Intention: &pb.Command_ProspectProvince{ProspectProvince: &pb.ProspectProvince{Province: best.key}}})
	}
}

// addLuxury makes some luxuries, which artisans want and which sell well. It takes the shortest way to any.
func (t *plan) addLuxury() {
	if t.free <= 2*t.seatsHeld() {
		return
	}
	makers := int64(0)
	for _, p := range t.view.GetEconomy().GetProvinces() {
		for _, b := range p.GetBuildings() {
			if slices.ContainsFunc(b.GetMade(), func(m *pb.Stock) bool { return t.rules.luxury[m.GetGood()] }) {
				makers++
			}
		}
		for _, q := range p.GetQueue() {
			if t.makesLuxury(q.GetBuilding(), q.GetGood()) {
				makers++
			}
		}
	}
	if makers*peoplePerLuxury > t.people {
		return
	}
	fewest, first := 0, step{}
	for _, good := range t.rules.goods {
		if !t.rules.luxury[good] {
			continue
		}
		if steps, begin, ok := t.way(good, t.flow[good]+1, deepest); ok && (fewest == 0 || steps < fewest) {
			fewest, first = steps, begin
		}
	}
	if fewest > 0 {
		t.build(first, false)
	}
}

func (t *plan) makesLuxury(key, good string) bool {
	kind := t.rules.byKey[key]
	if kind == nil {
		return false
	}
	w, ok := kind.does(good)
	return ok && t.rules.luxury[w.outputs[0].good]
}

// train makes artisans where hands are short, as far as there are luxuries for them. Without those they work
// no more than laborers.
func (t *plan) train() {
	flow, stock := t.luxuries()
	for _, p := range t.provinces {
		if p.view.GetArtisanTraining().GetWorkers() > 0 {
			return
		}
	}
	if stock < foodKept*t.rules.artisanWants {
		return
	}
	for _, p := range t.provinces {
		if p.spare >= 0 || p.view.GetLaborers() < mostTraining*unit {
			continue
		}
		workers := min(mostTraining, (-p.spare+unit-1)/unit, flow/t.rules.artisanWants)
		if workers <= 0 || !t.budget.spend(times(t.rules.artisan, workers), false) {
			return
		}
		t.order(&pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{
			Province: p.key, Artisans: uint32(workers), //nolint:gosec // One or two.
		}}})
		return
	}
}

// educated is how many of 100 people a grown nation wants to be artisans, and pupils how many it trains in a province at a
// time.
const educated, pupils = 20, 10

// artisans returns how many artisans and masters there are, and how many a level with a taste for luxuries wants.
func (t *plan) artisans() (have, want int64) {
	for _, p := range t.provinces {
		have += p.view.GetArtisans() + p.view.GetMasters() + int64(p.view.GetArtisanTraining().GetWorkers())*unit
	}
	if t.rules.level.Luxuries > 0 && t.grown() {
		want = t.people * educated / 100
	}
	return have, want
}

// educate makes artisans out of what a grown nation has to spare, as far as its luxuries last for them for some hours.
func (t *plan) educate() {
	have, want := t.artisans()
	_, stock := t.luxuries()
	if want == 0 {
		return
	}
	want = min(want, stock*unit/(t.rules.level.Luxuries*60*t.rules.artisanWants))
	for _, p := range t.provinces {
		workers := min(pupils, (want-have)/unit, p.view.GetLaborers()/(2*unit))
		if workers <= 0 || p.view.GetArtisanTraining().GetWorkers() > 0 {
			continue
		}
		if !t.budget.covers(times(t.rules.artisan, workers), false) {
			return
		}
		t.budget.spend(times(t.rules.artisan, workers), false)
		if t.order(&pb.Command{Intention: &pb.Command_TrainWorkers{TrainWorkers: &pb.TrainWorkers{
			Province: p.key, Artisans: uint32(workers), //nolint:gosec // At most ten.
		}}}) {
			have += workers * unit
		}
	}
}

func times(cost []amount, n int64) []amount {
	list := slices.Clone(cost)
	for i := range list {
		list[i].amount *= n
	}
	return list
}
