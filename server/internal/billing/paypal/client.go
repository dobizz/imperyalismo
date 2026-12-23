package paypal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

// maxAnswerBytes limits what we read from PayPal. Real answers have a few kilobytes.
const maxAnswerBytes = 1 << 20

// apiError is a refusal by PayPal.
type apiError struct {
	status int
	// Name and Issue are PayPal's codes, and DebugID is what its support asks for.
	Name    string `json:"name"`
	DebugID string `json:"debug_id"`
	Details []struct {
		Issue string `json:"issue"`
	} `json:"details"`
}

func (e *apiError) Error() string {
	issue := ""
	if len(e.Details) > 0 {
		issue = e.Details[0].Issue
	}
	return fmt.Sprintf("PayPal answered %d %q %q (debug ID %q)", e.status, e.Name, issue, e.DebugID)
}

// call sends in as JSON, unless it is nil, and reads the answer into out, unless that is nil.
func (p *PayPal) call(ctx context.Context, method, path, requestID string, in, out any) error {
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return fmt.Errorf("encode request to PayPal: %w", err)
		}
	}
	return p.send(ctx, method, path, requestID, body, out)
}

func (p *PayPal) send(ctx context.Context, method, path, requestID string, body []byte, out any) error {
	err := p.try(ctx, method, path, requestID, body, out)
	var refused *apiError
	if errors.As(err, &refused) && refused.status == http.StatusUnauthorized {
		// The token was withdrawn early. PayPal did nothing yet, so trying again is safe.
		p.tokenMu.Lock()
		p.token = nil
		p.tokenMu.Unlock()
		err = p.try(ctx, method, path, requestID, body, out)
	}
	return err
}

func (p *PayPal) try(ctx context.Context, method, path, requestID string, body []byte, out any) error {
	token, err := p.accessToken(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, p.base+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("request to PayPal: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	if requestID != "" {
		req.Header.Set("PayPal-Request-Id", requestID)
	}
	res, err := p.http.Do(req)
	if err != nil {
		return fmt.Errorf("request to PayPal: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes+1))
	if err != nil {
		return fmt.Errorf("answer from PayPal: %w", err)
	}
	if len(answer) > maxAnswerBytes {
		return errors.New("the answer from PayPal is too long")
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		refused := &apiError{}
		_ = json.Unmarshal(answer, refused) // Gateways answer without JSON. The status is enough.
		refused.status = res.StatusCode
		return refused
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer, out); err != nil {
		return fmt.Errorf("answer from PayPal: %w", err)
	}
	return nil
}

// accessToken returns a token, asking for a new one shortly before the old one ends. Several requests
// that need a new one wait for the same.
func (p *PayPal) accessToken(ctx context.Context) (string, error) {
	p.tokenMu.Lock()
	defer p.tokenMu.Unlock()
	if p.token != nil && time.Until(p.token.Expiry) > time.Minute {
		return p.token.AccessToken, nil
	}
	cfg := clientcredentials.Config{
		ClientID: p.cfg.ClientID, ClientSecret: p.cfg.ClientSecret,
		TokenURL: p.base + "/v1/oauth2/token", AuthStyle: oauth2.AuthStyleInHeader,
	}
	token, err := cfg.Token(context.WithValue(ctx, oauth2.HTTPClient, p.http))
	if err != nil {
		var refused *oauth2.RetrieveError
		if errors.As(err, &refused) { // Its text repeats the whole answer.
			return "", fmt.Errorf("PayPal refused our credentials: %d %q", refused.Response.StatusCode, refused.ErrorCode)
		}
		return "", fmt.Errorf("get PayPal token: %w", err)
	}
	p.token = token
	return token.AccessToken, nil
}
