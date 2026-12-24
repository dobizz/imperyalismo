package gateway

import (
	"errors"
	"testing"

	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
)

func TestEncodeCommand(t *testing.T) {
	want := kernel.CommandID{1, 2, 3, 15: 16}
	command := &pb.Command{ClientCommandId: FormatCommandID(want)}
	id, payload, err := EncodeCommand(command)
	decoded := &pb.Command{}
	if err != nil || id != want || proto.Unmarshal(payload, decoded) != nil || !proto.Equal(decoded, command) {
		t.Errorf("EncodeCommand() = %x, %x, %v", id, payload, err)
	}
	if _, _, err := EncodeCommand(&pb.Command{ClientCommandId: "one"}); !errors.Is(err, ErrCommandID) {
		t.Errorf("EncodeCommand() of a bad ID: %v", err)
	}
	command.Intention = &pb.Command_AcceptTreaty{AcceptTreaty: &pb.AcceptTreaty{Nation: "\xff"}}
	if _, _, err := EncodeCommand(command); err == nil {
		t.Error("EncodeCommand() took text that is not UTF-8")
	}
}
