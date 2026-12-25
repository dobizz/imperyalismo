package gateway

import (
	"errors"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

// ErrCommandID reports a command whose ID is not a UUID in its usual form with small letters.
var ErrCommandID = errors.New("invalid command ID")

// EncodeCommand checks a command and returns its ID and the payload that goes to the match and into the
// log. Every way into a match that takes commands as messages uses it.
func EncodeCommand(c *pb.Command) (id kernel.CommandID, payload []byte, err error) {
	id, ok := parseID(c.GetClientCommandId())
	if !ok {
		return id, nil, ErrCommandID
	}
	payload, err = proto.Marshal(c)
	return id, payload, err
}

// FormatCommandID writes an ID as it is in messages.
func FormatCommandID(id kernel.CommandID) string { return formatID(id) }
