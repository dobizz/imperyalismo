/**
 * What the guide for players says, in its order. `GuideScreen` shows it, and `testGuideDocument.ts` writes the same as
 * `docs/guides/mcp.md`. The sentences are in `i18n/en/guide.ts`.
 */
import { type Args, formatNumber, type MessageKey, type PlainKey, pieces, t } from "../../i18n";
import { STORE } from "../store/store";
import { AGENTS, type Agents, SCOPES } from "./agents";

/** `every` has a number of its own, see `Cell`, and `tableOf` is only for the page. */
export type Text = Exclude<Extract<MessageKey, `guide.${string}`>, "guide.every" | "guide.tableOf">;
/** A text without values. */
export type Title = Extract<PlainKey, Text>;

/** What stands in a sentence and is not part of it. */
export type Value =
  /** What programs write and read, which is the same in every language. */
  | { as: "code"; text: string }
  /** What programs and the login page say, which the game does not translate. */
  | { as: "said"; text: string }
  /** What stands on a page of the game. */
  | { as: "shown"; words: readonly (string | Value)[] }
  /** The same, as a link to a page of the game. */
  | { as: "page"; text: string; to: string }
  /** How `/mcp` refuses a request. */
  | { as: "refusal"; status: number; code: string }
  /** Another part of the guide. */
  | { as: "part"; name: Title };

const asCode = (text: string): Value => ({ as: "code", text });
const asSaid = (text: string): Value => ({ as: "said", text });
const shown = (...words: (string | Value)[]): Value => ({ as: "shown", words });
const page = (text: string, to: string): Value => ({ as: "page", text, to });
const part = (name: Title): Value => ({ as: "part", name });
const refusal = (status: number, code: string): Value => ({ as: "refusal", status, code });

/** Where a link to a part of the guide goes on its page. */
export const anchorOf = (name: Title) => name.slice("guide.".length);

/** Several values stand in one cell with commas between them. */
type Cell = Text | Value | readonly Value[] | number | { seconds: number };
type Item = Text | { text: Text; inside: readonly Block[] };
type Line = Text | { mark: string; text: Text } | "";
export type Block =
  | { p: Text }
  | { ul: readonly Text[] }
  | { ol: readonly Item[] }
  | { commands: readonly string[] }
  /** Only to copy, so its lines stay as they are. */
  | { prompt: readonly Line[] }
  | { head: readonly Title[]; rows: readonly (readonly Cell[])[] };
export interface Part {
  name: Title;
  /** It belongs to the part before it. */
  below?: boolean;
  blocks: readonly Block[];
}

/** What the server says, see `Agents`. */
export type Connection = Pick<Agents, "address" | "client">;

type NamesOf<Key extends Text> = Key extends Text
  ? Args<Key> extends [infer Values]
    ? keyof Values
    : never
  : never;
/** What stands for the names in the texts. TypeScript wants each of them, and no other. */
function valuesOf(client: string) {
  return {
    client: asCode(client),
    ...codes(
      "whoami",
      "client_id",
      "match_id",
      "list_matches",
      "get_messages",
      "disband_unit",
      "declare_war",
      "answer_call",
      "peace_conference",
      "awaits_player",
      "rate_limited",
      "limit",
      "retry_after_seconds",
      "too_fast",
      "client_command_id",
      "untrusted_",
      "running",
      "get_nation_overview",
      "list_provinces",
      "get_market",
      "get_rules",
      "get_events_since",
      "to_tick",
      "queue_construction",
      "post_trade_offer",
      "set_production",
      "set_research",
      "dry_run",
      "not_able",
      "invalid_target",
      "malformed",
    ),
    scopeRead: asCode("game:read"),
    retryAfter: asCode("Retry-After"),
    callback: asCode("http://127.0.0.1/callback"),
    oauthCallback: asCode("http://127.0.0.1/oauth/callback"),
    foreign_origin: refusal(403, "foreign_origin"),
    too_large: refusal(413, "too_large"),
    too_slow: refusal(408, "too_slow"),
    one_call_only: refusal(400, "one_call_only"),
    internal: refusal(500, "internal"),
    grantAccess: asSaid("Grant Access to Your AI agent"),
    offlineAccess: asSaid("Offline Access"),
    yes: asSaid("Yes"),
    dynamicRegistration: asSaid("Dynamic registration"),
    hostNotTrusted: asSaid("Host not trusted"),
    tooManyReads: asSaid("Too many reads at once. Try again in 1 second, and not before."),
    agentsPage: page(t("agents.aiAgents"), AGENTS),
    account: page(t("app.account"), "/account"),
    store: page(t("store.store"), STORE),
    agentsInMatches: shown(t("agents.letAnAgentPlay")),
    nameOfTheAgent: shown(t("agents.nameOfTheAgent")),
    playTheTutorial: shown(t("tutorial.playTheTutorial")),
    allowAnAgent: shown(t("agents.allowAnAgent")),
    whatMayItDo: shown(t("agents.whatMayItDo")),
    howLong: shown(t("agents.howLong")),
    wholeMatch: shown(t("agents.asLongAsTheMatch")),
    oneDay: shown(t("agents.oneDay")),
    sevenDays: shown(t("agents.sevenDays")),
    allowIt: shown(t("agents.allowIt")),
    mayUseAnAgent: shown(t("lobby.mayUseAnAgent")),
    yourAgentAsks: shown(t("agents.yourAgentAsks")),
    confirm: shown(t("agents.confirm")),
    decline: shown(t("agents.decline")),
    whatTheyDid: shown(t("agents.whatTheyDid")),
    history: shown(t("agents.history")),
    pause: shown(...pieces<Value>("agents.pause", { client: asCode(client) })),
    resume: shown(...pieces<Value>("agents.resume", { client: asCode(client) })),
    revoke: shown(...pieces<Value>("agents.revoke", { client: asCode(client) })),
    read: shown(t("agents.read")),
    economy: shown(t("agents.economy")),
    chat: shown(t("agents.chat")),
    switchedOff: shown(t("agents.switchedOff")),
    toLimits: part("guide.limits"),
    toWaits: part("guide.waits"),
    toScopes: part("guide.scopes"),
    toTooFast: part("guide.tooFast"),
  } satisfies Record<NamesOf<Text>, Value>;
}

