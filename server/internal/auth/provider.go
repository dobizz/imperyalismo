package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

const providerTimeout = 10 * time.Second

// provider talks to the OIDC issuer. It reads the issuer's settings at the first login, so the
// server can start before the issuer does.
type provider struct {
	cfg    Config
	client *http.Client

	mu    sync.Mutex
	ready *discovered
}

type discovered struct {
	oauth         oauth2.Config
	verifier      *oidc.IDTokenVerifier
	endSessionURL string
}

func newProvider(cfg Config) *provider {
	return &provider{cfg: cfg, client: &http.Client{Timeout: providerTimeout}}
}

func (p *provider) discover(ctx context.Context) (*discovered, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ready != nil {
		return p.ready, nil
	}
	// The verifier fetches signing keys long after this request, so it must not end with it.
	issuer, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), p.client), p.cfg.Issuer)
	if err != nil {
		return nil, fmt.Errorf("read issuer settings: %w", err)
	}
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if err := issuer.Claims(&extra); err != nil {
		return nil, fmt.Errorf("read issuer settings: %w", err)
	}
	p.ready = &discovered{
		oauth: oauth2.Config{
			ClientID:     p.cfg.ClientID,
			ClientSecret: p.cfg.ClientSecret,
			Endpoint:     issuer.Endpoint(),
			RedirectURL:  p.cfg.PublicURL + callbackPath,
			Scopes:       []string{oidc.ScopeOpenID, "email"},
		},
		verifier:      issuer.Verifier(&oidc.Config{ClientID: p.cfg.ClientID}),
		endSessionURL: extra.EndSession,
	}
	return p.ready, nil
}

// loginURL returns where to send the browser. The hint names a provider behind Keycloak, such as
// google, whose page is then shown directly.
func (p *provider) loginURL(ctx context.Context, a attempt, hint string) (string, error) {
	d, err := p.discover(ctx)
	if err != nil {
		return "", err
	}
	options := []oauth2.AuthCodeOption{oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier)}
	if hint != "" {
		options = append(options, oauth2.SetAuthURLParam("kc_idp_hint", hint))
	}
	return d.oauth.AuthCodeURL(a.State, options...), nil
}

// exchange turns a login code into a verified identity.
func (p *provider) exchange(ctx context.Context, a attempt, code string) (store.Identity, string, error) {
	d, err := p.discover(ctx)
	if err != nil {
		return store.Identity{}, "", err
	}
	token, err := d.oauth.Exchange(oidc.ClientContext(ctx, p.client), code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		return store.Identity{}, "", exchangeError(err)
	}
	raw, _ := token.Extra("id_token").(string)
	// Checks the signature, issuer, audience and expiry.
	id, err := d.verifier.Verify(ctx, raw)
	if err != nil {
		return store.Identity{}, "", fmt.Errorf("verify ID token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(a.Nonce)) != 1 {
		return store.Identity{}, "", errors.New("the ID token belongs to another login")
	}
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if err := id.Claims(&claims); err != nil {
		return store.Identity{}, "", fmt.Errorf("read ID token: %w", err)
	}
	if !claims.Verified {
		claims.Email = ""
	}
	return store.Identity{Issuer: id.Issuer, Subject: id.Subject}, claims.Email, nil
}

// exchangeError keeps only the error code, because the full text repeats the issuer's response.
func exchangeError(err error) error {
	if refused, ok := errors.AsType[*oauth2.RetrieveError](err); ok {
		return fmt.Errorf("exchange login code: issuer answered %d %q", refused.Response.StatusCode, refused.ErrorCode)
	}
	return fmt.Errorf("exchange login code: %w", err)
}

// logoutURL returns where the browser ends its session at the issuer, or "" if there is no such
// page. Without that visit, the next login on a shared computer would need no password.
func (p *provider) logoutURL(ctx context.Context) string {
	d, err := p.discover(ctx)
	if err != nil || d.endSessionURL == "" {
		return ""
	}
	return d.endSessionURL + "?" + url.Values{
		"client_id":                {p.cfg.ClientID},
		"post_logout_redirect_uri": {p.cfg.PublicURL + "/"},
	}.Encode()
}
