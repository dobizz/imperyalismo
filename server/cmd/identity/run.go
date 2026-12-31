package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/mcpserver"
)

// provider is a login provider that Keycloak supports itself. Its alias is the hint that the game's
// buttons send, and also Keycloak's name for this kind of provider.
type provider struct {
	alias string
	// env is the start of the names of its two environment variables.
	env string
	// trustEmail says that the provider proves that an address belongs to the person. Microsoft
	// lets the owner of a work directory enter any address.
	trustEmail bool
}

var providers = []provider{
	{alias: "google", env: "GOOGLE", trustEmail: true},
	{alias: "microsoft", env: "MICROSOFT"},
}

// run turns on every provider whose settings are present, and turns off the others. With MCP_URL it also prepares the realm for
// AI agents.
func run(ctx context.Context, out io.Writer, issuer string, getenv func(string) string) error {
	base, realm, ok := strings.Cut(issuer, "/realms/")
	if !ok {
		return fmt.Errorf("OIDC_ISSUER %q is not the address of a Keycloak realm", issuer)
	}
	// Check everything first, so a mistake changes nothing.
	for _, p := range providers {
		if (getenv(p.env+"_CLIENT_ID") == "") != (getenv(p.env+"_CLIENT_SECRET") == "") {
			return fmt.Errorf("set both %[1]s_CLIENT_ID and %[1]s_CLIENT_SECRET, or neither", p.env)
		}
	}
	resource := getenv("MCP_URL")
	if resource != "" {
		if err := mcpserver.CheckAddresses(resource, issuer); err != nil {
			return err
		}
	}
	// The defaults match docker-compose.yaml.
	k, err := signIn(ctx, base, realm, cmp.Or(getenv("KEYCLOAK_ADMIN"), "admin"), cmp.Or(getenv("KEYCLOAK_ADMIN_PASSWORD"), "admin"))
	if err != nil {
		return err
	}
	for _, p := range providers {
		id, secret := getenv(p.env+"_CLIENT_ID"), getenv(p.env+"_CLIENT_SECRET")
		if err := k.configure(ctx, p, id, secret); err != nil {
			return fmt.Errorf("set up %s: %w", p.alias, err)
		}
		state := "on"
		if id == "" {
			state = "off, because " + p.env + "_CLIENT_ID is not set"
		}
		if _, err := fmt.Fprintf(out, "%s: %s\n", p.alias, state); err != nil {
			return err
		}
	}
	state := "not changed, because MCP_URL is not set"
	if resource != "" {
		if err := k.allowAgents(ctx, resource); err != nil {
			return fmt.Errorf("set up agents: %w", err)
		}
		state = "on for " + resource
	}
	_, err = fmt.Fprintf(out, "agents: %s\n", state)
	return err
}

// configure turns a provider on with the given settings, or off if there are none. It keeps every
// other setting, so changes made on the admin page survive. It never deletes a provider, because
// Keycloak would forget which player belongs to which login.
func (k *keycloak) configure(ctx context.Context, p provider, clientID, clientSecret string) error {
	const all = "/identity-provider/instances"
	settings := map[string]any{}
	status, err := k.call(ctx, http.MethodGet, all+"/"+p.alias, nil, &settings)
	exists := status != http.StatusNotFound
	if err != nil && exists {
		return err
	}
	if clientID == "" {
		if !exists {
			return nil
		}
		settings["enabled"] = false
		_, err = k.call(ctx, http.MethodPut, all+"/"+p.alias, settings, nil)
		return err
	}
	if !exists {
		settings = map[string]any{"alias": p.alias, "providerId": p.alias, "trustEmail": p.trustEmail}
	}
	settings["enabled"] = true
	details, _ := settings["config"].(map[string]any)
	if details == nil {
		details = map[string]any{}
	}
	details["clientId"], details["clientSecret"] = clientID, clientSecret
	settings["config"] = details
	if exists {
		_, err = k.call(ctx, http.MethodPut, all+"/"+p.alias, settings, nil)
	} else {
		_, err = k.call(ctx, http.MethodPost, all, settings, nil)
	}
	return err
}
