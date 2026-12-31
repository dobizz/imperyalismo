package mcpserver

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// Path is where agents connect. httpapi lets requests to it in without an Origin, because agents are no browsers.
const Path = "/mcp"

// metadataPath is where RFC 9728 puts the description of a resource with that path.
const metadataPath = "/.well-known/oauth-protected-resource" + Path

// DefaultClient is the name at the login service that all agents share which cannot say themselves who they are. cmd/identity
// makes it.
const DefaultClient = "imperyalismo-agent"

// The scopes that a player can give an agent. See "Tools" in docs/design/mcp-server.md.
const (
	ScopeRead      = "game:read"
	ScopeEconomy   = "game:economy"
	ScopeMilitary  = "game:military"
	ScopeDiplomacy = "game:diplomacy"
	ScopeChat      = "game:chat"
)

// Scopes returns all scopes.
func Scopes() []string {
	return []string{ScopeRead, ScopeEconomy, ScopeMilitary, ScopeDiplomacy, ScopeChat}
}

// Players finds accounts. *store.Store is one.
type Players interface {
	// UserOf returns the account of an identity, or store.ErrNotFound. It must never create one.
	UserOf(ctx context.Context, identity store.Identity) (store.User, error)
}

// Grants knows what players allow agents in their matches. *store.Store is one.
type Grants interface {
	// AgentSeat returns the seat for which the agent with this client ID may act in a match now, or store.ErrNotFound. The match
	// is whatever the agent sent.
	AgentSeat(ctx context.Context, user store.UserID, match, client string) (store.AgentSeat, error)
	// AgentPlaces lists the matches for which AgentSeat would return a seat.
	AgentPlaces(ctx context.Context, user store.UserID, client string) ([]store.AgentPlace, error)
}

// Config is what a Server needs. All fields but Now must be set.
type Config struct {
	// URL is the address of the endpoint as agents know it, such as "https://play.example/mcp". Tokens must name exactly
	// this address as their audience.
	URL string
	// Issuer is the login service, exactly as it names itself in its tokens.
	Issuer string
	// PublicURL is the address of the game in the browser, the only page that may send requests here.
	PublicURL string
	Players   Players
	// Grants is asked on every call of a tool that is about a match.
	Grants Grants
	// Views is where the tools about a match get all that they say of it.
	Views Views
	// Orders is where the tools that act give their orders.
	Orders Orders
	// Chats is where get_messages gets what players write.
	Chats Chats
	// Budgets says how often agents may call.
	Budgets Budgets
	// Log gets what agents do in matches, for their players.
	Log     Log
	Metrics Metrics
	// Catalogue is the public data of the game as JSON, the same that the website gives to browsers.
	Catalogue []byte
	// HasAccess reports whether the player has paid for agent access at the given time. It is asked on every call.
	HasAccess func(ctx context.Context, user store.UserID, now time.Time) (bool, error)
	Logger    *slog.Logger
	// Now is the clock. Nil is that of the system.
	Now func() time.Time
}

// Server answers agents.
type Server struct {
	cfg      Config
	tokens   *tokens
	calls    *calls
	protocol http.Handler
	mcp      *mcp.Server
	rules    *rules
	// cursorKey signs the cursors of this server. They end with it.
	cursorKey []byte
	// scopes has the scopes that each tool needs, with spaces between them.
	scopes map[string]string
	tools  map[string]*mcp.Tool
	// metadataURL is where a client without a token learns where to get one.
	metadataURL string
	bodyTime    time.Duration
	callTime    time.Duration
}

// New returns a Server, or an error if the settings do not fit together. It does not contact the issuer yet.
func New(cfg Config) (*Server, error) {
	if err := CheckAddresses(cfg.URL, cfg.Issuer); err != nil {
		return nil, err
	}
	if cfg.PublicURL == "" || cfg.Players == nil || cfg.Grants == nil || cfg.Views == nil || cfg.Orders == nil || cfg.Chats == nil || cfg.Budgets == nil || cfg.Log == nil || cfg.Metrics == nil || cfg.HasAccess == nil || cfg.Logger == nil {
		return nil, errors.New("a setting of the MCP server is missing")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	rules, err := readRules(cfg.Catalogue)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:         cfg,
		rules:       rules,
		cursorKey:   []byte(rand.Text()),
		tokens:      newTokens(cfg.Issuer, cfg.URL, cfg.Now),
		calls:       &calls{running: map[string]int{}},
		scopes:      map[string]string{},
		tools:       map[string]*mcp.Tool{},
		metadataURL: strings.TrimSuffix(cfg.URL, Path) + metadataPath,
		bodyTime:    bodyTime,
		callTime:    callTime,
	}
	s.mcp = s.newProtocol()
	s.protocol = mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s.mcp }, &mcp.StreamableHTTPOptions{
		// The current protocol has no sessions, and each call is checked for itself.
		Stateless:    true,
		JSONResponse: true,
		// It refuses every public host name behind a proxy on the same computer. The Origin and the token protect us.
		DisableLocalhostProtection:   true,
		MaxRequestBodyBytes:          maxBody,
		PropagateRequestCancellation: true,
	})
	return s, nil
}

// CheckAddresses returns an error unless agents can use the address of the endpoint together with that of the login service.
func CheckAddresses(endpoint, issuer string) error {
	at, err := checkAddress(endpoint)
	if err != nil {
		return fmt.Errorf("MCP_URL %q: %w", endpoint, err)
	}
	if at.Path != Path || at.String() != endpoint || at.Host != strings.ToLower(at.Host) {
		return fmt.Errorf("MCP_URL %q: want an address such as https://play.example%s", endpoint, Path)
	}
	login, err := checkAddress(issuer)
	if err != nil {
		return fmt.Errorf("OIDC_ISSUER %q: %w", issuer, err)
	}
	if isLocal(login) && !isLocal(at) {
		return fmt.Errorf("OIDC_ISSUER %q is on this computer, where agents of MCP_URL %q cannot sign in", issuer, endpoint)
	}
	return nil
}

func checkAddress(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, errors.New("not an address")
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.Contains(address, "#") {
		return nil, errors.New("want a host and a path, and nothing else")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isLocal(u)) {
		return nil, errors.New("want https, or http on this computer")
	}
	return u, nil
}

func isLocal(u *url.URL) bool {
	return u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
}

// Register adds the endpoint and its description.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET "+metadataPath, s.metadata)
	// GET is not part of the protocol, but some clients begin with it to find out where to sign in.
	mux.HandleFunc("GET "+Path, s.serve)
	mux.HandleFunc("POST "+Path, s.serve)
}

// metadata says where to get a token, see RFC 9728. It is public and the same for everybody.
func (s *Server) metadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, oauthex.ProtectedResourceMetadata{
		Resource:             s.cfg.URL,
		AuthorizationServers: []string{s.cfg.Issuer},
		// Only what every call needs. A tool that needs more says so when it is called.
		ScopesSupported:        []string{ScopeRead},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Imperyalismo",
	})
}
