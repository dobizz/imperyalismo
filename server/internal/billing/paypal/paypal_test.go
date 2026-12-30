package paypal

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
)

func TestSharedSuite(t *testing.T) {
	billingtest.Run(t, func(t *testing.T) billingtest.World { return newFake(t) })
}

func testOrder(plan string) billing.Order {
	return billing.Order{
		Checkout: "0198c6a0-0000-7000-8000-000000000001", Title: "Premium", Price: billingtest.Price, Plan: plan,
		ReturnURL: "https://play.example/a", CancelURL: "https://play.example/b",
	}
}

func start(t *testing.T, f *fakePayPal, plan string) (billing.Ref, *fakePayment) {
	t.Helper()
	started, err := f.paypal.Checkout(t.Context(), testOrder(plan))
	if err != nil {
		t.Fatal(err)
	}
	return billing.Ref{ID: started.Ref, Recurring: plan != ""}, f.payments[started.Ref]
}

func TestNew(t *testing.T) {
	good := Config{ClientID: "a", ClientSecret: "b", WebhookID: "c", MerchantID: "d"}
	p, err := New(good)
	if err != nil || p.base != sandboxURL {
		t.Errorf("New() uses %q, %v; want the sandbox", p.base, err)
	}
	live := good
	live.Live = true
	if p, err := New(live); err != nil || p.base != liveURL {
		t.Errorf("New(live) = %v, %v", p, err)
	}
	for _, forget := range []func(*Config){
		func(c *Config) { c.ClientID = "" }, func(c *Config) { c.ClientSecret = "" },
		func(c *Config) { c.WebhookID = "" }, func(c *Config) { c.MerchantID = "" },
	} {
		cfg := good
		forget(&cfg)
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v) succeeded", cfg)
		}
	}
}

func TestReadOrder(t *testing.T) {
	t.Parallel()
	paidAt := time.Date(2027, 1, 31, 12, 0, 0, 0, time.UTC)
	unit := func(o object) object { return o["purchase_units"].([]object)[0] }
	reason := func(r string) func(object) {
		return func(o object) {
			unit(o)["payments"].(object)["captures"].([]object)[0]["status_details"] = object{"reason": r}
		}
	}
	for _, c := range []struct {
		name            string
		status, payment string
		dispute         string
		outcome         string
		change          func(object)
		want            billing.Status
		reversal        billing.Reversal
		problem         bool
		fails           bool
	}{
		{name: "created", status: "CREATED", want: billing.Waiting},
		{name: "saved", status: "SAVED", want: billing.Waiting},
		{name: "waiting", status: "PAYER_ACTION_REQUIRED", want: billing.Waiting},
		{name: "approved", status: "APPROVED", want: billing.Approved},
		{name: "voided", status: "VOIDED", want: billing.Expired},
		{name: "completed without a payment", status: "COMPLETED", want: billing.Pending},
		{name: "new status", status: "SHIPPED", fails: true},
		{name: "paid", status: "COMPLETED", payment: "COMPLETED", want: billing.Paid},
		{name: "partly refunded", status: "COMPLETED", payment: "PARTIALLY_REFUNDED", want: billing.Paid},
		{name: "refunded", status: "COMPLETED", payment: "REFUNDED", want: billing.Paid, reversal: billing.Refunded},
		{name: "held", status: "COMPLETED", payment: "PENDING", want: billing.Pending},
		{name: "held for a check", status: "COMPLETED", payment: "PENDING", change: reason("ECHECK"), want: billing.Pending},
		{name: "charged back", status: "COMPLETED", payment: "PENDING", change: reason("CHARGEBACK"), want: billing.Paid, reversal: billing.Disputed},
		{name: "complaint", status: "COMPLETED", payment: "PENDING", change: reason("BUYER_COMPLAINT"), want: billing.Paid, reversal: billing.Disputed},
		{name: "held as refunded", status: "COMPLETED", payment: "PENDING", change: reason("REFUNDED"), want: billing.Paid, reversal: billing.Refunded},
		{name: "declined", status: "COMPLETED", payment: "DECLINED", want: billing.Failed},
		{name: "failed", status: "COMPLETED", payment: "FAILED", want: billing.Failed},
		{name: "new payment status", status: "COMPLETED", payment: "LOST", fails: true},
		{name: "disputed", status: "COMPLETED", payment: "COMPLETED", dispute: "UNDER_PAYPAL_REVIEW", want: billing.Paid, reversal: billing.Disputed},
		{name: "dispute won", status: "COMPLETED", payment: "COMPLETED", dispute: "RESOLVED", outcome: "RESOLVED_SELLER_FAVOUR", want: billing.Paid},
		{name: "dispute lost", status: "COMPLETED", payment: "COMPLETED", dispute: "RESOLVED", outcome: "RESOLVED_BUYER_FAVOUR", want: billing.Paid, reversal: billing.Refunded},
		{
			name: "paid to somebody else", status: "COMPLETED", payment: "COMPLETED", want: billing.Paid, problem: true,
			change: func(o object) { unit(o)["payee"] = object{"merchant_id": "SOMEONE"} },
		},
		{name: "only authorized", status: "APPROVED", want: billing.Approved, problem: true, change: func(o object) { o["intent"] = "AUTHORIZE" }},
		{name: "two parts", status: "APPROVED", want: billing.Waiting, problem: true, change: func(o object) { o["purchase_units"] = []object{{}, {}} }},
		{name: "odd amount", status: "APPROVED", fails: true, change: func(o object) { unit(o)["amount"] = money{"USD", "5,99"} }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			ref, p := start(t, f, "")
			p.status, p.payment, p.dispute, p.outcome, p.change, p.paidAt = c.status, c.payment, c.dispute, c.outcome, c.change, paidAt
			got, err := f.paypal.Read(t.Context(), ref)
			if (err != nil) != c.fails || got.Status != c.want || got.Reversal != c.reversal || (got.Problem != "") != c.problem {
				t.Errorf("Read() = %+v, %v; want %+v", got, err, c)
			}
		})
	}
}

