package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
)

// What a realm needs so that AI agents can sign in, see docs/runbooks/agents.md. The local realm in
// deploy/keycloak/realm-imperyalismo.json has the same from the start, and a test compares the two.

// agentClient is for all agents that cannot say themselves who they are.
const agentClient = "imperyalismo-agent"

const (
	audienceMapper = "audience of /mcp"
	pkcePolicy     = "public-clients-use-pkce"
)

// consent is what the player reads about each scope before they allow it.
var consent = map[string]string{
	mcpserver.ScopeRead:      "See what you see in your matches",
	mcpserver.ScopeEconomy:   "Run your economy: build, produce, trade and research",
	mcpserver.ScopeMilitary:  "Command your army: recruit and move units",
	mcpserver.ScopeDiplomacy: "Speak for your nation: treaties and declarations of war",
	mcpserver.ScopeChat:      "Read your chat and write in your name",
}

type object = map[string]any

// realmForAgents lets each refresh token work once and access tokens end soon.
func realmForAgents() object {
	return object{"revokeRefreshToken": true, "refreshTokenMaxReuse": 0, "accessTokenLifespan": 300}
}

// audience puts the address of /mcp into the token, and only into access tokens. It hangs on the scopes, so no other token has it.
func audience(resource string) object {
	return object{
		"name": audienceMapper, "protocol": "openid-connect", "protocolMapper": "oidc-audience-mapper",
		"config": object{"included.custom.audience": resource, "access.token.claim": "true", "id.token.claim": "false", "introspection.token.claim": "true"},
	}
}

func scopeForAgents(name, resource string) object {
	return object{
		"name": name, "protocol": "openid-connect", "protocolMappers": []any{audience(resource)},
		"attributes": object{"include.in.token.scope": "true", "display.on.consent.screen": "true", "consent.screen.text": consent[name]},
	}
}

func clientForAgents() object {
	return object{
		"clientId": agentClient, "name": "Your AI agent", "protocol": "openid-connect", "enabled": true,
		"publicClient": true, "standardFlowEnabled": true, "implicitFlowEnabled": false, "directAccessGrantsEnabled": false,
		"serviceAccountsEnabled": false, "consentRequired": true, "fullScopeAllowed": false,
		// The agent runs on the computer of the player. Without a port Keycloak accepts every port there.
		"redirectUris": []any{"http://127.0.0.1/oauth/callback", "http://127.0.0.1/callback", "http://localhost/callback"},
		"webOrigins":   []any{},
		"attributes":   object{"pkce.code.challenge.method": "S256"},
		// Not the name and the email address of the player.
		"defaultClientScopes":  []any{"basic"},
		"optionalClientScopes": append([]any{"offline_access"}, toAny(mcpserver.Scopes())...),
	}
}

func pkceProfile() object {
	return object{"name": pkcePolicy, "executors": []any{object{"executor": "pkce-enforcer", "configuration": object{"auto-configure": true}}}}
}

func pkceForPublicClients() object {
	return object{"name": pkcePolicy, "enabled": true, "profiles": []any{pkcePolicy}, "conditions": []any{
		object{"condition": "client-access-type", "configuration": object{"type": []any{"public"}}},
	}}
}

func toAny(list []string) []any {
	all := make([]any, len(list))
	for i, text := range list {
		all[i] = text
	}
	return all
}

