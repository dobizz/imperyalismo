package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

const testSecret = "made-up-secret"

const agentsOff = "agents: not changed, because MCP_URL is not set\n"

func env(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

var bothSet = map[string]string{
	"GOOGLE_CLIENT_ID": "google-id", "GOOGLE_CLIENT_SECRET": testSecret,
	"MICROSOFT_CLIENT_ID": "microsoft-id", "MICROSOFT_CLIENT_SECRET": testSecret,
}

// newRealm makes a realm in the local Keycloak and removes it after the test. Without a Keycloak it skips the test.
func newRealm(t *testing.T, base string) (*keycloak, string) {
	t.Helper()
	realm := "test-" + strings.ToLower(rand.Text())
	admin := func(ctx context.Context) *keycloak {
		t.Helper()
		k, err := signIn(ctx, base, realm, "admin", "admin")
		if err != nil {
			if _, answered := errors.AsType[*url.Error](err); answered && os.Getenv("CI") == "" {
				t.Skipf("Keycloak is not reachable; run `make up`: %v", err)
			}
			t.Fatal(err)
		}
		return k
	}
	k := admin(t.Context())
	k.admin = base + "/admin/realms"
	if _, err := k.call(t.Context(), http.MethodPost, "", map[string]any{
		"realm": realm, "enabled": true,
		"clients": []any{map[string]any{"clientId": "game", "publicClient": true, "redirectUris": []string{"http://localhost/"}}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin(context.Background()).call(context.Background(), http.MethodDelete, "", nil, nil); err != nil {
			t.Errorf("remove the test realm: %v", err)
		}
	})
	return admin(t.Context()), realm
}

// TestRealKeycloak uses a realm of its own in the local Keycloak, and removes it afterwards.
func TestRealKeycloak(t *testing.T) {
	t.Parallel()
	base, _, _ := strings.Cut(cmp.Or(os.Getenv("TEST_OIDC_ISSUER"), "http://localhost:8081/realms/imperyalismo"), "/realms/")
	_, realm := newRealm(t, base)
	issuer := base + "/realms/" + realm

	// follow says where a button of the game leads, stopping before the provider itself.
	follow := func(hint string) *url.URL {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		client := &http.Client{Jar: jar, CheckRedirect: func(next *http.Request, _ []*http.Request) error {
			if strings.HasPrefix(next.URL.String(), base) {
				return nil
			}
			return http.ErrUseLastResponse
		}}
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, issuer+ //nolint:gosec // Local Keycloak.
			"/protocol/openid-connect/auth?client_id=game&response_type=code&scope=openid&redirect_uri=http://localhost/&kc_idp_hint="+hint, nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req) //nolint:gosec // Local Keycloak.
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = res.Body.Close() }()
		if location, err := res.Location(); err == nil {
			return location
		}
		if res.StatusCode != http.StatusOK {
			t.Fatalf("hint %s: status %d", hint, res.StatusCode)
		}
		return res.Request.URL
	}
	wantOwnPage := func(when, hint string) {
		t.Helper()
		if got := follow(hint); !strings.HasPrefix(got.String(), base) {
			t.Errorf("%s: the %s button leads to %s", when, hint, got)
		}
	}
	configure := func(values map[string]string, want string) {
		t.Helper()
		var out bytes.Buffer
		if err := run(t.Context(), &out, issuer, env(values)); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("printed %q, want %q", &out, want)
		}
	}
	const off = "google: off, because GOOGLE_CLIENT_ID is not set\nmicrosoft: off, because MICROSOFT_CLIENT_ID is not set\n" + agentsOff

	configure(nil, off)
	wantOwnPage("never set up", "google")

	configure(bothSet, "google: on\nmicrosoft: on\n"+agentsOff)
	for hint, want := range map[string]string{
		"google": "accounts.google.com/", "microsoft": "login.microsoftonline.com/common/",
	} {
		got := follow(hint)
		if !strings.HasPrefix(got.Host+got.Path, want) || got.Query().Get("client_id") != hint+"-id" ||
			got.Query().Get("redirect_uri") != issuer+"/broker/"+hint+"/endpoint" {
			t.Errorf("the %s button leads to %s", hint, got)
		}
	}

	// A new secret must replace the old one, and other settings must survive.
	k, err := signIn(t.Context(), base, realm, "admin", "admin")
	if err != nil {
		t.Fatal(err)
	}
	const google = "/identity-provider/instances/google"
	settings := map[string]any{}
	if _, err := k.call(t.Context(), http.MethodGet, google, nil, &settings); err != nil {
		t.Fatal(err)
	}
	if settings["trustEmail"] != true {
		t.Errorf("google = %v", settings)
	}
	settings["displayName"] = "Changed by hand"
	if _, err := k.call(t.Context(), http.MethodPut, google, settings, nil); err != nil {
		t.Fatal(err)
	}
	configure(map[string]string{"GOOGLE_CLIENT_ID": "new-id", "GOOGLE_CLIENT_SECRET": testSecret},
		"google: on\nmicrosoft: off, because MICROSOFT_CLIENT_ID is not set\n"+agentsOff)
	if got := follow("google").Query().Get("client_id"); got != "new-id" {
		t.Errorf("client ID after a change = %q", got)
	}
	wantOwnPage("turned off", "microsoft")
	if _, err := k.call(t.Context(), http.MethodGet, google, nil, &settings); err != nil || settings["displayName"] != "Changed by hand" {
		t.Errorf("after a second run google = %v, %v", settings, err)
	}
	configure(nil, off)
	wantOwnPage("turned off", "google")
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestErrors(t *testing.T) {
	t.Parallel()
	// A Keycloak that refuses one kind of request.
	server := func(refuse string) string {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			switch {
			case strings.HasSuffix(r.URL.Path, "/token") && refuse != "token":
				_, _ = io.WriteString(w, `{"access_token":"t"}`)
			case r.Method == refuse || refuse == "token":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write(body)
			case r.Method == http.MethodGet:
				if refuse == http.MethodPost {
					w.WriteHeader(http.StatusNotFound)
				}
				_, _ = io.WriteString(w, `{}`)
			}
		}))
		t.Cleanup(s.Close)
		return s.URL + "/realms/game"
	}
	for _, c := range []struct {
		name, issuer string
		env          map[string]string
		out          io.Writer
		want         string
	}{
		{"not a realm", "https://accounts.google.com", nil, io.Discard, "OIDC_ISSUER"},
		{"no secret", server(""), map[string]string{"GOOGLE_CLIENT_ID": "x"}, io.Discard, "set both GOOGLE_CLIENT_ID"},
		{"no ID", server(""), map[string]string{"MICROSOFT_CLIENT_SECRET": testSecret}, io.Discard, "set both MICROSOFT_CLIENT_ID"},
		{"broken address", "http://[/realms/x", nil, io.Discard, "sign in to Keycloak"},
		{"unreachable", "http://127.0.0.1:1/realms/x", nil, io.Discard, "sign in to Keycloak"},
		{"wrong password", server("token"), map[string]string{"KEYCLOAK_ADMIN_PASSWORD": testSecret}, io.Discard, "answered 400"},
		{"cannot read", server(http.MethodGet), bothSet, io.Discard, "set up google"},
		{"cannot create", server(http.MethodPost), bothSet, io.Discard, "set up google"},
		{"cannot change", server(http.MethodPut), bothSet, io.Discard, "set up google"},
		{"cannot print", server(""), bothSet, brokenWriter{}, "broken pipe"},
	} {
		err := run(t.Context(), c.out, c.issuer, env(c.env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want %q", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), testSecret) {
			t.Errorf("%s: the error has the secret: %v", c.name, err)
		}
	}
	if _, err := new(keycloak).call(t.Context(), http.MethodPost, "", func() {}, nil); err == nil {
		t.Error("sent something that is not JSON")
	}
}