func TestDecisiveCapture(t *testing.T) {
	for want, statuses := range map[string][]string{
		"1": {"DECLINED", "COMPLETED"}, "0": {"COMPLETED", "DECLINED"}, "2": {"DECLINED", "FAILED", "DECLINED"},
	} {
		var captures []capture
		for i, s := range statuses {
			captures = append(captures, capture{ID: fmt.Sprint(i), Status: s})
		}
		if got := decisive(captures); got.ID != want {
			t.Errorf("decisive(%v) = %s, want %s", statuses, got.ID, want)
		}
	}
}

func TestReadSubscription(t *testing.T) {
	t.Parallel()
	paidAt := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	info := func(key string, value any) func(object) {
		return func(o object) { o["billing_info"].(object)[key] = value }
	}
	set := func(key string, value any) func(object) { return func(o object) { o[key] = value } }
	for _, c := range []struct {
		name            string
		status, payment string
		change          func(object)
		want            billing.Status
		reversal        billing.Reversal
		renews          bool
		problem         bool
		fails           bool
	}{
		{name: "not approved", status: "APPROVAL_PENDING", want: billing.Waiting},
		{name: "approved", status: "APPROVED", want: billing.Waiting},
		{name: "not charged yet", status: "ACTIVE", want: billing.Pending},
		{name: "paid", status: "ACTIVE", payment: "COMPLETED", want: billing.Paid, renews: true},
		{name: "payment held", status: "ACTIVE", payment: "PENDING", want: billing.Pending, renews: true},
		{name: "refunded", status: "ACTIVE", payment: "REFUNDED", want: billing.Paid, reversal: billing.Refunded, renews: true},
		{name: "renewal failed", status: "ACTIVE", payment: "COMPLETED", change: info("failed_payments_count", 1), want: billing.PastDue},
		{name: "suspended", status: "SUSPENDED", payment: "COMPLETED", want: billing.PastDue},
		{name: "cancelled", status: "CANCELLED", payment: "COMPLETED", want: billing.Canceled},
		{name: "expired", status: "EXPIRED", payment: "COMPLETED", want: billing.Canceled},
		{name: "cancelled before paying", status: "CANCELLED", want: billing.Canceled},
		{name: "new status", status: "ASLEEP", fails: true},
		{name: "new payment status", status: "ACTIVE", payment: "LOST", fails: true, want: billing.Paid, renews: true},
		{name: "cheaper terms", status: "ACTIVE", payment: "COMPLETED", change: set("plan_overridden", true), want: billing.Paid, renews: true, problem: true},
		{name: "two at once", status: "ACTIVE", payment: "COMPLETED", change: set("quantity", "2"), want: billing.Paid, renews: true, problem: true},
		{name: "odd amount", status: "ACTIVE", payment: "COMPLETED", change: info("last_payment", object{"time": paidAt}), fails: true},
		{
			name: "payment not listed", status: "ACTIVE", payment: "COMPLETED", want: billing.Pending, renews: true,
			change: info("last_payment", object{"time": paidAt.AddDate(1, 0, 0), "amount": money{"USD", "5.99"}}),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t)
			ref, p := start(t, f, testPlan)
			p.status, p.payment, p.change, p.paidAt = c.status, c.payment, c.change, paidAt
			got, err := f.paypal.Read(t.Context(), ref)
			if (err != nil) != c.fails || got.Status != c.want || got.Reversal != c.reversal ||
				(got.Problem != "") != c.problem || got.RenewsAt.IsZero() == c.renews {
				t.Errorf("Read() = %+v, %v; want %+v", got, err, c)
			}
		})
	}
}

