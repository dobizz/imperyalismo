package gateway

import (
	"testing"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
	"github.com/dobizz/imperyalismo/server/internal/hostile"
)

// FuzzClientMessage gives any bytes to the first code that reads what a client sends. A message that it takes must mean the
// same when it is read again, because a command goes into the log that way and a replay reads it from there.
func FuzzClientMessage(f *testing.F) {
	forger := hostile.NewForger(1, hostile.Known{})
	for _, kind := range hostile.Kinds() {
		f.Add(hostile.Encode(forger.Plausible(kind)))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		message, err := parse(websocket.MessageBinary, data)
		if err != nil {
			return
		}
		if viewport := message.GetSetViewport(); viewport != nil {
			validViewport(viewport)
		}
		command := message.GetCommand()
		if command == nil {
			return
		}
		id, payload, err := EncodeCommand(command)
		if err != nil {
			return
		}
		if FormatCommandID(id) != command.GetClientCommandId() {
			t.Errorf("the ID %q became %q", command.GetClientCommandId(), FormatCommandID(id))
		}
		logged := &pb.Command{}
		if err := proto.Unmarshal(payload, logged); err != nil {
			t.Fatalf("the log has a command that nobody can read: %v", err)
		}
		if !proto.Equal(command, logged) {
			t.Errorf("%v is in the log as %v", command, logged)
		}
		if len(logged.ProtoReflect().GetUnknown()) > 0 {
			t.Error("fields that this version does not know got into the log")
		}
	})
}
