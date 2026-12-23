package paypal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/billing"
	"github.com/dobizz/imperyalismo/server/internal/billing/billingtest"
)

const (
	testPlan     = "P-5ML4271244454362WXNWU5NQ"
	testMerchant = "QDGTZ7B92B9QT"
	testWebhook  = "0NH55953DH663215D"
)

// fakePayPal is a local server that speaks as much of PayPal's API as the adapter uses, built from
// the documented messages. It checks what the adapter sends as strictly as the documentation allows.
type fakePayPal struct {
	t      *testing.T
	server *httptest.Server
	paypal *PayPal

	mu       sync.Mutex
	down     bool
	n        int
	tokens   int               // tokens given out; only the newest works
	requests map[string]int    // by method and first parts of the path
	ids      map[string]string // PayPal-Request-Id to payment
	payments map[string]*fakePayment
	// answer, if set, replaces the next answers to a path prefix.
	answers map[string]func(w http.ResponseWriter)
}

type fakePayment struct {
	recurring bool
	customID  string
	status    string // of the order or subscription
	payment   string // status of the capture or transaction, or empty
	next      string // what capturing the order leads to; empty means that the bank refuses
	paidAt    time.Time
	price     money
	dispute   string // dispute state
	outcome   string
	change    func(answer object) // last touch on the answer
}

