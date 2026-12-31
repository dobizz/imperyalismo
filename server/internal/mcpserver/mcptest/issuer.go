// Package mcptest is a login service for tests of agent access. It signs whatever a test wants a token to say.
package mcptest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
)

// Issuer is a login service with one signing key at a time.
type Issuer struct {
	*httptest.Server

	mu     sync.Mutex
	key    jose.JSONWebKey
	broken bool
	asked  map[string]int
}

// NewIssuer starts a login service. The caller must close it.
func NewIssuer() *Issuer {
	i := &Issuer{asked: map[string]int{}}
	i.Rotate("first")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		i.answer(w, r, map[string]any{
			"issuer": i.URL, "authorization_endpoint": i.URL + "/auth", "token_endpoint": i.URL + "/token", "jwks_uri": i.URL + "/keys",
			// Keycloak lists algorithms with a shared key too.
			"id_token_signing_alg_values_supported": []string{"RS256", "HS256"},
		})
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, r *http.Request) {
		i.answer(w, r, jose.JSONWebKeySet{Keys: []jose.JSONWebKey{public(i.Key())}})
	})
	i.Server = httptest.NewServer(mux)
	return i
}

func (i *Issuer) answer(w http.ResponseWriter, r *http.Request, document any) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.asked[r.URL.Path]++
	if i.broken {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(document)
}

// Asked returns how often the settings and the keys were asked for.
func (i *Issuer) Asked() (settings, keys int) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.asked["/.well-known/openid-configuration"], i.asked["/keys"]
}

// Break makes the login service answer only errors, or stop doing so.
func (i *Issuer) Break(broken bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.broken = broken
}

// Rotate replaces the key by a new one with this ID.
func (i *Issuer) Rotate(id string) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.key = jose.JSONWebKey{Key: key, KeyID: id, Algorithm: string(jose.RS256), Use: "sig"}
}

// Key returns the key that signs now.
func (i *Issuer) Key() jose.JSONWebKey {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.key
}

// Claims returns what Keycloak puts into an access token for an agent.
func (i *Issuer) Claims(subject, audience, scope string, now time.Time) map[string]any {
	return map[string]any{
		"iss": i.URL, "sub": subject, "aud": audience, "azp": "imperyalismo-agent", "typ": "Bearer", "scope": scope,
		"iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
	}
}

// Sign returns a token with these claims, signed by the key of now.
func (i *Issuer) Sign(claims map[string]any) string {
	return Sign(jose.RS256, i.Key(), claims)
}

// Sign returns a token signed with any key.
func Sign(algorithm jose.SignatureAlgorithm, key any, claims map[string]any) string {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: algorithm, Key: key}, nil)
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

func public(key jose.JSONWebKey) jose.JSONWebKey { return key.Public() }
