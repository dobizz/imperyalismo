package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// keycloak calls the admin API of one realm.
type keycloak struct {
	client *http.Client
	// admin is the address of the realm in the admin API.
	admin string
	token string
}

func signIn(ctx context.Context, base, realm, username, password string) (*keycloak, error) {
	k := &keycloak{client: &http.Client{Timeout: 30 * time.Second}, admin: base + "/admin/realms/" + realm}
	form := url.Values{"grant_type": {"password"}, "client_id": {"admin-cli"}, "username": {username}, "password": {password}}
	var answer struct {
		AccessToken string `json:"access_token"`
	}
	_, err := k.send(ctx, http.MethodPost, base+"/realms/master/protocol/openid-connect/token",
		"application/x-www-form-urlencoded", strings.NewReader(form.Encode()), &answer)
	if err != nil {
		return nil, fmt.Errorf("sign in to Keycloak as %s: %w", username, err)
	}
	k.token = answer.AccessToken
	return k, nil
}

// call sends a request about the realm. It returns the status, which is 0 without an answer.
func (k *keycloak) call(ctx context.Context, method, path string, body, into any) (int, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	return k.send(ctx, method, k.admin+path, "application/json", bytes.NewReader(encoded), into)
}

func (k *keycloak) send(ctx context.Context, method, address, contentType string, body io.Reader, into any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, body) //nolint:gosec // The operator names the server.
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", contentType)
	if k.token != "" {
		req.Header.Set("Authorization", "Bearer "+k.token)
	}
	res, err := k.client.Do(req) //nolint:gosec // The operator names the server.
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode >= 300 {
		// The body stays out of the message, because it can repeat what was sent.
		return res.StatusCode, fmt.Errorf("keycloak answered %d to %s %s", res.StatusCode, method, req.URL.Path)
	}
	if into == nil {
		return res.StatusCode, nil
	}
	return res.StatusCode, json.NewDecoder(res.Body).Decode(into)
}
