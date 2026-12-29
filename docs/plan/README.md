# Development plan

157 small tasks in 13 phases. Each task names its dependencies, files, work and check, so one agent can do it alone.

## Phases

| Phase | Name | Tasks | Done when |
| --- | --- | --- | --- |
| 0 | [Foundations](phase-00-foundations.md) | 8 | A change is linted, tested and built by CI, and Go and TypeScript share generated message types. |
| 1 | [Accounts and lobby](phase-01-accounts-and-lobby.md) | 15 | Two people sign in on two browsers, join one match, and each gets a different nation. |
| 2 | [Simulation core](phase-02-simulation-core.md) | 15 | A match runs, the process is killed, and it resumes with the same state hash as an uninterrupted run. |
| 3 | [Live map and fog of war](phase-03-live-map-and-fog-of-war.md) | 15 | Two browsers move units on one map, and the non-interference test passes. |
| 4 | [Economy](phase-04-economy.md) | 15 | A nation can grow, trade, overexpand and go bankrupt, and no goods appear from nowhere. |
| 5 | [Military](phase-05-military.md) | 13 | Two players fight a land and sea war, take a town by siege, and retreat works. |
| 6 | [Diplomacy, technology and espionage](phase-06-diplomacy-technology-and-espionage.md) | 15 | A player gains a minor nation and gunpowder without fighting. |
| 7 | [Offline play and victory](phase-07-offline-play-and-victory.md) | 12 | A 7-day match, run at high speed, finishes with ranked results while every player is offline. |
| 8 | [Bots](phase-08-bots.md) | 10 | A match with one person and 15 bots is playable, and levels rank in the right order. |
| 9 | [History, audio and visual content](phase-09-history-audio-and-visual-content.md) | 9 | All 24 nations are playable with sourced content, and nothing is missing a license. |
| 10 | [Hardening and launch](phase-10-hardening-and-launch.md) | 12 | A 16-player match survives a week of load, failures and attack tests. |
| 11 | [Monetization](phase-11-monetization.md) | 8 | A test purchase unlocks a nation pick, and a refund removes it. |
| 12 | [MCP server for player agents](phase-12-mcp-server-for-player-agents.md) | 10 | An agent plays a full match through MCP with no advantage over a person. |

Phase numbers show the main order, but **task dependencies decide what can start**. Anti-cheat is not a late phase: fog filtering and its key test are built in phase 3, and the resource ledger in phase 4.

```mermaid
flowchart LR
  P0[0 Foundations] --> P1[1 Accounts, lobby]
  P0 --> P2[2 Sim core]
  P1 --> P2
  P2 --> P3[3 Live map, fog]
  P3 --> P4[4 Economy]
  P4 --> P5[5 Military]
  P5 --> P6[6 Diplomacy, tech]
  P6 --> P7[7 Offline, victory]
  P7 --> P8[8 Bots]
  P6 --> P9[9 Content]
  P8 --> P10[10 Launch]
  P9 --> P10
  P10 -.->|after a stable launch| P11[11 Monetization]
  P10 -.-> P12[12 MCP]
```

## Milestones

| Milestone | After | You can |
| --- | --- | --- |
| Walking units | Phase 3 | Move units with a friend on the real map, with working fog |
| First playable | Phase 5 | Play a match with economy and war |
| Full game | Phase 8 | Play a complete match against people and bots |
| Public launch | Phase 10 | Open it to everyone |
| Paid features | Phases 11 and 12 | Sell premium and agent access |

## Start here

These tasks depend on nothing and can run in parallel: P0-01, P0-02, P0-04, P0-05, P0-06, P2-01, P2-02, P2-03.

## Handing a task to an agent

```text
Work on task P2-03 in docs/plan/phase-02-simulation-core.md.
Read AGENTS.md first, then the design documents the task needs.
Do only this task. Finish when its "Verify" line is covered by a test and `make check` passes.
Tick the task's box and report what you ran and its result.
```

- Give a task only when everything under "Depends on" is merged.
- Do not run two tasks at once if they list the same files.
- When a task proves too large, split it as P4-05a and P4-05b before starting.
- If a task and a design document disagree, stop and ask. Do not guess.

Which document to read:

| Topic | Document |
| --- | --- |
| Services, ticks, persistence, protocol, login | [architecture.md](../design/architecture.md) |
| Rules, formulas, offline play, victory, bots | [gameplay.md](../design/gameplay.md) |
| Nations, resources, events, placeholder assets | [world-and-history.md](../design/world-and-history.md) |
| Tables | [database.md](../design/database.md) |
| Fog and resource protection | [anti-cheat.md](../design/anti-cheat.md) |
| Payments | [monetization.md](../design/monetization.md) |
| Agent access | [mcp-server.md](../design/mcp-server.md) |

## Decisions

Decided by the owner:

| Question | Decision |
| --- | --- |
| Technology at the start | Nothing unlocks before its historical year. Every nation gets one exclusive head start of balanced value, such as gunpowder for Ming China |
| Paid agents | Allowed in every match |
| Infinite matches | Only the host needs premium |
| Repository | `github.com/dobizz/imperyalismo` |
| Payment provider | PayPal first, replaceable: [decision 0001](../decisions/0001-payment-provider.md) |
| Safavid Persia, which held little in 1500 | Starts with its conquests of the next ten years, marked `ahistorical` |
| Moving the capital | Allowed, at a cost: [the rules](../design/gameplay.md#moving-the-capital) |
| Borders in peacetime | They stop no army |
| Technologies that make units stronger | Only units made afterwards benefit. Existing units keep the strength they were made with |

Still open. The plan uses the default until you say otherwise.

| Question | Default | Decide before |
| --- | --- | --- |
| Can allies win together? | No, one winner | P7-08 |
| What code license should the repository have? | None yet, so all rights reserved | Going public |
| Is "Imperyalismo" free to use as a trademark? | Not checked | Public launch |
