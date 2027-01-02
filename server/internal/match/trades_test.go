package match

import (
	"fmt"
	"slices"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/trade"
	"github.com/dobizz/imperyalismo/server/internal/store"
	"github.com/dobizz/imperyalismo/server/internal/wait"
)

type tradeList []string

func (l *tradeList) Sold(match store.MatchID, tick kernel.Tick, buyer, seller store.Seat, sale trade.SeatSale) {
	*l = append(*l, fmt.Sprintf("%s %d %s %s %d %d", match, tick, buyer.User, seller.User, sale.Paid, sale.Worth))
}

// Only trades between two seats that players control are told, once for each economy tick.
func TestTradesBetweenPlayersAreTold(t *testing.T) {
	wait.Bubble(t, func(t *testing.T) {
		s, told := newMemory(), &tradeList{}
		v := startServer(t, s, func(c *HostConfig) {
			c.Trades = told
			c.Rules = plot{sales: []trade.SeatSale{{Buyer: 1, Seller: 2, Paid: 5, Worth: 7}, {Buyer: 9, Seller: 1}}}.rules(t)
		})
		v.ticks(int(kernel.Economy) + 5)
		if len(*told) != 0 {
			t.Errorf("told of the trade with a bot: %v", *told)
		}
		s.set(func() {
			s.match.Seats = slices.Clone(s.match.Seats)
			s.match.Seats[1].User, s.match.Seats[1].Controller, s.match.Seats[1].BotLevel = "bob", store.ControllerHuman, ""
		})
		v.ticks(int(kernel.Economy))
		if want := fmt.Sprintf("%s 600 alice bob 5 7", matchID); len(*told) != 1 || (*told)[0] != want {
			t.Errorf("told %v, want %s", *told, want)
		}
		v.stop()
	})
}