// Every request that a read depends on can fail, and none of them may look like a paid sale.
func TestReadFailsWithAnyRequest(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/v1/customer/disputes", "/v1/customer/disputes/", "/v1/billing/subscriptions/I-BW452GLL00001/transactions"} {
		f := newFake(t)
		ref, p := start(t, f, testPlan)
		p.status, p.payment, p.paidAt, p.dispute = "ACTIVE", "COMPLETED", time.Now(), "RESOLVED"
		f.answers[path] = func(w http.ResponseWriter) { refuse(w, http.StatusForbidden, "NOT_AUTHORIZED") }
		if _, err := f.paypal.Read(t.Context(), ref); err == nil || errors.Is(err, billing.ErrUnknownPayment) {
			t.Errorf("%s refused: Read() = %v, want an error", path, err)
		}
	}
}

func TestCapture(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ref, p := start(t, f, "")
	p.status = "APPROVED" // The bank refuses.
	if err := f.paypal.Capture(t.Context(), ref); err != nil {
		t.Errorf("refused by the bank: %v, want the state to tell", err)
	}
	f.SetDown(true)
	if err := f.paypal.Capture(t.Context(), ref); err == nil {
		t.Error("no error although PayPal is down")
	}
	if err := f.paypal.Capture(t.Context(), billing.Ref{ID: "I-1", Recurring: true}); err != nil {
		t.Errorf("subscription: %v, want nothing to do", err)
	}
}

func TestCancel(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ref, p := start(t, f, testPlan)
	p.status = "SUSPENDED" // A renewal failed. PayPal would try again.
	if err := f.paypal.Cancel(t.Context(), ref); err != nil || p.status != "CANCELLED" {
		t.Errorf("Cancel() = %v, status %s", err, p.status)
	}
	f.SetDown(true)
	if err := f.paypal.Cancel(t.Context(), ref); err == nil {
		t.Error("no error although PayPal is down")
	}
	if err := f.paypal.Cancel(t.Context(), billing.Ref{ID: "5O1"}); err != nil {
		t.Errorf("single payment: %v, want nothing to do", err)
	}
}

// PayPal documents no way to close a page, so nothing may be asked of it.
func TestCloseAsksNothing(t *testing.T) {
	t.Parallel()
	for _, plan := range []string{"", testPlan} {
		f := newFake(t)
		ref, p := start(t, f, plan)
		before, status := len(f.requests), p.status
		if err := f.paypal.Close(t.Context(), ref); err != nil || p.status != status || len(f.requests) != before {
			t.Errorf("Close() = %v, status %s after %d requests; want nothing to happen", err, p.status, len(f.requests)-before)
		}
	}
}

func TestCheckoutRefusals(t *testing.T) {
	t.Parallel()
	links := func(id, href, rel string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) {
			reply(w, http.StatusCreated, object{"id": id, "links": []object{{"href": href, "rel": rel}}})
		}
	}
	const page = "https://www.paypal.com/checkoutnow?token=1"
	for name, answer := range map[string]func(http.ResponseWriter){
		"no page":      links("ABC", page, "self"),
		"foreign page": links("ABC", "https://paypal.com.evil.example/", "payer-action"),
		"plain page":   links("ABC", "http://www.paypal.com/", "payer-action"),
		"odd ID":       links("../../x", page, "payer-action"),
		"no JSON":      func(w http.ResponseWriter) { _, _ = w.Write([]byte("<html>")) },
		"too long":     func(w http.ResponseWriter) { _, _ = w.Write([]byte(strings.Repeat(" ", maxAnswerBytes+1))) },
		"cut off":      func(w http.ResponseWriter) { w.Header().Set("Content-Length", "100"); _, _ = w.Write([]byte("{")) },
		"redirect": func(w http.ResponseWriter) {
			w.Header().Set("Location", "https://evil.example/")
			w.WriteHeader(http.StatusTemporaryRedirect)
		},
	} {
		f := newFake(t)
		f.answers["/v2/checkout/orders"] = answer
		if got, err := f.paypal.Checkout(t.Context(), testOrder("")); err == nil {
			t.Errorf("%s: Checkout() = %+v, want an error", name, got)
		}
	}
	o := testOrder("")
	o.Price.Currency = "XAU"
	if _, err := newFake(t).paypal.Checkout(t.Context(), o); !errors.Is(err, billing.ErrUnsupported) {
		t.Errorf("gold: %v, want ErrUnsupported", err)
	}
}