// allowAgents prepares the realm. It can run again at any time. What it does not know it leaves as it is.
func (k *keycloak) allowAgents(ctx context.Context, resource string) error {
	if _, err := k.call(ctx, http.MethodPut, "", realmForAgents(), nil); err != nil {
		return err
	}
	scopes, err := k.byName(ctx, "/client-scopes", "name")
	if err != nil {
		return err
	}
	for _, name := range mcpserver.Scopes() {
		if scopes[name] == "" {
			_, err = k.call(ctx, http.MethodPost, "/client-scopes", scopeForAgents(name, resource), nil)
		} else {
			err = k.setAudience(ctx, scopes[name], resource)
		}
		if err != nil {
			return err
		}
	}
	if scopes, err = k.byName(ctx, "/client-scopes", "name"); err != nil {
		return err
	}
	// New clients, such as those with a metadata document, may ask for the scopes, and get nothing personal unasked. Clients that
	// exist keep what they have, so the login of the game stays the same.
	offered, err := k.byName(ctx, "/default-optional-client-scopes", "name")
	if err != nil {
		return err
	}
	for _, name := range mcpserver.Scopes() {
		if offered[name] != "" { // Keycloak refuses to add one twice.
			continue
		}
		if _, err := k.call(ctx, http.MethodPut, "/default-optional-client-scopes/"+scopes[name], nil, nil); err != nil {
			return err
		}
	}
	for _, name := range []string{"profile", "email", "roles", "web-origins", "acr"} {
		if scopes[name] == "" {
			continue
		}
		if _, err := k.call(ctx, http.MethodDelete, "/default-default-client-scopes/"+scopes[name], nil, nil); err != nil {
			return err
		}
	}
	if err := k.setAgentClient(ctx, scopes); err != nil {
		return err
	}
	return k.demandPKCE(ctx)
}

// byName returns the IDs of a list of things.
func (k *keycloak) byName(ctx context.Context, path, name string) (map[string]string, error) {
	var list []object
	if _, err := k.call(ctx, http.MethodGet, path, nil, &list); err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for _, thing := range list {
		key, _ := thing[name].(string)
		ids[key], _ = thing["id"].(string)
	}
	return ids, nil
}

// setAudience gives a scope that exists the right address, which can have changed.
func (k *keycloak) setAudience(ctx context.Context, scope, resource string) error {
	path := "/client-scopes/" + scope + "/protocol-mappers/models"
	mappers, err := k.byName(ctx, path, "name")
	if err != nil {
		return err
	}
	mapper := audience(resource)
	if id := mappers[audienceMapper]; id != "" {
		mapper["id"] = id
		_, err = k.call(ctx, http.MethodPut, path+"/"+id, mapper, nil)
	} else {
		_, err = k.call(ctx, http.MethodPost, path, mapper, nil)
	}
	return err
}

// setAgentClient creates the client for agents, or gives one that exists the settings that keep it safe. That keeps its return
// addresses, to which an operator can have added some.
func (k *keycloak) setAgentClient(ctx context.Context, scopes map[string]string) error {
	clients, err := k.byName(ctx, "/clients?clientId="+url.QueryEscape(agentClient), "clientId")
	if err != nil {
		return err
	}
	id := clients[agentClient]
	if id == "" {
		_, err := k.call(ctx, http.MethodPost, "/clients", clientForAgents(), nil)
		return err
	}
	settings := clientForAgents()
	for _, own := range []string{"name", "enabled", "redirectUris", "webOrigins", "defaultClientScopes", "optionalClientScopes"} {
		delete(settings, own)
	}
	if _, err := k.call(ctx, http.MethodPut, "/clients/"+id, settings, nil); err != nil {
		return err
	}
	for _, name := range mcpserver.Scopes() {
		if _, err := k.call(ctx, http.MethodPut, "/clients/"+id+"/optional-client-scopes/"+scopes[name], nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// demandPKCE makes Keycloak refuse every public client that signs in without PKCE. The rule has a policy of its own, because it
// does nothing in one together with metadata documents: https://github.com/keycloak/keycloak/issues/52795
func (k *keycloak) demandPKCE(ctx context.Context) error {
	for _, part := range []struct {
		kind string
		own  object
	}{{"profiles", pkceProfile()}, {"policies", pkceForPublicClients()}} {
		path := "/client-policies/" + part.kind
		var all map[string][]object
		if _, err := k.call(ctx, http.MethodGet, path, nil, &all); err != nil {
			return err
		}
		others := slices.DeleteFunc(all[part.kind], func(other object) bool { return other["name"] == pkcePolicy })
		if _, err := k.call(ctx, http.MethodPut, path, object{part.kind: append(others, part.own)}, nil); err != nil {
			return fmt.Errorf("demand PKCE: %w", err)
		}
	}
	return nil
}
