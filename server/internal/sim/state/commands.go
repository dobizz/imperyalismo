package state

import (
	"errors"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

var errNoKind = errors.New("the command has no known kind")

// order is a decoded command. Each kind of command is one type.
type order interface {
	// owns reports whether everything that the order is about exists and belongs to the nation.
	owns(s *State, nation world.NationID) bool
	// apply carries the order out. If the result is not Accepted, it must have changed nothing. An error
	// means that the state can no longer be trusted.
	apply(s *State, tick kernel.Tick, random *kernel.Stream, nation world.NationID) (kernel.Result, error)
}

// decoder reads the payload of a command, which can be any bytes. It must refuse what makes no sense in
// any world.
type decoder func(payload []byte) (order, error)

// decode reads a Command of the protocol. The first kind comes with task P3-14.
func decode(payload []byte) (order, error) {
	if err := proto.Unmarshal(payload, &pb.Command{}); err != nil {
		return nil, err
	}
	return nil, errNoKind
}

func newQueue(decode decoder) (*queue, error) {
	return kernel.NewQueue(kernel.Rules[*State, order]{
		Decode: decode,
		Owns: func(s *State, seat kernel.Seat, o order) bool {
			nation, ok := s.Nation(seat)
			return ok && o.owns(s, nation)
		},
		Apply: func(s *State, tick kernel.Tick, random *kernel.Stream, seat kernel.Seat, o order) (kernel.Result, error) {
			nation, _ := s.Nation(seat)
			return o.apply(s, tick, random, nation)
		},
	})
}
