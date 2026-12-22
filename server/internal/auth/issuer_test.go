package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

const testClient, testClientSecret = "game", "client-secret"

// fakeIssuer is a small OIDC issuer that follows the rules Keycloak follows: a code works once, and
// only with the matching PKCE verifier. Tests can make it issue wrong tokens.
type fakeIssuer struct {
	*httptest.Server
	key *rsa.PrivateKey

	mu         sync.Mutex
	codes      map[string]url.Values // the login request behind each code
	claims     map[string]any        // replaces claims in the next tokens
	signWith   *rsa.PrivateKey
	noIDToken  bool
	noEndPoint bool
}

func newFakeIssuer(t *testing.T) *fakeIssuer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIssuer{key: key, signWith: key, codes: map[string]url.Values{}, claims: map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		doc := map[string]any{
			"issuer": f.URL, "authorization_endpoint": f.URL + "/auth", "token_endpoint": f.URL + "/token",
			"jwks_uri": f.URL + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		}
		if !f.noEndPoint {
			doc["end_session_endpoint"] = f.URL + "/logout"
		}
		writeJSON(w, doc)
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "k", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", f.token)
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// approve plays the player who completes the login page, and returns the code.
func (f *fakeIssuer) approve(loginURL *url.URL) string {
	code := rand.Text()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.codes[code] = loginURL.Query()
	return code
}

func (f *fakeIssuer) token(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := r.FormValue("code")
	login, ok := f.codes[code]
	delete(f.codes, code)
	id, secret, _ := r.BasicAuth()
	if id == "" {
		id, secret = r.FormValue("client_id"), r.FormValue("client_secret")
	}
	sum := sha256.Sum256([]byte(r.FormValue("code_verifier")))
	if !ok || id != testClient || secret != testClientSecret ||
		login.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) ||
		login.Get("code_challenge_method") != "S256" ||
		login.Get("redirect_uri") != r.FormValue("redirect_uri") {
		writeError(w, http.StatusBadRequest, "invalid_grant")
		return
	}
	claims := map[string]any{
		"iss": f.URL, "sub": "alice-id", "aud": testClient, "nonce": login.Get("nonce"),
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
		"email": "alice@example.com", "email_verified": true,
	}
	for name, value := range f.claims {
		claims[name] = value
	}
	answer := map[string]any{"access_token": "unused", "token_type": "Bearer"}
	if !f.noIDToken {
		answer["id_token"] = sign(f.signWith, claims)
	}
	writeJSON(w, answer)
}

func sign(key *rsa.PrivateKey, claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "k"}}, nil)
	if err != nil {
		panic(err)
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		panic(err)
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		panic(err)
	}
	token, err := signed.CompactSerialize()
	if err != nil {
		panic(err)
	}
	return token
}