func TestVerifyRefusals(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	body := []byte(`{"id":"WH-1","event_type":"X"}`)
	check := func(name string, header http.Header, body []byte) {
		t.Helper()
		if _, err := f.paypal.Verify(t.Context(), header, body); !errors.Is(err, billing.ErrForged) {
			t.Errorf("%s: %v, want ErrForged", name, err)
		}
	}
	for _, address := range []string{
		"http://api.paypal.com/cert", "https://api.paypal.com.evil.example/cert", "https://evilpaypal.com/cert",
		"https://api.paypal.com:8443/cert", "https://x@api.paypal.com/cert", "https://169.254.169.254/", "file:///etc/passwd", "%",
	} {
		h := signed(body)
		h.Set("PAYPAL-CERT-URL", address)
		check(address, h, body)
	}
	for _, h := range signatureHeaders {
		header := signed(body)
		header.Set(h.name, strings.Repeat("x", h.max+1))
		check("long "+h.name, header, body)
	}
	for _, body := range []string{`{}`, `[]`, `{"id":"` + strings.Repeat("x", 256) + `"}`, `{"id":"1"},"webhook_id":"x"`} {
		check(body[:2], signed([]byte(body)), []byte(body))
	}
	const route = "POST /v1/notifications/verify-webhook-signature"
	if n := f.requested(route); n != 0 {
		t.Errorf("asked PayPal %d times about obvious forgeries", n)
	}

	f.answers["/v1/notifications"] = func(w http.ResponseWriter) { refuse(w, http.StatusBadRequest, "VALIDATION_ERROR") }
	check("not readable for PayPal", signed(body), body)
	f.answers["/v1/notifications"] = func(w http.ResponseWriter) { reply(w, http.StatusOK, object{}) }
	check("no verdict", signed(body), body)
	f.SetDown(true)
	if _, err := f.paypal.Verify(t.Context(), signed(body), body); err == nil || errors.Is(err, billing.ErrForged) {
		t.Errorf("PayPal down: %v, want an error that is not ErrForged", err)
	}
	for range maxVerifying {
		f.paypal.verifying <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := f.paypal.Verify(ctx, signed(body), body); !errors.Is(err, context.Canceled) {
		t.Errorf("while too many are checked: %v, want to wait until the request ends", err)
	}
}

func TestHints(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	for name, c := range map[string]struct {
		body string
		want billing.Hint
	}{
		"plan":            {`"event_type":"BILLING.PLAN.CREATED","resource":{"id":"P-1"}`, billing.Hint{}},
		"subscription":    {`"event_type":"BILLING.SUBSCRIPTION.CREATED","resource":{"id":"I-1","custom_id":"c"}`, billing.Hint{Ref: "I-1", Checkout: "c"}},
		"sale":            {`"event_type":"PAYMENT.SALE.COMPLETED","resource":{"id":"S","billing_agreement_id":"I-1","custom":"c"}`, billing.Hint{Ref: "I-1", Checkout: "c"}},
		"order":           {`"event_type":"CHECKOUT.ORDER.APPROVED","resource":{"id":"O"}`, billing.Hint{Ref: "O"}},
		"empty dispute":   {`"event_type":"CUSTOMER.DISPUTE.CREATED","resource":{}`, billing.Hint{}},
		"dangerous IDs":   {`"event_type":"BILLING.SUBSCRIPTION.CREATED","resource":{"id":"../x","custom_id":"a\u0000"}`, billing.Hint{}},
		"without details": {`"event_type":"CHECKOUT.ORDER.APPROVED"`, billing.Hint{}},
	} {
		body := []byte(`{"id":"WH-1",` + c.body + `}`)
		event, err := f.paypal.Verify(t.Context(), signed(body), body)
		if err != nil || event.ID != "WH-1" || event.Hint != c.want {
			t.Errorf("%s: %+v, %v; want %+v", name, event, err, c.want)
		}
	}
}

func TestTokens(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	ref, _ := start(t, f, "")
	read := func() error {
		_, err := f.paypal.Read(t.Context(), ref)
		return err
	}
	if err := read(); err != nil || f.requested("POST /v1/oauth2/token") != 1 {
		t.Errorf("%v after %d tokens, want one token for both requests", err, f.requested("POST /v1/oauth2/token"))
	}
	f.paypal.token.Expiry = time.Now().Add(time.Second)
	if err := read(); err != nil || f.requested("POST /v1/oauth2/token") != 2 {
		t.Errorf("%v: an old token was not replaced", err)
	}
	f.tokens++ // PayPal withdraws the token.
	if err := read(); err != nil {
		t.Errorf("after a withdrawn token: %v", err)
	}
	f.answers["/v2"] = func(w http.ResponseWriter) { refuse(w, http.StatusUnauthorized, "AUTHENTICATION_FAILURE") }
	before := f.requested("GET /v2/checkout/orders/" + ref.ID)
	if err := read(); err == nil || f.requested("GET /v2/checkout/orders/"+ref.ID)-before != 2 {
		t.Errorf("%v: want exactly one more try", err)
	}

	f.paypal.token, f.paypal.cfg.ClientSecret = nil, "s3cret-value"
	if err := read(); err == nil || strings.Contains(err.Error(), "s3cret-value") || !strings.Contains(err.Error(), "401") {
		t.Errorf("wrong secret: %v, want the status and no secret", err)
	}
	f.server.Close()
	if err := read(); err == nil || strings.Contains(err.Error(), "s3cret-value") {
		t.Errorf("unreachable: %v", err)
	}
	f.paypal.token = nil
	f.paypal.base = "http://127.0.0.1:1"
	if err := read(); err == nil {
		t.Error("no error without a server")
	}
}

func TestBrokenRequests(t *testing.T) {
	p, err := New(Config{ClientID: "a", ClientSecret: "b", WebhookID: "c", MerchantID: "d"})
	if err != nil {
		t.Fatal(err)
	}
	f := newFake(t)
	if err := f.paypal.call(t.Context(), http.MethodPost, "/", "", func() {}, nil); err == nil {
		t.Error("encoded a function")
	}
	if _, err := f.paypal.accessToken(t.Context()); err != nil {
		t.Fatal(err)
	}
	p.token, p.base = f.paypal.token, "http://a b"
	if err := p.call(t.Context(), http.MethodGet, "/", "", nil, nil); err == nil {
		t.Error("used a broken address")
	}
	p.base = "http://127.0.0.1:1"
	if err := p.call(t.Context(), http.MethodGet, "/", "", nil, nil); err == nil {
		t.Error("no error without a server")
	}
}

func TestMoney(t *testing.T) {
	for _, c := range []struct {
		minor    int64
		currency string
		value    string
	}{
		{599, "USD", "5.99"}, {5, "EUR", "0.05"}, {100000, "PHP", "1000.00"}, {500, "JPY", "500"}, {150000, "HUF", "1500"},
	} {
		m := billing.Money{Minor: c.minor, Currency: c.currency}
		if got, err := formatAmount(m); err != nil || got != c.value {
			t.Errorf("formatAmount(%v) = %q, %v, want %q", m, got, err, c.value)
		}
		if got, err := (money{c.currency, c.value}).parse(); err != nil || got != m {
			t.Errorf("parse(%q) = %v, %v, want %v", c.value, got, err, m)
		}
	}
	for value, want := range map[string]int64{"5": 500, "5.9": 590, "30.00": 3000} {
		if got, err := (money{"USD", value}).parse(); err != nil || got.Minor != want {
			t.Errorf("parse(%q) = %v, %v, want %d", value, got, err, want)
		}
	}
	for _, m := range []money{{"USD", ""}, {"USD", "-5.00"}, {"USD", "+5"}, {"USD", "5.999"}, {"USD", "1e3"}, {"JPY", "5.0"}, {"XAU", "5"}, {"USD", "99999999999999999999"}} {
		if got, err := m.parse(); err == nil {
			t.Errorf("parse(%+v) = %v, want an error", m, got)
		}
	}
	for _, m := range []billing.Money{{Minor: 599, Currency: "HUF"}, {Minor: 599, Currency: "BTC"}} {
		if _, err := formatAmount(m); !errors.Is(err, billing.ErrUnsupported) {
			t.Errorf("formatAmount(%v): %v, want ErrUnsupported", m, err)
		}
	}
}