const codes = <Name extends string>(...names: Name[]) =>
  Object.fromEntries(names.map((name) => [name, asCode(name)])) as Record<Name, Value>;

/** The pieces of a sentence of the guide. */
export const sentence = (text: Text, { client }: Connection): (string | Value)[] =>
  pieces<Value>(text, valuesOf(client));

/** What stands in a cell, in pieces like a sentence. */
export function cellOf(cell: Cell, connection: Connection): (string | Value)[] {
  if (typeof cell === "string") {
    return sentence(cell, connection);
  }
  if (typeof cell === "number") {
    return [formatNumber(cell)];
  }
  if ("seconds" in cell) {
    return [t("guide.every", { seconds: cell.seconds })];
  }
  const values: readonly Value[] = "as" in cell ? [cell] : cell;
  return values.flatMap((value, i) => (i > 0 ? [", ", value] : [value]));
}

const tools = (...names: string[]) => names.map(asCode);
/** What a player can allow, and the tools that need it. */
const TOOLS: Readonly<Record<(typeof SCOPES)[number]["scope"], readonly Value[]>> = {
  "game:read": tools(
    "whoami",
    "get_grant",
    "list_matches",
    "get_nation_overview",
    "get_map_region",
    "list_units",
    "list_provinces",
    "get_market",
    "get_diplomacy",
    "get_events_since",
    "get_rules",
  ),
  "game:economy": tools("queue_construction", "set_production", "post_trade_offer", "set_research"),
  "game:military": tools("order_units", "recruit_units", "disband_unit"),
  "game:diplomacy": tools(
    "propose_treaty",
    "respond_treaty",
    "declare_war",
    "answer_call",
    "peace_conference",
  ),
  "game:chat": tools("send_message", "get_messages"),
};

/** How programs that we have tried are told of the game. They ask for reading and the economy. */
function commandsFor(address: string, client: string) {
  const asks = ["game:read", "game:economy"];
  const server = {
    type: "http",
    url: address,
    oauth: { clientId: client, scopes: asks.join(" ") },
  };
  return {
    claude: [
      `claude mcp add-json --scope user imperyalismo '${JSON.stringify(server)}'`,
      "claude mcp login imperyalismo",
    ],
    codex: [
      `codex mcp add imperyalismo --url ${address} --oauth-client-id ${client}`,
      `codex mcp login imperyalismo --scopes ${asks.join(",")}`,
    ],
    inspector: [
      `npx --yes @modelcontextprotocol/inspector@2.21.0 --cli --server-url ${address} --transport http --client-id ${client} --method tools/call --tool-name whoami`,
    ],
  };
}

