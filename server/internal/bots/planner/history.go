package planner

import (
	"github.com/dobizz/imperyalismo/server/internal/content"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// goodwill is what a point of relation with another nation is worth when the nation answers a historical event.
const goodwill = unit

// answerEvents answers every historical event that asks the nation, at once. Levels that do not weigh the choices take the
// default, which is what the nation did in history.
func (t *plan) answerEvents() {
	for _, q := range t.view.GetHistoricalEvents().GetQuestions() {
		choice := q.GetDefaultChoice()
		if event, ok := t.rules.set.Events.Get(q.GetEvent()); ok && t.rules.level.WeighsEvents > 0 {
			choice = t.bestChoice(event)
		}
		t.order(&pb.Command{Intention: &pb.Command_ChooseEvent{ChooseEvent: &pb.ChooseEvent{Event: q.GetEvent(), Choice: choice}}})
	}
}

// bestChoice returns the key of the choice that is worth most to the nation: the default, unless another one is worth more.
func (t *plan) bestChoice(event content.Event) string {
	best := event.Default
	first, _ := event.Choice(best)
	most := t.worthOf(first.Effects)
	for _, c := range event.Choices {
		if worth := t.worthOf(c.Effects); worth > most {
			best, most = c.Key, worth
		}
	}
	return best
}

// worthOf adds up what effects bring the nation, in thousandths of a ducat. It knows only its own side of them.
func (t *plan) worthOf(effects []content.Effect) (worth int64) {
	move := func(e content.Effect, good string, amount int64) {
		if string(e.Nation) == t.view.GetNation() {
			worth -= t.loses(good, min(amount, t.has(good)))
		} else if string(e.Other) == t.view.GetNation() {
			worth += t.gets(good, amount)
		}
	}
	for _, e := range effects {
		switch e.Kind {
		case content.EffectLoseGood:
			move(e, string(e.Good), t.has(string(e.Good))*e.Percent/100)
		case content.EffectTransferGood:
			move(e, string(e.Good), e.Amount)
		case content.EffectTransferMoney:
			move(e, money, e.Money)
		case content.EffectRelation:
			points, _ := t.rules.set.Balance.Get("relation_" + e.Cause)
			worth += points.Value * goodwill
		case content.EffectUnits:
			for _, c := range t.terms(string(e.Unit)) {
				worth += e.Count * t.gets(c.good, c.amount)
			}
		}
	}
	return worth
}

// has is what the nation has of a good, or of money.
func (t *plan) has(good string) int64 {
	if good == money {
		return t.money
	}
	return t.stock[good]
}
