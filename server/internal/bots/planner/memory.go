package planner

import (
	"github.com/dobizz/imperyalismo/server/internal/bots"
	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	firstPause   = 10      // Minutes for which an order is not repeated after it was refused.
	longestPause = 24 * 60 // The pause doubles with each refusal up to this.
)

// memory is what the planner remembers between decisions. All of it may be lost: then the planner asks for
// something once more that was refused, and that is all.
type memory struct {
	minute  int64 // That of the last decision.
	refused map[string]refusal
	// posted is the minute in which an offer was last posted, by good.
	posted map[string]int64
}

type refusal struct{ until, pause int64 }

func newMemory() memory {
	return memory{minute: -1, refused: map[string]refusal{}, posted: map[string]int64{}}
}

// learn takes the results of earlier commands.
func (m *memory) learn(results []bots.Result, minute int64) {
	for _, r := range results {
		key := orderKey(r.Command)
		switch r.Result.GetCode() {
		case pb.CommandResultCode_COMMAND_RESULT_CODE_ACCEPTED:
			delete(m.refused, key)
		case pb.CommandResultCode_COMMAND_RESULT_CODE_RATE_LIMITED: // Nothing is wrong with the order.
		default:
			m.pause(key, minute)
		}
	}
}

func (m *memory) pause(key string, minute int64) {
	pause := min(max(firstPause, 2*m.refused[key].pause), longestPause)
	m.refused[key] = refusal{minute + pause, pause}
}

// allows reports whether an order may be given now.
func (m *memory) allows(key string, minute int64) bool { return minute >= m.refused[key].until }

// orderKey names what a command asks for. Orders that would be refused for the same reason share a name.
func orderKey(c *pb.Command) string {
	switch o := c.GetIntention().(type) {
	case *pb.Command_QueueBuilding:
		return buildKey(o.QueueBuilding.GetProvince(), o.QueueBuilding.GetBuilding(), o.QueueBuilding.GetGood())
	case *pb.Command_PostOffer:
		if o.PostOffer.GetSide() == pb.OfferSide_OFFER_SIDE_BUY {
			return buyKey // A debt, such as a loan in default, stops all of them.
		}
		return "sell " + o.PostOffer.GetGood()
	case *pb.Command_QueueResearch:
		return "research " + o.QueueResearch.GetTechnology()
	case *pb.Command_ProspectProvince:
		return "survey " + o.ProspectProvince.GetProvince()
	case *pb.Command_TrainWorkers:
		return "train " + o.TrainWorkers.GetProvince()
	}
	return "other"
}

const buyKey = "buy"

func buildKey(province, building, good string) string {
	return "build " + province + " " + building + " " + good
}
