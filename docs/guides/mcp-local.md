# Agents on your own computer

The game has no public service yet, and agent access is not on sale. With a game on your own computer you can try everything that the [guide for players](mcp.md) says. That guide is also in the game, at `/agents/guide`, and says nothing of what is here.

## Set up the game

1. Get the code, and install what the [quick start](../../README.md#quick-start) names.
2. Copy the file `.env.example` to `.env`. In `.env`, remove the `#` in front of `MCP_URL`. If you have an older `.env` without that line, add `MCP_URL=http://localhost:8080/mcp`.
3. Do the [quick start](../../README.md#quick-start). If your game is older than this guide, also run `make identity` once while the containers are running.
4. Open <http://localhost:5173>, choose any of the buttons to sign in, and sign in as `alice` with the password `password`. Choose a name.
5. Open **Account** and press **Download my data**. In the file, copy the `id` under `account`.
6. Give yourself agent access for 30 days, with that ID in place of `USER_ID`. Use a second terminal, because `make dev` keeps the first one busy:

   ```sh
   cd server && go run ./cmd/admin grant USER_ID mcp_access 30
   ```

Then go on with [connecting your agent](mcp.md#connect-your-agent). The commands there have the address of a game on your own computer.

## When something does not work

The [guide for players](mcp.md#when-something-does-not-work) has what can go wrong. On your own computer you can do more about it:

| What you see | What to do |
| --- | --- |
| “Invalid scopes” | Run `make identity` |
| 404, or the page says that agent access is switched off | Set `MCP_URL` as in [step 2](#set-up-the-game) and start the game again |
| 403 `agent_access_required` | Repeat [step 6](#set-up-the-game) |

## For the curious

How it works inside is in the [design of the MCP server](../design/mcp-server.md). Whoever runs a server of the game finds the settings in the [runbook for agent access](../runbooks/agents.md).
