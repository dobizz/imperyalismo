// Package prototest checks that Go and TypeScript read each other's messages.
//
// Each side writes its encoding of the same messages to testdata and decodes the other's. The
// TypeScript half is web/src/net/protocol.test.ts. After changing a message, change both and run:
//
//	cd server && go test ./internal/prototest -update
//	pnpm --dir web exec vitest run src/net/protocol.test.ts --update
package prototest

import (
	"encoding/json"
	"flag"
	"maps"
	"math"
	"os"
	"slices"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

const (
	goFixture         = "testdata/go.json"
	typescriptFixture = "testdata/typescript.json"
	commandID         = "0b9f6a52-6f0c-4d0e-9a55-3f1f2f7f3c11"
)

var update = flag.Bool("update", false, "rewrite testdata/go.json")

// messages must match the messages in web/src/net/protocol.test.ts.
var messages = map[string]proto.Message{
	"client.hello": &pb.ClientMessage{Message: &pb.ClientMessage_Hello{
		Hello: &pb.Hello{ProtocolVersion: 1},
	}},
	"client.command": &pb.ClientMessage{Message: &pb.ClientMessage_Command{
		Command: &pb.Command{ClientCommandId: commandID},
	}},
	"client.set_viewport": &pb.ClientMessage{Message: &pb.ClientMessage_SetViewport{
		SetViewport: &pb.SetViewport{WestColumn: 350, NorthRow: 0, Columns: 40, Rows: 25},
	}},
	"client.ping": &pb.ClientMessage{Message: &pb.ClientMessage_Ping{
		Ping: &pb.Ping{Nonce: math.MaxUint32},
	}},
	"client.send_chat": &pb.ClientMessage{Message: &pb.ClientMessage_SendChat{
		SendChat: &pb.SendChat{Nonce: 9, Recipient: "ming_china", Body: "<b>明</b> 🏰"},
	}},
	"client.mute_nation": &pb.ClientMessage{Message: &pb.ClientMessage_MuteNation{
		MuteNation: &pb.MuteNation{Nonce: 10, Nation: "ming_china", Muted: true},
	}},
	"client.preview_orders": &pb.ClientMessage{Message: &pb.ClientMessage_PreviewOrders{
		PreviewOrders: &pb.PreviewOrders{
			Nonce: 11, Position: new(uint32),
			Draft: &pb.PutRule{On: true, Kind: &pb.PutRule_AnswerCalls{AnswerCalls: &pb.AnswerCallsRule{
				Answer: pb.RuleAnswer_RULE_ANSWER_ACCEPT, Relation: -200, Attacked: true,
			}}},
			Reserves: []*pb.SetReserve{{Amount: 5_000}, {Good: "grain"}},
		},
	}},
	"server.orders_preview": &pb.ServerMessage{Message: &pb.ServerMessage_OrdersPreview{
		OrdersPreview: &pb.OrdersPreview{
			Nonce: 11, Code: pb.PreviewResultCode_PREVIEW_RESULT_CODE_DONE, Tick: 299,
			Rules: []*pb.RulePreview{
				{
					Rule: 4, On: true, Outcome: pb.RuleOutcome_RULE_OUTCOME_DONE,
					Effects: []*pb.RuleEffect{
						{Effect: &pb.RuleEffect_TakenBack{TakenBack: &pb.OfferTakenBack{}}},
						{Effect: &pb.RuleEffect_Offer{Offer: &pb.OfferPosted{Buy: true, Good: "grain", Quantity: 120_000, Price: 5_000}}},
					},
					Costs: []*pb.Stock{{Amount: 600_000}},
				},
				{Draft: true},
			},
		},
	}},
	"server.away_report": &pb.ServerMessage{Message: &pb.ServerMessage_AwayReport{
		AwayReport: &pb.AwayReport{
			LastVisitTick: 300, FromTick: 300, ToTick: 18_600, Again: true, Others: 2,
			Lines: []*pb.AwayLine{
				{
					Event: pb.AwayEvent_AWAY_EVENT_RULE_FAILED, Importance: pb.AwayImportance_AWAY_IMPORTANCE_IMPORTANT,
					Subjects:     []*pb.AwaySubject{{Province: "kent", Thing: "grain", Hex: 71_640, Times: 3, Amount: 9_000_000_000}},
					SubjectCount: 1, Times: 3, FirstTick: 301, LastTick: 18_600, Going: true, LastedTicks: 9_000,
					Rule: 4, RuleKind: pb.AwayRuleKind_AWAY_RULE_KIND_BUY, Outcome: pb.RuleOutcome_RULE_OUTCOME_RESERVE,
				},
				{
					Event: pb.AwayEvent_AWAY_EVENT_VASSAL_LOST, Reason: pb.AwayReason_AWAY_REASON_BROKE_AWAY,
					Subjects: []*pb.AwaySubject{{Nation: "ming_china", Enemy: "france"}},
				},
				{Mission: pb.SpyMission_SPY_MISSION_SCOUT, SpyOutcome: pb.SpyOutcome_SPY_OUTCOME_SUCCESS, Level: pb.WorkerLevel_WORKER_LEVEL_MASTER},
			},
			Rest: []*pb.AwayCount{{Event: pb.AwayEvent_AWAY_EVENT_RULE_ACTED, Times: 14}},
		},
	}},
	"server.chat_history": &pb.ServerMessage{Message: &pb.ServerMessage_ChatHistory{
		ChatHistory: &pb.ChatHistory{
			Messages: []*pb.ChatMessage{{Sender: "france", Body: "to everyone", SentAt: 1_798_000_000}},
			Muted:    []string{"ming_china"},
		},
	}},
	"server.chat_message": &pb.ServerMessage{Message: &pb.ServerMessage_ChatMessage{
		ChatMessage: &pb.ChatMessage{Sender: "france", Recipient: "ming_china", Body: "明 🏰", SentAt: 5_000_000_000},
	}},
	"server.chat_result": &pb.ServerMessage{Message: &pb.ServerMessage_ChatResult{
		ChatResult: &pb.ChatResult{Nonce: 9, Code: pb.ChatResultCode_CHAT_RESULT_CODE_RATE_LIMITED},
	}},
	"server.welcome": &pb.ServerMessage{Message: &pb.ServerMessage_Welcome{
		Welcome: &pb.Welcome{ProtocolVersion: 1, Tick: 12_960_000},
	}},
	"server.view_snapshot": &pb.ServerMessage{Message: &pb.ServerMessage_ViewSnapshot{
		ViewSnapshot: &pb.ViewSnapshot{Sequence: 7, Tick: 300},
	}},
	"server.view_delta": &pb.ServerMessage{Message: &pb.ServerMessage_ViewDelta{
		ViewDelta: &pb.ViewDelta{Sequence: 8, Tick: 301},
	}},
	"server.command_result": &pb.ServerMessage{Message: &pb.ServerMessage_CommandResult{
		CommandResult: &pb.CommandResult{
			ClientCommandId: commandID,
			Code:            pb.CommandResultCode_COMMAND_RESULT_CODE_INVALID_TARGET,
		},
	}},
	"server.notice": &pb.ServerMessage{Message: &pb.ServerMessage_Notice{
		Notice: &pb.Notice{Code: pb.NoticeCode_NOTICE_CODE_UNSUPPORTED_PROTOCOL_VERSION},
	}},
	"server.game_over": &pb.ServerMessage{Message: &pb.ServerMessage_GameOver{
		GameOver: &pb.GameOver{
			Route: pb.EliminationRoute_ELIMINATION_ROUTE_ECONOMIC, Tick: 432_000, MatchOver: true, Won: true, Winner: "france", TimeUp: true,
		},
	}},
	"server.pong": &pb.ServerMessage{Message: &pb.ServerMessage_Pong{
		Pong: &pb.Pong{Nonce: math.MaxUint32, Tick: 302},
	}},
}

func TestEveryEnvelopeCaseIsCovered(t *testing.T) {
	var want []string
	for prefix, envelope := range map[string]proto.Message{
		"client.": &pb.ClientMessage{},
		"server.": &pb.ServerMessage{},
	} {
		fields := envelope.ProtoReflect().Descriptor().Oneofs().ByName("message").Fields()
		for i := range fields.Len() {
			want = append(want, prefix+string(fields.Get(i).Name()))
		}
	}
	slices.Sort(want)

	if got := slices.Sorted(maps.Keys(messages)); !slices.Equal(got, want) {
		t.Fatalf("messages = %q, want %q", got, want)
	}
}

func TestGoFixtureIsCurrent(t *testing.T) {
	encoded := make(map[string][]byte, len(messages))
	for name, message := range messages {
		data, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
		if err != nil {
			t.Fatalf("marshal %s: %v", name, err)
		}
		encoded[name] = data
	}
	want, err := json.MarshalIndent(encoded, "", "  ") // Sorts the names and writes bytes as base64.
	if err != nil {
		t.Fatal(err)
	}
	want = append(want, '\n')

	if *update {
		if err := os.WriteFile(goFixture, want, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(goFixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s is stale, rerun with -update\ngot:\n%s\nwant:\n%s", goFixture, got, want)
	}
}

func TestDecodesTypeScriptMessages(t *testing.T) {
	data, err := os.ReadFile(typescriptFixture)
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string][]byte
	if err := json.Unmarshal(data, &encoded); err != nil {
		t.Fatal(err)
	}
	if got, want := slices.Sorted(maps.Keys(encoded)), slices.Sorted(maps.Keys(messages)); !slices.Equal(got, want) {
		t.Fatalf("fixture has %q, want %q", got, want)
	}

	for name, want := range messages {
		t.Run(name, func(t *testing.T) {
			got := want.ProtoReflect().New().Interface()
			if err := proto.Unmarshal(encoded[name], got); err != nil {
				t.Fatal(err)
			}
			if !proto.Equal(got, want) {
				t.Fatalf("decoded %v, want %v", got, want)
			}
		})
	}
}

// Naming a hidden target differently from a missing one would tell a player that it exists.
func TestOnlyOneResultCodeConcernsTheTarget(t *testing.T) {
	want := []protoreflect.Name{
		"COMMAND_RESULT_CODE_UNSPECIFIED",
		"COMMAND_RESULT_CODE_ACCEPTED",
		"COMMAND_RESULT_CODE_MALFORMED",
		"COMMAND_RESULT_CODE_RATE_LIMITED",
		"COMMAND_RESULT_CODE_INVALID_TARGET",
		"COMMAND_RESULT_CODE_NOT_ABLE",
	}
	values := pb.CommandResultCode(0).Descriptor().Values()
	var got []protoreflect.Name
	for i := range values.Len() {
		got = append(got, values.Get(i).Name())
	}
	if !slices.Equal(got, want) {
		t.Fatalf("result codes = %q, want %q; check that a new code reveals nothing hidden", got, want)
	}
}
