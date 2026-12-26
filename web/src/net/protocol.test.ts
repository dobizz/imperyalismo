// The Go half, and how to update the fixtures, is in server/internal/prototest/interop_test.go.
import { create, fromBinary, type MessageInitShape, toBinary } from "@bufbuild/protobuf";
import { base64Decode, base64Encode } from "@bufbuild/protobuf/wire";
import { expect, test } from "vitest";
import goFixture from "../../../server/internal/prototest/testdata/go.json";
import { ClientMessageSchema } from "./gen/imperyalismo/v1/client_pb";
import {
  AwayEvent,
  AwayImportance,
  AwayReason,
  AwayRuleKind,
  ChatResultCode,
  CommandResultCode,
  EliminationRoute,
  NoticeCode,
  PreviewResultCode,
  RuleAnswer,
  RuleOutcome,
  ServerMessageSchema,
  SpyMission,
  SpyOutcome,
  WorkerLevel,
} from "./gen/imperyalismo/v1/server_pb";

const commandId = "0b9f6a52-6f0c-4d0e-9a55-3f1f2f7f3c11";
const maxUint32 = 0xffff_ffff;

type ClientInit = MessageInitShape<typeof ClientMessageSchema>["message"];
type ServerInit = MessageInitShape<typeof ServerMessageSchema>["message"];

// These must match the messages in the Go test.
const clientMessages: Record<string, ClientInit> = {
  "client.command": { case: "command", value: { clientCommandId: commandId } },
  "client.hello": { case: "hello", value: { protocolVersion: 1 } },
  "client.mute_nation": {
    case: "muteNation",
    value: { nonce: 10, nation: "ming_china", muted: true },
  },
  "client.ping": { case: "ping", value: { nonce: maxUint32 } },
  "client.preview_orders": {
    case: "previewOrders",
    value: {
      nonce: 11,
      position: 0,
      draft: {
        on: true,
        kind: {
          case: "answerCalls",
          value: { answer: RuleAnswer.ACCEPT, relation: -200, attacked: true },
        },
      },
      reserves: [{ amount: 5_000n }, { good: "grain" }],
    },
  },
  "client.send_chat": {
    case: "sendChat",
    value: { nonce: 9, recipient: "ming_china", body: "<b>明</b> 🏰" },
  },
  "client.set_viewport": {
    case: "setViewport",
    value: { westColumn: 350, northRow: 0, columns: 40, rows: 25 },
  },
};
const serverMessages: Record<string, ServerInit> = {
  "server.away_report": {
    case: "awayReport",
    value: {
      lastVisitTick: 300,
      fromTick: 300,
      toTick: 18_600,
      again: true,
      others: 2,
      lines: [
        {
          event: AwayEvent.RULE_FAILED,
          importance: AwayImportance.IMPORTANT,
          subjects: [
            { province: "kent", thing: "grain", hex: 71_640, times: 3, amount: 9_000_000_000n },
          ],
          subjectCount: 1,
          times: 3,
          firstTick: 301,
          lastTick: 18_600,
          going: true,
          lastedTicks: 9_000,
          rule: 4,
          ruleKind: AwayRuleKind.BUY,
          outcome: RuleOutcome.RESERVE,
        },
        {
          event: AwayEvent.VASSAL_LOST,
          reason: AwayReason.BROKE_AWAY,
          subjects: [{ nation: "ming_china", enemy: "france" }],
        },
        {
          mission: SpyMission.SCOUT,
          spyOutcome: SpyOutcome.SUCCESS,
          level: WorkerLevel.MASTER,
        },
      ],
      rest: [{ event: AwayEvent.RULE_ACTED, times: 14 }],
    },
  },
  "server.chat_history": {
    case: "chatHistory",
    value: {
      messages: [{ sender: "france", body: "to everyone", sentAt: 1_798_000_000n }],
      muted: ["ming_china"],
    },
  },
  "server.chat_message": {
    case: "chatMessage",
    value: {
      sender: "france",
      recipient: "ming_china",
      body: "明 🏰",
      sentAt: 5_000_000_000n,
    },
  },
  "server.chat_result": {
    case: "chatResult",
    value: { nonce: 9, code: ChatResultCode.RATE_LIMITED },
  },
  "server.command_result": {
    case: "commandResult",
    value: { clientCommandId: commandId, code: CommandResultCode.INVALID_TARGET },
  },
  "server.game_over": {
    case: "gameOver",
    value: {
      route: EliminationRoute.ECONOMIC,
      tick: 432_000,
      matchOver: true,
      won: true,
      winner: "france",
      timeUp: true,
    },
  },
  "server.notice": {
    case: "notice",
    value: { code: NoticeCode.UNSUPPORTED_PROTOCOL_VERSION },
  },
  "server.orders_preview": {
    case: "ordersPreview",
    value: {
      nonce: 11,
      code: PreviewResultCode.DONE,
      tick: 299,
      rules: [
        {
          rule: 4,
          on: true,
          outcome: RuleOutcome.DONE,
          effects: [
            { effect: { case: "takenBack", value: {} } },
            {
              effect: {
                case: "offer",
                value: { buy: true, good: "grain", quantity: 120_000n, price: 5_000n },
              },
            },
          ],
          costs: [{ amount: 600_000n }],
        },
        { draft: true },
      ],
    },
  },
  "server.pong": { case: "pong", value: { nonce: maxUint32, tick: 302 } },
  "server.view_delta": { case: "viewDelta", value: { sequence: 8, tick: 301 } },
  "server.view_snapshot": { case: "viewSnapshot", value: { sequence: 7, tick: 300 } },
  "server.welcome": { case: "welcome", value: { protocolVersion: 1, tick: 12_960_000 } },
};

const fromGo: Record<string, string> = goFixture;

function decodeGo(name: string): Uint8Array {
  const encoded = fromGo[name];
  if (encoded === undefined) throw new Error(`go.json has no ${name}`);
  return base64Decode(encoded);
}

test("covers every message Go encoded", () => {
  const names = [...Object.keys(clientMessages), ...Object.keys(serverMessages)];
  expect(names.sort()).toEqual(Object.keys(fromGo).sort());
});

test.each(Object.entries(clientMessages))("decodes %s from Go", (name, message) => {
  expect(fromBinary(ClientMessageSchema, decodeGo(name))).toEqual(
    create(ClientMessageSchema, { message }),
  );
});

test.each(Object.entries(serverMessages))("decodes %s from Go", (name, message) => {
  expect(fromBinary(ServerMessageSchema, decodeGo(name))).toEqual(
    create(ServerMessageSchema, { message }),
  );
});

test("the fixture that Go decodes is current", async () => {
  const encoded: Record<string, string> = {};
  for (const [name, message] of Object.entries(clientMessages)) {
    encoded[name] = base64Encode(
      toBinary(ClientMessageSchema, create(ClientMessageSchema, { message })),
    );
  }
  for (const [name, message] of Object.entries(serverMessages)) {
    encoded[name] = base64Encode(
      toBinary(ServerMessageSchema, create(ServerMessageSchema, { message })),
    );
  }
  await expect(`${JSON.stringify(encoded, null, 2)}\n`).toMatchFileSnapshot(
    "../../../server/internal/prototest/testdata/typescript.json",
  );
});
