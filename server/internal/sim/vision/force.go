package vision

import (
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// force is what a player may know of the state of a unit: strength, full strength, morale and supply exactly for an
// own unit, and for others only how many quarters of the strength are left.
type force struct {
	own      bool
	strength uint32
	morale   uint32            // 0 for others, for which it is not sent at all.
	supply   world.SupplyStage // The same: 0 for others.
	full     uint32            // The same.
	dry      bool              // The same.
}

func forceOf(u *source, nation world.NationID) force {
	if u.Owner != nation {
		return force{strength: u.Quarters()}
	}
	//nolint:gosec // None is negative or large.
	return force{true, uint32(u.Strength), uint32(u.Morale), u.supply, uint32(u.FullStrength), u.dry}
}

// viewMorale returns nil for a unit of another nation.
func (f force) viewMorale() *uint32 {
	if !f.own {
		return nil
	}
	return proto.Uint32(f.morale)
}

// changeForce adds what has changed about the strength, morale and supply of a unit to its move. The strength of a unit never
// becomes 0, because it is gone then.
func changeForce(move *pb.UnitMove, old, now force) {
	if now.strength != old.strength {
		move.Strength = now.strength
	}
	if now.morale != old.morale {
		move.Morale = now.viewMorale()
	}
	if now.supply != old.supply {
		move.Supply = pb.SupplyStage(now.supply).Enum() // Own units only: it stays 0 for others.
	}
	if now.full != old.full {
		move.FullStrength = now.full
	}
	if now.dry != old.dry {
		move.LacksGoods = proto.Bool(now.dry)
	}
}
