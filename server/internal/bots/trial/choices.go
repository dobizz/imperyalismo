package trial

import (
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// Choices is what a bot has done with its nation: the orders that it gave, whether they were accepted or not, and what its
// views said. It shows how bots differ in their taste and not only in their success.
type Choices struct {
	Offers    int `json:"offers"`    // To sell or to buy.
	Proposals int `json:"proposals"` // Treaties, also as an answer to one.
	Payments  int `json:"payments"`  // To minor nations.
	Wars      int `json:"wars"`      // Declared.
	Recruits  int `json:"recruits"`
	Studies   int `json:"studies"` // Technologies that it began.

	// Sales is the money from the market, and Research what research cost, in ducats.
	Sales    int64 `json:"sales"`
	Research int64 `json:"research"`
	// Army is the average number of units.
	Army float64 `json:"army"`
	// Offered is the average of the units of goods that it offered for sale.
	Offered float64 `json:"offered"`
	// The rest is as in the last view.
	Provinces    int `json:"provinces"`
	Technologies int `json:"technologies"`
	Treaties     int `json:"treaties"`
	Pacts        int `json:"pacts"`

	minute, minutes, units int64
	offered                int64
	sales, research        int64 // Thousandths.
}

// order counts what a brain orders.
func (c *Choices) order(command *pb.Command) {
	switch command.GetIntention().(type) {
	case *pb.Command_PostOffer:
		c.Offers++
	case *pb.Command_ProposeTreaty, *pb.Command_CounterTreaty:
		c.Proposals++
	case *pb.Command_SubsidizeMinorNation:
		c.Payments++
	case *pb.Command_DeclareWar:
		c.Wars++
	case *pb.Command_RecruitUnit:
		c.Recruits++
	case *pb.Command_QueueResearch:
		c.Studies++
	}
}

// see counts what a view says, once for each minute of the economy.
func (c *Choices) see(view *pb.ViewSnapshot) {
	minute := int64(view.GetTick()) / int64(kernel.Economy)
	if minute == c.minute {
		return
	}
	c.minute = minute
	c.minutes++
	for _, f := range view.GetEconomy().GetFlows() {
		switch {
		case f.GetGood() != "":
		case f.GetReason() == pb.FlowReason_FLOW_REASON_TRADE:
			c.sales += f.GetGained()
		case f.GetReason() == pb.FlowReason_FLOW_REASON_RESEARCH:
			c.research += f.GetLost()
		}
	}
	for _, u := range view.GetUnits() {
		if u.GetOwner() == view.GetNation() {
			c.units++
		}
	}
	for _, o := range view.GetMarket().GetOwnOffers() {
		if o.GetSide() == pb.OfferSide_OFFER_SIDE_SELL {
			c.offered += o.GetQuantity() / 1000
		}
	}
	c.Pacts = len(view.GetObligations().GetPacts())
	c.Provinces, c.Technologies, c.Treaties = len(view.GetEconomy().GetProvinces()), len(view.GetTechnology().GetKnown()), 0
	for _, x := range view.GetTreaties().GetTreaties() {
		if x.GetSigned() {
			c.Treaties++
		}
	}
	c.Sales, c.Research, c.Army = c.sales/1000, c.research/1000, float64(c.units)/float64(c.minutes)
	c.Offered = float64(c.offered) / float64(c.minutes)
}
