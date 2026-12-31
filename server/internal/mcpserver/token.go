package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

const (
	// leeway is how far the clocks of the login service and of this server may be apart.
	leeway = 30 * time.Second
	// maxToken is the most bytes of a token. Those of Keycloak have one or two thousand.
	maxToken = 16 << 10
	// issuerTimeout is how long the login service may take to answer.
	issuerTimeout = 10 * time.Second
	// askEvery is how long this server waits before it asks the login service for the same thing again.
	askEvery = 10 * time.Second
)

// algorithms are those that a token may be signed with. All have a private key that only the login service knows. The token
// itself names its algorithm, so "none" and those with a shared key must not be here.
var algorithms = []string{oidc.RS256, oidc.PS256, oidc.ES256, oidc.EdDSA}

// claims is what a valid token says.
type claims struct {
	subject string
	// client is the ID that the login service knows the agent by. It is empty if the token names none.
	client string
	scopes []string
}

// invalid is why a token is refused. Only the log may have it.
type invalid string

func (i invalid) Error() string { return "invalid token: " + string(i) }

// tokens checks access tokens.
type tokens struct {
	issuer, audience string
	now              func() time.Time
	client           *http.Client

	mu sync.Mutex
	// keys is nil until the login service has said where they are.
	keys oidc.KeySet
}

func newTokens(issuer, audience string, now func() time.Time) *tokens {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true // The keys are fetched too rarely for that.
	return &tokens{issuer: issuer, audience: audience, now: now, client: &http.Client{
		Timeout:   issuerTimeout,
		Transport: &sparing{next: transport, now: now, asked: map[string]asked{}},
	}}
}

// check returns what a token says. The error is invalid if the token is not good for this server. Any other error means that
// nobody can tell now, because the login service does not answer.
func (t *tokens) check(ctx context.Context, raw string) (claims, error) {
	if len(raw) > maxToken {
		return claims{}, invalid("size")
	}
	signature := &signature{tokens: t}
	// This checks the signature, its algorithm and the issuer. The times are checked below, because this allows no leeway for
	// one of them and 5 minutes for the other.
	token, err := oidc.NewVerifier(t.issuer, signature, &oidc.Config{
		SupportedSigningAlgs: algorithms, SkipClientIDCheck: true, SkipExpiryCheck: true,
	}).Verify(ctx, raw)
	if signature.outage != nil {
		return claims{}, signature.outage
	}
	if err != nil {
		return claims{}, invalid("signature or issuer")
	}
	var more struct {
		Type      string `json:"typ"`
		Scope     string `json:"scope"`
		Client    string `json:"azp"`
		NotBefore int64  `json:"nbf"`
	}
	if err := token.Claims(&more); err != nil {
		return claims{}, invalid("claims")
	}
	now := t.now()
	switch {
	case !slices.Contains(token.Audience, t.audience): // A token for the website or another service is not for us.
		return claims{}, invalid("audience")
	case more.Type != "Bearer": // Keycloak signs ID tokens with the same key.
		return claims{}, invalid("type")
	case !token.Expiry.Add(leeway).After(now): // No expiry is the zero time.
		return claims{}, invalid("expired")
	case time.Unix(more.NotBefore, 0).After(now.Add(leeway)):
		return claims{}, invalid("not valid yet")
	case token.Subject == "":
		return claims{}, invalid("subject")
	}
	return claims{subject: token.Subject, client: more.Client, scopes: strings.Fields(more.Scope)}, nil
}

// keySet returns the keys of the login service. Like the login in internal/auth it asks for their address only when somebody
// needs it, so this server can start first.
func (t *tokens) keySet(ctx context.Context) (oidc.KeySet, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.keys != nil {
		return t.keys, nil
	}
	// The keys are fetched long after this request, so that must not end with it.
	ctx = oidc.ClientContext(context.WithoutCancel(ctx), t.client)
	provider, err := oidc.NewProvider(ctx, t.issuer)
	if err != nil {
		return nil, fmt.Errorf("read issuer settings: %w", err)
	}
	var settings struct {
		Keys string `json:"jwks_uri"`
	}
	if err := provider.Claims(&settings); err != nil {
		return nil, fmt.Errorf("read issuer settings: %w", err)
	}
	t.keys = oidc.NewRemoteKeySet(ctx, settings.Keys)
	return t.keys, nil
}

// signature checks the signature of one token and remembers if that was not possible, which the verifier would not tell apart.
type signature struct {
	tokens *tokens
	outage error
}

// VerifySignature implements oidc.KeySet. The verifier calls it once it has read the token and accepts the algorithm.
func (s *signature) VerifySignature(ctx context.Context, raw string) ([]byte, error) {
	keys, err := s.tokens.keySet(ctx)
	if err != nil {
		s.outage = err
		return nil, err
	}
	payload, err := keys.VerifySignature(ctx, raw)
	if errors.Is(err, errAsked) {
		// Another request may have fetched the keys since this one looked for them.
		payload, err = keys.VerifySignature(ctx, raw)
	}
	// The key set wraps only what went wrong while it fetched keys.
	if errors.Unwrap(err) != nil && !errors.Is(err, errAsked) {
		s.outage = err
	}
	return payload, err
}

// errAsked reports that the login service has just answered the same question.
var errAsked = errors.New("asked a moment ago")

// sparing sends a request for the same address only every so often. Without that each token with an unknown key or a wrong
// signature, which anybody can make up, would become a request to the login service.
type sparing struct {
	next http.RoundTripper
	now  func() time.Time

	mu    sync.Mutex
	asked map[string]asked // By address. There are only two.
}

type asked struct {
	at time.Time
	// err is what the next one gets who asks too early: what went wrong, or errAsked.
	err error
}

func (s *sparing) RoundTrip(r *http.Request) (*http.Response, error) {
	address, now := r.URL.String(), s.now()
	s.mu.Lock()
	last, ok := s.asked[address]
	if ok && now.Sub(last.at) < askEvery {
		s.mu.Unlock()
		return nil, last.err
	}
	s.asked[address] = asked{now, errAsked}
	s.mu.Unlock()

	res, err := s.next.RoundTrip(r)
	if err == nil && res.StatusCode != http.StatusOK {
		_ = res.Body.Close()
		err = fmt.Errorf("the login service answered %d", res.StatusCode)
	}
	if err != nil {
		s.mu.Lock()
		s.asked[address] = asked{now, err}
		s.mu.Unlock()
		return nil, err
	}
	return res, nil
}
