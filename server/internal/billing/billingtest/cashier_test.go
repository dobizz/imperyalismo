package billingtest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
)

// The stand-in for a provider in the browser tests has to pass the same tests as the real one.
func TestCashier(t *testing.T) {
	billingtest.Run(t, func(*testing.T) billingtest.World { return billingtest.NewCashier("https://cashier.example") })
}

func TestCashierPages(t *testing.T) {
	t.Parallel()
	told, status := 0, http.StatusNoContent
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		told++
		w.WriteHeader(status)
	}))
	defer shop.Close()
	c := billingtest.NewCashier("https://cashier.example")
	c.Tell = billingtest.TellAt(shop.URL)
	order := billing.Order{
		Checkout: "one", Title: "<Premium>", Price: billingtest.Price, Plan: c.Plan(),
		ReturnURL: "https://play.example/back", CancelURL: "https://play.example/cancelled",
	}
	started, err := c.Checkout(t.Context(), order)
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, do string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(url.Values{"do": {do}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		c.ServeHTTP(w, r)
		return w
	}
	page := strings.TrimPrefix(started.URL, "https://cashier.example")
	if w := send("GET", page, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "&lt;Premium&gt;: 599 minor units of USD, charged again") {
		t.Errorf("page: %d %s", w.Code, w.Body)
	}
	happen := strings.Replace(page, "/pay/", "/happen/", 1)
	for _, step := range []struct {
		path, do string
		code     int
		to       string
		told     int
		want     billing.Status
	}{
		{page, "leave", 303, order.CancelURL, 0, billing.Waiting},
		{page, "return", 303, order.ReturnURL, 0, billing.Waiting},
		{page, "hold", 303, order.ReturnURL, 1, billing.Pending},
		{page, "pay", 303, order.ReturnURL, 2, billing.Paid},
		{happen, "fail a renewal", 204, "", 3, billing.PastDue},
		{happen, "explode", 400, "", 3, billing.PastDue},
		{"/pay/unknown", "pay", 404, "", 3, billing.PastDue},
		{"/happen/unknown", "pay", 404, "", 3, billing.PastDue},
	} {
		w := send("POST", step.path, step.do)
		state, err := c.Read(t.Context(), billing.Ref{ID: started.Ref})
		if w.Code != step.code || w.Header().Get("Location") != step.to || told != step.told || err != nil || state.Status != step.want {
			t.Errorf("%s %s: %d to %q, told %d times, %s, %v", step.path, step.do, w.Code, w.Header().Get("Location"), told, state.Status, err)
		}
	}
	closed, err := c.Checkout(t.Context(), billing.Order{Checkout: "two", Price: billingtest.Price})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(t.Context(), billing.Ref{ID: closed.Ref}); err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"GET", "POST"} {
		if w := send(method, "/pay/"+closed.Ref, "pay"); w.Code != http.StatusGone || told != 3 {
			t.Errorf("%s on a closed page: %d, told %d times", method, w.Code, told)
		}
	}
	if w := send("GET", "/pay/unknown", ""); w.Code != 404 {
		t.Errorf("unknown page: %d", w.Code)
	}
	status = http.StatusServiceUnavailable
	if w := send("POST", page, "pay"); w.Code != 502 || !strings.Contains(w.Body.String(), "503") {
		t.Errorf("the shop refuses: %d %s", w.Code, w.Body)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := c.Tell(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("no connection: %v", err)
	}
	if err := billingtest.TellAt(":")(t.Context(), nil, nil); err == nil {
		t.Error("no address: want an error")
	}
	c.SetDown(true)
	if c.Capture(t.Context(), billing.Ref{}) == nil || c.Cancel(t.Context(), billing.Ref{}) == nil || c.Close(t.Context(), billing.Ref{}) == nil {
		t.Error("the provider is down and still answers")
	}
}