func newFake(t *testing.T) *fakePayPal {
	f := &fakePayPal{
		t: t, requests: map[string]int{}, ids: map[string]string{}, payments: map[string]*fakePayment{},
		answers: map[string]func(http.ResponseWriter){},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	var err error
	f.paypal, err = New(Config{ClientID: "client", ClientSecret: "made-up", WebhookID: testWebhook, MerchantID: testMerchant})
	if err != nil {
		t.Fatal(err)
	}
	f.paypal.base = f.server.URL
	return f
}

func (f *fakePayPal) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Error(err)
	}
	f.requests[r.Method+" "+r.URL.Path]++
	if f.down {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	for prefix, answer := range f.answers {
		if strings.HasPrefix(r.URL.Path, prefix) {
			answer(w)
			return
		}
	}
	if r.URL.Path == "/v1/oauth2/token" {
		if id, key, _ := r.BasicAuth(); id != "client" || key != "made-up" || string(body) != "grant_type=client_credentials" {
			refuse(w, http.StatusUnauthorized, "invalid_client")
			return
		}
		f.tokens++
		reply(w, http.StatusOK, object{"access_token": fmt.Sprint("A21AA", f.tokens), "token_type": "Bearer", "expires_in": 31668})
		return
	}
	if r.Header.Get("Authorization") != fmt.Sprint("Bearer A21AA", f.tokens) {
		refuse(w, http.StatusUnauthorized, "AUTHENTICATION_FAILURE")
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	last := parts[len(parts)-1]
	switch route := r.Method + " " + r.URL.Path; {
	case route == "POST /v1/billing/subscriptions", route == "POST /v2/checkout/orders":
		f.create(w, r, body)
	case strings.HasPrefix(route, "GET /v1/billing/subscriptions/") && last == "transactions":
		f.transactions(w, r, parts[3])
	case strings.HasPrefix(route, "POST /v1/billing/subscriptions/") && last == "cancel":
		f.cancel(w, parts[3], body)
	case strings.HasPrefix(route, "GET /v1/billing/subscriptions/"):
		f.read(w, last, true)
	case strings.HasPrefix(route, "POST /v2/checkout/orders/") && last == "capture":
		f.capture(w, parts[3])
	case strings.HasPrefix(route, "GET /v2/checkout/orders/"):
		f.read(w, last, false)
	case route == "GET /v1/customer/disputes":
		f.disputes(w, r.URL.Query().Get("disputed_transaction_id"))
	case strings.HasPrefix(route, "GET /v1/customer/disputes/"):
		reply(w, http.StatusOK, object{"dispute_id": last, "dispute_outcome": object{"outcome_code": f.payments[strings.TrimPrefix(last, "PP-D-")].outcome}})
	case route == "POST /v1/notifications/verify-webhook-signature":
		f.verify(w, body)
	default:
		f.t.Errorf("unexpected request %s", route)
		refuse(w, http.StatusNotFound, "RESOURCE_NOT_FOUND")
	}
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status int, issue string) {
	reply(w, status, object{"name": "SOME_ERROR", "message": "m", "debug_id": "b1d1f06c7246c", "details": []object{{"issue": issue}}})
}

func (f *fakePayPal) create(w http.ResponseWriter, r *http.Request, body []byte) {
	type experience struct {
		ReturnURL string `json:"return_url"`
		CancelURL string `json:"cancel_url"`
		Action    string `json:"user_action"`
	}
	var in struct {
		PlanID   string     `json:"plan_id"`
		CustomID string     `json:"custom_id"`
		Context  experience `json:"application_context"`

		Intent string `json:"intent"`
		Units  []struct {
			CustomID string `json:"custom_id"`
			Amount   money  `json:"amount"`
		} `json:"purchase_units"`
		Source struct {
			PayPal struct {
				Context experience `json:"experience_context"`
			} `json:"paypal"`
		} `json:"payment_source"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		f.t.Error(err)
	}
	p := &fakePayment{recurring: strings.HasSuffix(r.URL.Path, "subscriptions")}
	context := in.Context
	if p.recurring {
		p.customID, p.status, p.price = in.CustomID, "APPROVAL_PENDING", money{"USD", "5.99"}
		if in.PlanID != testPlan || context.Action != "SUBSCRIBE_NOW" {
			refuse(w, http.StatusUnprocessableEntity, "INVALID_PLAN")
			return
		}
	} else {
		context = in.Source.PayPal.Context
		if in.Intent != "CAPTURE" || len(in.Units) != 1 || context.Action != "PAY_NOW" {
			refuse(w, http.StatusBadRequest, "INVALID_REQUEST")
			return
		}
		p.customID, p.status, p.price = in.Units[0].CustomID, "PAYER_ACTION_REQUIRED", in.Units[0].Amount
	}
	request := r.Header.Get("PayPal-Request-Id")
	if request == "" || len(request) > 38 || p.customID == "" || len(p.customID) > 127 || context.ReturnURL == "" || context.CancelURL == "" {
		refuse(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	id, known := f.ids[request]
	if !known {
		f.n++
		id = fmt.Sprintf("5O190127TN%05dT", f.n)
		if p.recurring {
			id = fmt.Sprintf("I-BW452GLL%05d", f.n)
		}
		f.ids[request], f.payments[id] = id, p
	}
	self := object{"href": f.server.URL + r.URL.Path + "/" + id, "rel": "self", "method": "GET"}
	approve := object{"href": "https://www.sandbox.paypal.com/checkoutnow?token=" + id, "rel": "payer-action", "method": "GET"}
	if p.recurring {
		approve = object{"href": "https://www.sandbox.paypal.com/webapps/billing/subscriptions?ba_token=BA-2M539689T3856352J", "rel": "approve", "method": "GET"}
	}
	reply(w, http.StatusCreated, object{"id": id, "status": p.status, "links": []object{self, approve}})
}

func (f *fakePayPal) read(w http.ResponseWriter, id string, recurring bool) {
	p := f.payments[id]
	if p == nil || p.recurring != recurring {
		refuse(w, http.StatusNotFound, "INVALID_RESOURCE_ID")
		return
	}
	var answer object
	if recurring {
		info := object{"outstanding_balance": money{"USD", "0.00"}, "failed_payments_count": 0}
		if p.payment != "" {
			info["last_payment"] = object{"amount": p.price, "time": p.paidAt}
			if p.status == "ACTIVE" {
				info["next_billing_time"] = p.paidAt.AddDate(0, 1, 0)
			}
		}
		answer = object{
			"id": id, "status": p.status, "plan_id": testPlan, "plan_overridden": false, "quantity": "1",
			"custom_id": p.customID, "billing_info": info,
			"subscriber": object{"email_address": "customer@example.com", "payer_id": "2J6QB8YJQSJRJ"},
		}
	} else {
		unit := object{
			"reference_id": "default", "custom_id": p.customID, "amount": p.price,
			"payee": object{"email_address": "seller@example.com", "merchant_id": testMerchant},
		}
		if p.payment != "" {
			unit["payments"] = object{"captures": []object{{
				"id": "CAP" + id, "status": p.payment, "amount": p.price, "final_capture": true,
				"custom_id": p.customID, "create_time": p.paidAt, "update_time": p.paidAt,
			}}}
		}
		answer = object{"id": id, "intent": "CAPTURE", "status": p.status, "purchase_units": []object{unit}}
	}
	if p.change != nil {
		p.change(answer)
	}
	reply(w, http.StatusOK, answer)
}

func (f *fakePayPal) capture(w http.ResponseWriter, id string) {
	p := f.payments[id]
	if p.status != "APPROVED" || p.next == "" {
		refuse(w, http.StatusUnprocessableEntity, "SOME_REASON")
		return
	}
	p.status, p.payment = "COMPLETED", p.next
	reply(w, http.StatusCreated, object{"id": id, "status": p.status})
}

func (f *fakePayPal) cancel(w http.ResponseWriter, id string, body []byte) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &in); err != nil || in.Reason == "" || len(in.Reason) > 128 {
		refuse(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	p := f.payments[id]
	if p.status != "ACTIVE" && p.status != "SUSPENDED" {
		refuse(w, http.StatusUnprocessableEntity, "SUBSCRIPTION_STATUS_INVALID")
		return
	}
	p.status = "CANCELLED"
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakePayPal) transactions(w http.ResponseWriter, r *http.Request, id string) {
	p := f.payments[id]
	start, startErr := time.Parse(time.RFC3339, r.URL.Query().Get("start_time"))
	end, endErr := time.Parse(time.RFC3339, r.URL.Query().Get("end_time"))
	if startErr != nil || endErr != nil {
		refuse(w, http.StatusBadRequest, "INVALID_REQUEST")
		return
	}
	list := []object{}
	add := func(id, status string, at time.Time) {
		if at.After(start) && at.Before(end) {
			list = append(list, object{"id": id, "status": status, "time": at, "amount_with_breakdown": object{"gross_amount": p.price}})
		}
	}
	add("OLD"+id, "COMPLETED", p.paidAt.Add(-23*time.Hour))
	add("REFUSED"+id, "DECLINED", p.paidAt)
	add("CAP"+id, p.payment, p.paidAt)
	add("ANCIENT"+id, "REFUNDED", p.paidAt.AddDate(0, -1, 0))
	reply(w, http.StatusOK, object{"transactions": list})
}

func (f *fakePayPal) disputes(w http.ResponseWriter, transaction string) {
	id := strings.TrimPrefix(transaction, "CAP")
	items := []object{}
	if p := f.payments[id]; p != nil && p.dispute != "" {
		items = append(items, object{"dispute_id": "PP-D-" + id, "dispute_state": p.dispute, "status": "OPEN"})
	}
	reply(w, http.StatusOK, object{"items": items})
}

// verify accepts only a body that is the same byte for byte.
func (f *fakePayPal) verify(w http.ResponseWriter, body []byte) {
	var in struct {
		Algo    string          `json:"auth_algo"`
		CertURL string          `json:"cert_url"`
		ID      string          `json:"transmission_id"`
		Sig     string          `json:"transmission_sig"`
		Time    string          `json:"transmission_time"`
		Webhook string          `json:"webhook_id"`
		Event   json.RawMessage `json:"webhook_event"`
	}
	if err := json.Unmarshal(body, &in); err != nil {
		f.t.Errorf("verify: %v", err)
	}
	status := "FAILURE"
	if in.Algo == "SHA256withRSA" && in.Webhook == testWebhook && in.Sig == signature(in.ID, in.Time, in.Event) {
		status = "SUCCESS"
	}
	reply(w, http.StatusOK, object{"verification_status": status})
}

func signature(id, at string, body []byte) string {
	sum := sha256.Sum256(append([]byte("only PayPal knows this|"+id+"|"+at+"|"), body...))
	return hex.EncodeToString(sum[:])
}

func (f *fakePayPal) requested(route string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests[route]
}

func (f *fakePayPal) Provider() billing.Provider { return f.paypal }

func (f *fakePayPal) Plan() string { return testPlan }

func (f *fakePayPal) SetDown(down bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.down = down
}

func (f *fakePayPal) Do(ref billing.Ref, what billingtest.Happening, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.payments[ref.ID]
	pay := func(result string) {
		p.paidAt = at
		switch {
		case p.recurring:
			p.status, p.payment = "ACTIVE", result
		case p.payment != "":
			p.payment = result
		default:
			p.status, p.next = "APPROVED", result
		}
	}
	switch what {
	case billingtest.Hold:
		pay("PENDING")
	case billingtest.Pay:
		pay("COMPLETED")
	case billingtest.PayTooLittle:
		p.price.Value = "5.98"
		pay("COMPLETED")
	case billingtest.Lapse:
		p.status = "VOIDED"
		if p.recurring {
			p.status = "CANCELLED"
		}
	case billingtest.GiveBack:
		p.payment = "REFUNDED"
	case billingtest.Dispute:
		p.dispute = "REQUIRED_ACTION"
	}
}

// Notification sends the event types that PayPal documents, with only the fields that matter plus
// some that must not reach the database.
func (f *fakePayPal) Notification(ref billing.Ref, after billingtest.Happening) (http.Header, []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	p := f.payments[ref.ID]
	payer := object{"email_address": "customer@example.com"}
	sale := object{"id": "CAP" + ref.ID, "billing_agreement_id": ref.ID, "custom": p.customID, "payer": payer}
	var kind string
	var resource object
	switch {
	case after == billingtest.Dispute:
		kind = "CUSTOMER.DISPUTE.CREATED"
		resource = object{"dispute_id": "PP-D-1", "disputed_transactions": []object{{"seller_transaction_id": "CAP" + ref.ID, "custom": p.customID}}}
	case p.recurring && after == billingtest.GiveBack:
		kind, resource = "PAYMENT.SALE.REFUNDED", sale
	case p.recurring && after == billingtest.Pay:
		kind, resource = "PAYMENT.SALE.COMPLETED", sale
	case p.recurring:
		kind, resource = "BILLING.SUBSCRIPTION.UPDATED", object{"id": ref.ID, "custom_id": p.customID, "subscriber": payer}
	case after == billingtest.GiveBack: // The resource is the refund, which does not name the order.
		kind, resource = "PAYMENT.CAPTURE.REFUNDED", object{"id": "1JU08902781691411", "custom_id": p.customID, "payer": payer}
	case after == billingtest.Lapse:
		kind, resource = "CHECKOUT.PAYMENT-APPROVAL.REVERSED", object{"order_id": ref.ID, "purchase_units": []object{{"custom_id": p.customID}}}
	case p.payment != "":
		kind = "PAYMENT.CAPTURE.COMPLETED"
		resource = object{"id": "CAP" + ref.ID, "supplementary_data": object{"related_ids": object{"order_id": ref.ID}}}
	default:
		kind, resource = "CHECKOUT.ORDER.APPROVED", object{"id": ref.ID, "purchase_units": []object{{"custom_id": p.customID}}, "payer": payer}
	}
	encoded, err := json.Marshal(resource)
	if err != nil {
		f.t.Error(err)
	}
	// Spaces and characters that Go would write differently, to prove that the bytes stay the same.
	body := fmt.Appendf(nil, `{"id":"WH-%d",  "event_type":%q, "summary":"Payment <completed> for $ 5.99 USD & more \u00e9", "resource":%s}`, f.n, kind, encoded)
	return signed(body), body
}

func signed(body []byte) http.Header {
	const id, at = "db49fb10-1343-11ef-ac58-e32457403f67", "2024-05-16T05:19:23Z"
	h := http.Header{}
	h.Set("PAYPAL-AUTH-ALGO", "SHA256withRSA")
	h.Set("PAYPAL-CERT-URL", "https://api.sandbox.paypal.com/v1/notifications/certs/CERT-360caa42-fca2a594-ab66f33d")
	h.Set("PAYPAL-TRANSMISSION-ID", id)
	h.Set("PAYPAL-TRANSMISSION-TIME", at)
	h.Set("PAYPAL-TRANSMISSION-SIG", signature(id, at, body))
	return h
}