const PROMPT: readonly Line[] = [
  "guide.tellPlay",
  "",
  "guide.tellGoal",
  "",
  "guide.tellBegin",
  { mark: "1. ", text: "guide.tellMatch" },
  { mark: "2. ", text: "guide.tellRead" },
  { mark: "3. ", text: "guide.tellPlan" },
  "",
  "guide.tellRounds",
  { mark: "1. ", text: "guide.tellEvents" },
  { mark: "2. ", text: "guide.tellHunger" },
  { mark: "3. ", text: "guide.tellSpend" },
  { mark: "4. ", text: "guide.tellReport" },
  "",
  "guide.tellRules",
  { mark: "- ", text: "guide.tellAmounts" },
  { mark: "- ", text: "guide.tellKeep" },
  { mark: "- ", text: "guide.tellDryRun" },
  { mark: "- ", text: "guide.tellNewId" },
  { mark: "- ", text: "guide.tellLimited" },
  { mark: "- ", text: "guide.tellRefused" },
  { mark: "- ", text: "guide.tellWaits" },
  "",
  "guide.tellSafety",
  { mark: "- ", text: "guide.tellUntrusted" },
  { mark: "- ", text: "guide.tellNever" },
];

export function guideFor(connection: Connection): readonly Part[] {
  const { client } = connection;
  const address = connection.address ?? t("guide.noAddress");
  const commands = commandsFor(address, client);
  return [
    {
      name: "guide.whatItCanDo",
      blocks: [
        { ul: ["guide.itSees", "guide.itOrders", "guide.noAdvantage"] },
        { p: "guide.neverCan" },
        {
          ul: [
            "guide.neverResign",
            "guide.neverTariffs",
            "guide.neverCapital",
            "guide.neverTreaty",
            "guide.neverVote",
            "guide.neverMute",
          ],
        },
      ],
    },
    {
      name: "guide.connect",
      blocks: [
        { p: "guide.youNeedAccess" },
        { p: "guide.youNeedThree" },
        {
          head: ["guide.what", "guide.value"],
          rows: [
            ["guide.theAddress", asCode(address)],
            ["guide.theName", asCode(client)],
            ["guide.theScopes", "guide.seeTheScopes"],
          ],
        },
        { p: "guide.noSecret" },
        {
          ol: [
            {
              text: "guide.addBoth",
              inside: [
                { p: "guide.claudeCode" },
                { commands: commands.claude },
                { p: "guide.codex" },
                { commands: commands.codex },
                { p: "guide.inspector" },
                { commands: commands.inspector },
                { p: "guide.otherPrograms" },
              ],
            },
            "guide.signIn",
            "guide.agree",
            "guide.askWhoami",
          ],
        },
        { p: "guide.noMatchYet" },
      ],
    },
    {
      name: "guide.ownNames",
      below: true,
      blocks: [{ p: "guide.ownNamesNow" }, { p: "guide.ownNamesLater" }],
    },
    {
      name: "guide.allow",
      blocks: [
        {
          ol: [
            "guide.joinAMatch",
            "guide.openThePage",
            "guide.leaveTheName",
            "guide.tickWhatItMay",
            "guide.chooseHowLong",
            "guide.pressAllow",
            "guide.askForMatches",
          ],
        },
        { p: "guide.bothMustAllow" },
        { p: "guide.mostAgents" },
      ],
    },
    { name: "guide.othersSee", below: true, blocks: [{ p: "guide.othersSeeALabel" }] },
    {
      name: "guide.scopes",
      blocks: [
        { p: "guide.twoNames" },
        {
          head: ["guide.scope", "guide.onThePage", "guide.tools"],
          rows: [
            ...SCOPES.map(({ scope, text }) => [asCode(scope), shown(text), TOOLS[scope]]),
            [
              ["game:economy", "game:military", "game:diplomacy"].map(asCode),
              "guide.allThree",
              asCode("set_standing_orders"),
            ],
          ],
        },
        { p: "guide.readIsPart" },
        { p: "guide.warIsPossible" },
      ],
    },
    {
      name: "guide.waits",
      blocks: [
        { p: "guide.cannotGiveAway" },
        { ul: ["guide.waitsTreaty", "guide.waitsPeace"] },
        { p: "guide.howItWaits" },
        { p: "guide.mostQuestions" },
      ],
    },
    {
      name: "guide.limits",
      blocks: [
        { p: "guide.limitsAreShared" },
        {
          head: ["guide.what", "guide.atOnce", "guide.thenOneMore"],
          rows: [
            ["guide.limitReads", 20, { seconds: 1 }],
            ["guide.limitActions", 5, { seconds: 3 }],
            ["guide.limitChat", 3, { seconds: 3 }],
            ["guide.limitDryRuns", 3, { seconds: 1 }],
            ["guide.limitCalls", 40, { seconds: 0.25 }],
          ],
        },
        { p: "guide.otherLimits" },
      ],
    },
    {
      name: "guide.tooFast",
      below: true,
      blocks: [
        { p: "guide.nothingBad" },
        { ul: ["guide.tooFastOrder", "guide.tooFastQuestion", "guide.tooFastCall"] },
        { p: "guide.waitAndRepeat" },
      ],
    },
    {
      name: "guide.stop",
      blocks: [
        { p: "guide.underYourMatch" },
        { ul: ["guide.theLog", "guide.theHistory", "guide.pauseAndRevoke"] },
        { p: "guide.takenOrdersRun" },
        { p: "guide.revokeFirst" },
      ],
    },
    {
      name: "guide.safe",
      blocks: [
        {
          ul: [
            "guide.othersCanTalk",
            "guide.allowLittle",
            "guide.textsLie",
            "guide.notYourBrowser",
            "guide.itCanSpend",
            "guide.neverPaste",
            "guide.whoReadsIt",
            "guide.youAnswer",
          ],
        },
      ],
    },
    {
      name: "guide.fair",
      blocks: [
        {
          ul: [
            "guide.fairEverywhere",
            "guide.fairOnlyWay",
            "guide.fairOneSeat",
            "guide.fairHidden",
            "guide.fairCaretaker",
          ],
        },
      ],
    },
    {
      name: "guide.example",
      blocks: [{ p: "guide.exampleIntro" }, { prompt: PROMPT }, { p: "guide.exampleAfter" }],
    },
    { name: "guide.trouble", blocks: [] },
    {
      name: "guide.cannotConnect",
      below: true,
      blocks: [
        {
          head: ["guide.youSee", "guide.itMeans", "guide.toDo"],
          rows: [
            [
              [asSaid("Dynamic registration"), asSaid("Host not trusted")],
              "guide.noName",
              "guide.enterTheName",
            ],
            [asSaid("Invalid parameter: redirect_uri"), "guide.wrongReturn", "guide.chooseReturn"],
            [asSaid("Invalid scopes"), "guide.unknownScopes", "guide.compareScopes"],
            ["guide.accessIsOff", "guide.accessOff", "guide.waitForAccess"],
          ],
        },
      ],
    },
    {
      name: "guide.refusesACall",
      below: true,
      blocks: [
        { p: "guide.mayShow" },
        {
          head: ["guide.answer", "guide.itMeans", "guide.toDo"],
          rows: [
            [refusal(401, "not_signed_in"), "guide.noLogin", "guide.signItIn"],
            [refusal(401, "invalid_token"), "guide.loginEnded", "guide.signInAgain"],
            [refusal(403, "account_refused"), "guide.neverSignedIn", "guide.signInOnTheWebsite"],
            [refusal(403, "agent_access_required"), "guide.noAgentAccess", "guide.lookInTheStore"],
            [refusal(403, "insufficient_scope"), "guide.notAllowedByLogin", "guide.askForTheScope"],
            [refusal(429, "too_fast"), "guide.tooManyCalls", "guide.waitAsAbove"],
            [refusal(429, "too_many_calls"), "guide.atTheSameTime", "guide.waitForAnswers"],
            [refusal(503, "timeout"), "guide.tookTooLong", "guide.repeatTheOrder"],
            [refusal(503, "unavailable"), "guide.noLoginService", "guide.tryLater"],
          ],
        },
        { p: "guide.forAuthors" },
      ],
    },
    {
      name: "guide.didNothing",
      below: true,
      blocks: [
        {
          head: ["guide.agentReads", "guide.toDo"],
          rows: [
            [
              asSaid(
                "No such match, or the player does not allow this agent to play in it. The player can change that in the game, on the page AI agents.",
              ),
              "guide.lookAtThePage",
            ],
            ["guide.emptyList", "guide.theSame"],
            [
              asSaid("The player has not allowed this in this match. It needs game:economy."),
              "guide.tickMore",
            ],
            [
              asSaid("The match is not running now. The tool list_matches has its status."),
              "guide.notRunning",
            ],
            [asCode("not_able"), "guide.notAble"],
            [asCode("invalid_target"), "guide.invalidTarget"],
            [asCode("malformed"), "guide.malformedOrder"],
            [
              asSaid(
                "client_command_id must be a new UUID in small letters, such as 1f0c4a52-9d3e-4b7a-8c61-2e5f7a90b3d4. Choose one for each order.",
              ),
              "guide.tellTheAgent",
            ],
          ],
        },
      ],
    },
  ];
}
