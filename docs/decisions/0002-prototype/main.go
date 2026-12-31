// Command prototype is the smallest MCP endpoint that needs a login. It belongs to decision 0002, is thrown away
// afterwards and is not part of the game server. Start it with run.py, which also starts a Keycloak.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/modelcontextprotocol/go-sdk/oauthex"
)

const scope = "game:read"

func main() {
	if err := run(context.Background(), os.Getenv("ISSUER"), os.Getenv("RESOURCE")); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, issuer, resource string) error {
	address, err := url.Parse(resource)
	if err != nil {
		return fmt.Errorf("read RESOURCE: %w", err)
	}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err != nil {
		return fmt.Errorf("read issuer settings: %w", err)
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "imperyalismo-prototype", Version: "0.0.1"}, nil)
	mcp.AddTool(server, &mcp.Tool{
		Name:        "whoami",
		Description: "Says which player and which agent the token belongs to.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, whoami)
	stream := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})

	const metadataPath = "/.well-known/oauth-protected-resource"
	guard := auth.RequireBearerToken(verifier(provider, resource), &auth.RequireBearerTokenOptions{
		ResourceMetadataURL: address.Scheme + "://" + address.Host + metadataPath + address.Path,
		Scopes:              []string{scope},
	})
	mux := http.NewServeMux()
	mux.Handle(address.Path, guard(stream))
	mux.Handle(metadataPath+address.Path, auth.ProtectedResourceMetadataHandler(&oauthex.ProtectedResourceMetadata{
		Resource:               resource,
		AuthorizationServers:   []string{issuer},
		ScopesSupported:        []string{scope},
		BearerMethodsSupported: []string{"header"},
		ResourceName:           "Imperyalismo (prototype)",
	}))
	listener := &http.Server{Addr: address.Host, Handler: logged(mux), ReadHeaderTimeout: 5 * time.Second}
	return listener.ListenAndServe()
}

// verifier accepts only access tokens that the issuer made for this resource.
func verifier(provider *oidc.Provider, resource string) auth.TokenVerifier {
	// Checks the signature, the issuer, the expiry, and that the audience contains the resource.
	tokens := provider.Verifier(&oidc.Config{ClientID: resource})
	return func(ctx context.Context, raw string, _ *http.Request) (*auth.TokenInfo, error) {
		token, err := tokens.Verify(ctx, raw)
		if err != nil {
			log.Printf("refused: %v", err) // The caller learns only that the token is not valid.
			return nil, auth.ErrInvalidToken
		}
		var claims struct {
			Type   string `json:"typ"`
			Client string `json:"azp"`
			Scope  string `json:"scope"`
		}
		if err := token.Claims(&claims); err != nil || claims.Type != "Bearer" {
			log.Printf("refused: not an access token, but %q", claims.Type)
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{
			Scopes:     strings.Fields(claims.Scope),
			Expiration: token.Expiry,
			UserID:     token.Subject,
			Extra:      map[string]any{"client": claims.Client},
		}, nil
	}
}

type nothing struct{}

type identity struct {
	Subject string   `json:"subject"`
	Client  string   `json:"client"`
	Scopes  []string `json:"scopes"`
}

func whoami(_ context.Context, req *mcp.CallToolRequest, _ nothing) (*mcp.CallToolResult, identity, error) {
	info := req.Extra.TokenInfo
	client, _ := info.Extra["client"].(string)
	return nil, identity{Subject: info.UserID, Client: client, Scopes: info.Scopes}, nil
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// Unwrap lets the SDK flush through the recorder. Without it an answer that is a stream never leaves the server.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answer := &recorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(answer, r)
		log.Printf("%s %s token=%t revision=%q method=%q -> %d %s", r.Method, r.URL.Path, r.Header.Get("Authorization") != "",
			r.Header.Get("Mcp-Protocol-Version"), r.Header.Get("Mcp-Method"), answer.status, answer.Header().Get("WWW-Authenticate"))
	})
}
