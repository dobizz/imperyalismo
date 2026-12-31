// Package mcpserver exposes the paid Model Context Protocol interface for player agents.
//
// It serves /mcp and says where to sign in. Every call brings an access token, and nothing about an earlier call counts: the
// token, the account, what the player has paid for and the scope are checked each time.
// A tool that is about a match is added with addMatchTool, so it runs only if the player lets this agent play in that match now.
// The tools that read, in read.go, only turn the view of the player into JSON.
// The tools that act, in orders.go, turn their arguments into the commands that a browser sends, and hand them over. They
// decide nothing about the rules of the game.
// See docs/design/mcp-server.md.
//
// The package has no way to the state of a match, and does not know the payments. Its tools get what a player may see from
// sim/vision, and cmd/gameserver tells it who has agent access and takes the commands to the gateway.
// imports_test.go and .golangci.yml keep it so.
package mcpserver
