package driver

import (
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// copies makes the copies of the views that a brain gets. Views share most of their parts with the match and with each
// other, and a part that has changed is a new object. So a part is copied once, and the brain gets the same copy again
// as long as the part is the same. The match is safe whatever a brain does to a copy.
type copies struct {
	last, copy *pb.ViewSnapshot // The last view, without its hexes, and what the brain got.
}

// of returns a copy of a view without the hexes.
func (c *copies) of(view *pb.ViewSnapshot) *pb.ViewSnapshot {
	if c.last == nil {
		c.last, c.copy = &pb.ViewSnapshot{}, &pb.ViewSnapshot{}
	}
	was, had := c.last, c.copy
	now := &pb.ViewSnapshot{
		Sequence:       view.Sequence,
		Tick:           view.Tick,
		Nation:         view.Nation,
		Towns:          list(was.Towns, had.Towns, view.Towns),
		Units:          list(was.Units, had.Units, view.Units),
		LastSeenUnits:  list(was.LastSeenUnits, had.LastSeenUnits, view.LastSeenUnits),
		Economy:        part(was.Economy, had.Economy, view.Economy),
		Market:         part(was.Market, had.Market, view.Market),
		Technology:     part(was.Technology, had.Technology, view.Technology),
		Espionage:      part(was.Espionage, had.Espionage, view.Espionage),
		Embassies:      list(was.Embassies, had.Embassies, view.Embassies),
		Sieges:         list(was.Sieges, had.Sieges, view.Sieges),
		Contracts:      list(was.Contracts, had.Contracts, view.Contracts),
		Warfare:        part(was.Warfare, had.Warfare, view.Warfare),
		Occupations:    list(was.Occupations, had.Occupations, view.Occupations),
		StandingOrders: part(was.StandingOrders, had.StandingOrders, view.StandingOrders),
		SupplyReach:    part(was.SupplyReach, had.SupplyReach, view.SupplyReach),
		Obligations:    part(was.Obligations, had.Obligations, view.Obligations),
		Relations:      list(was.Relations, had.Relations, view.Relations),
		Treaties:       part(was.Treaties, had.Treaties, view.Treaties),
		PeaceTalks:     part(was.PeaceTalks, had.PeaceTalks, view.PeaceTalks),
		MinorNations:   list(was.MinorNations, had.MinorNations, view.MinorNations),
		Vassalages:     part(was.Vassalages, had.Vassalages, view.Vassalages),
		Eliminated:     list(was.Eliminated, had.Eliminated, view.Eliminated),
		Congress:       part(was.Congress, had.Congress, view.Congress),
		Blockades:      part(was.Blockades, had.Blockades, view.Blockades),
		Scoreboard:     part(was.Scoreboard, had.Scoreboard, view.Scoreboard),

		HistoricalEvents: part(was.HistoricalEvents, had.HistoricalEvents, view.HistoricalEvents),
	}
	c.last, c.copy = view, now
	return now
}

// message is a pointer to a message of the protocol.
type message interface {
	comparable
	proto.Message
}

// part returns a copy of a message: the one that it had if the message is still the one that it was.
func part[M message](was, had, now M) M {
	if now == was {
		return had
	}
	return proto.CloneOf(now)
}

// list does the same for each message of a list.
func list[M message](was, had, now []M) []M {
	if len(now) == 0 {
		return nil
	}
	if len(now) == len(was) && &now[0] == &was[0] {
		return had
	}
	copied := make([]M, len(now))
	var places map[M]int // Of the old messages, once one is not where it was. For lookup only.
	for i, m := range now {
		if i < len(was) && m == was[i] {
			copied[i] = had[i]
			continue
		}
		if places == nil {
			places = make(map[M]int, len(was))
			for at, old := range was {
				places[old] = at
			}
		}
		if at, ok := places[m]; ok {
			copied[i] = had[at]
		} else {
			copied[i] = proto.CloneOf(m)
		}
	}
	return copied
}
