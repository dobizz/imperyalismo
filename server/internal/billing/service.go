package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

var (
	// ErrNotForSale reports a product that does not exist, is retired or is not sold by the provider.
	ErrNotForSale = errors.New("not for sale")
	// ErrAlreadyOwned reports a product that the player already pays for or has for ever.
	ErrAlreadyOwned = errors.New("already owned")
	// ErrPending reports a product for which a payment of the player is on its way.
	ErrPending = errors.New("a payment for it is pending")
	// ErrCovered reports a product that would give nothing more now, because other sales give all of it.
	ErrCovered = errors.New("the player has all of it already")
	// ErrClosed reports that no provider is configured, so nothing can be sold.
	ErrClosed = errors.New("payments are off")
	// ErrNotCancelled reports a subscription that the provider still calls live after we cancelled it.
	ErrNotCancelled = errors.New("the provider did not cancel the subscription")
	// ErrUnknownProvider reports a provider that is not configured.
	ErrUnknownProvider = errors.New("unknown payment provider")
)

const (
	// reuseFor is how long a player who tries again gets the same payment page.
	reuseFor = time.Hour
	// retryAfter is when unfinished work may be taken up by someone else. It is longer than any
	// attempt can take.
	retryAfter = 10 * time.Minute
	// maxReads limits how often one attempt starts over because someone else was faster.
	maxReads = 6
)

// Config is what a Service needs.
type Config struct {
	Store     *store.Store
	Catalogue Catalogue
	Providers []Provider
	// PublicURL is the address of the game in the browser, without a slash at the end.
	PublicURL string
	Logger    *slog.Logger
	// Now returns the time. It defaults to time.Now.
	Now func() time.Time
}

// Service sells products. It is safe for concurrent use, also by several servers on one database.
type Service struct {
	Config
	providers map[string]Provider
}

// NewService returns a Service. It fails if the catalogue asks something of a provider that it
// cannot do.
func NewService(cfg Config) (*Service, error) {
	s := &Service{Config: cfg, providers: make(map[string]Provider, len(cfg.Providers))}
	if s.Now == nil {
		s.Now = time.Now
	}
	for _, p := range cfg.Providers {
		s.providers[p.Name()] = p
	}
	for _, product := range cfg.Catalogue.products {
		for name := range product.Providers {
			p, ok := s.providers[name]
			if !ok {
				continue // A provider that is switched off sells nothing.
			}
			if can := p.Capabilities(); product.Recurring && !can.Recurring || !product.Recurring && !can.Single {
				return nil, fmt.Errorf("product %q at provider %q: %w", product.Key, name, ErrUnsupported)
			}
		}
	}
	return s, nil
}

// Start begins a sale and returns the page where the player pays.
func (s *Service) Start(ctx context.Context, user store.UserID, provider, product string) (url string, err error) {
	if !s.Open() {
		return "", ErrClosed
	}
	p, ok := s.providers[provider]
	if !ok {
		return "", ErrNotForSale
	}
	item, ok := s.Catalogue.products[product]
	plan, sold := item.Providers[provider]
	if !ok || !sold || item.Retired {
		return "", ErrNotForSale
	}
	now := s.Now()
	account, err := s.account(ctx, user, now)
	if err != nil {
		return "", err
	}
	if _, err := account.obstacle(item, now); err != nil {
		return "", err
	}
	c := store.Checkout{
		User: user, Provider: provider, Product: product, Plan: plan,
		AmountMinor: item.Price.Minor, Currency: item.Price.Currency,
	}
	if open, err := s.Store.ReusableCheckout(ctx, c, now.Add(-reuseFor)); err == nil {
		return open.ApproveURL, nil
	} else if !errors.Is(err, store.ErrNotFound) {
		return "", err
	}
	// Stored first, so that a payment can be matched even if we stop before the provider answers.
	c, err = s.Store.CreateCheckout(ctx, c, now, now.Add(patience(0)))
	if err != nil {
		return "", err
	}
	back := s.PublicURL + "/store?checkout=" + c.ID
	started, err := p.Checkout(ctx, Order{
		Checkout: c.ID, Title: item.Title, Price: item.Price, Plan: plan,
		ReturnURL: back + "&result=returned", CancelURL: back + "&result=cancelled",
	})
	if err != nil {
		return "", fmt.Errorf("start checkout at %s: %w", provider, err)
	}
	if err := s.Store.AttachCheckout(ctx, c.ID, started.Ref, started.URL); err != nil {
		return "", err
	}
	return started.URL, nil
}

// Cancel stops a subscription of the player from ever charging again. What was paid for stays. The ID is that of the checkout.
// It returns store.ErrNotFound unless the player has such a subscription, and succeeds if it was cancelled before.
func (s *Service) Cancel(ctx context.Context, user store.UserID, checkout string) error {
	if !uuid.MatchString(checkout) {
		return store.ErrNotFound
	}
	c, err := s.Store.Checkout(ctx, checkout)
	if err != nil {
		return err
	}
	if c.User != user || c.Plan == "" || c.Ref == "" {
		return store.ErrNotFound
	}
	p, ok := s.providers[c.Provider]
	if !ok {
		return ErrClosed
	}
	ref := Ref{ID: c.Ref, Recurring: true}
	if err := p.Cancel(ctx, ref); err != nil {
		return fmt.Errorf("cancel checkout %s at %s: %w", c.ID, p.Name(), err)
	}
	// Nobody may be told that a subscription is cancelled which goes on charging.
	state, err := s.read(ctx, p, c)
	if err != nil {
		return fmt.Errorf("read checkout %s from %s: %w", c.ID, p.Name(), err)
	}
	switch state.Status {
	case Paid, PastDue, Pending:
		return fmt.Errorf("checkout %s: %w", c.ID, ErrNotCancelled)
	}
	s.Logger.InfoContext(ctx, "subscription cancelled by the player", "provider", p.Name(), "checkout", c.ID)
	return s.sync(ctx, p, c)
}

// Notify handles a notification that claims to come from a provider. After an error other than
// ErrForged or ErrUnknownProvider the provider should send it again. If it does not, Reconcile
// finishes it.
func (s *Service) Notify(ctx context.Context, provider string, header http.Header, body []byte) error {
	p, ok := s.providers[provider]
	if !ok {
		return ErrUnknownProvider
	}
	event, err := p.Verify(ctx, header, body)
	if err != nil {
		return fmt.Errorf("verify notification from %s: %w", provider, err)
	}
	payload, err := json.Marshal(event.Hint)
	if err != nil {
		return fmt.Errorf("encode event: %w", err)
	}
	processed, err := s.Store.SaveBillingEvent(ctx,
		store.BillingEvent{Provider: provider, ID: event.ID, Payload: payload}, s.Now().Add(retryAfter))
	if err != nil || processed {
		return err
	}
	return s.process(ctx, p, event)
}

func (s *Service) process(ctx context.Context, p Provider, event Event) error {
	c, err := s.find(ctx, p.Name(), event.Hint)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.Logger.InfoContext(ctx, "payment event is about nothing we sold", "provider", p.Name(), "event", event.ID)
	case err != nil:
		return err
	default:
		if err := s.sync(ctx, p, c); err != nil {
			return err
		}
	}
	return s.Store.FinishBillingEvent(ctx, p.Name(), event.ID, s.Now())
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// find returns the checkout that a hint is about, or ErrNotFound.
func (s *Service) find(ctx context.Context, provider string, hint Hint) (store.Checkout, error) {
	if hint.Ref != "" {
		c, err := s.Store.CheckoutByRef(ctx, provider, hint.Ref)
		if !errors.Is(err, store.ErrNotFound) {
			return c, err
		}
	}
	if !uuid.MatchString(hint.Checkout) {
		return store.Checkout{}, store.ErrNotFound
	}
	c, err := s.Store.Checkout(ctx, hint.Checkout)
	if err != nil {
		return c, err
	}
	if c.Provider != provider {
		return c, store.ErrNotFound
	}
	if hint.Ref == "" {
		return c, nil
	}
	// We stopped after the provider created the payment and before we stored its ID, or the
	// notification overtook the answer. This fails if the checkout belongs to another payment.
	c.Ref = hint.Ref
	return c, s.Store.AttachCheckout(ctx, c.ID, hint.Ref, "")
}

// sync reads the state of a payment and stores what follows from it.
//
// Two of these can run at once and read different states. Storing succeeds only if nobody stored
// anything since the checkout was loaded, which was before the state was read. So the last one to
// succeed always read its state after the one before it had finished.
func (s *Service) sync(ctx context.Context, p Provider, c store.Checkout) error {
	product, ok := s.Catalogue.products[c.Product]
	if !ok {
		return fmt.Errorf("checkout %s: product %q is missing from the catalogue", c.ID, c.Product)
	}
	captured, canceled := false, false
	for range maxReads {
		state, err := s.read(ctx, p, c)
		if err != nil {
			return fmt.Errorf("read checkout %s from %s: %w", c.ID, p.Name(), err)
		}
		if state.Status == Approved && !captured && s.mayCapture(ctx, c, state) {
			if err := p.Capture(ctx, Ref{ID: c.Ref, Recurring: c.Plan != ""}); err != nil {
				return fmt.Errorf("capture checkout %s at %s: %w", c.ID, p.Name(), err)
			}
			captured = true
			continue
		}
		if !canceled && mustCancel(c, state) {
			if err := p.Cancel(ctx, Ref{ID: c.Ref, Recurring: true}); err != nil {
				return fmt.Errorf("cancel checkout %s at %s: %w", c.ID, p.Name(), err)
			}
			s.Logger.InfoContext(ctx, "subscription of a deleted account cancelled", "provider", p.Name(), "checkout", c.ID)
			canceled = true
			continue
		}
		result, problem := settle(product, c, state, s.Now())
		err = s.Store.Settle(ctx, result)
		if errors.Is(err, store.ErrStale) {
			if c, err = s.Store.Checkout(ctx, c.ID); err != nil {
				return err
			}
			continue
		}
		if err == nil && problem != "" {
			s.Logger.ErrorContext(ctx, "a payment does not match the sale; someone has to look at it",
				"provider", p.Name(), "checkout", c.ID, "problem", problem)
		}
		return err
	}
	return fmt.Errorf("checkout %s changes too often", c.ID)
}

func (s *Service) read(ctx context.Context, p Provider, c store.Checkout) (State, error) {
	unpaid := State{Status: Waiting, Checkout: c.ID, Raw: "unknown"}
	if c.Ref == "" { // The provider never answered, so the player never saw a payment page.
		return unpaid, nil
	}
	state, err := p.Read(ctx, Ref{ID: c.Ref, Recurring: c.Plan != ""})
	if errors.Is(err, ErrUnknownPayment) && c.Status != store.CheckoutPaid {
		return unpaid, nil // Providers forget payments that nobody made.
	}
	return state, err
}

// mayCapture says whether to take money that the player agreed to pay.
func (s *Service) mayCapture(ctx context.Context, c store.Checkout, state State) bool {
	problem := "the account is deleted"
	if c.User != "" {
		_, problem = compare(c, state)
	}
	if problem != "" {
		s.Logger.WarnContext(ctx, "payment not taken", "provider", c.Provider, "checkout", c.ID, "problem", problem)
	}
	return problem == ""
}

// Report counts what Reconcile did.
type Report struct {
	Events, Checkouts, Failed int
}

// Reconcile finishes events that were stored but not processed, and reads the state of payments
// that are due for a check, which finds lost events. It handles up to limit of each, and is safe to
// run on several servers at once. An error means the database failed; a payment that cannot be
// checked is logged, counted and tried again later.
func (s *Service) Reconcile(ctx context.Context, limit int) (Report, error) {
	var report Report
	now := s.Now()
	names := slices.Sorted(maps.Keys(s.providers))
	events, err := s.Store.ClaimBillingEvents(ctx, names, now, now.Add(retryAfter), limit)
	if err != nil {
		return report, err
	}
	for _, e := range events {
		event := Event{ID: e.ID}
		err := json.Unmarshal(e.Payload, &event.Hint)
		if err == nil {
			err = s.process(ctx, s.providers[e.Provider], event)
		}
		report.Events++
		s.note(ctx, &report, "payment event not processed", err)
	}
	checkouts, err := s.Store.ClaimCheckouts(ctx, names, now, now.Add(retryAfter), limit)
	if err != nil {
		return report, err
	}
	for _, c := range checkouts {
		report.Checkouts++
		s.note(ctx, &report, "payment not checked", s.sync(ctx, s.providers[c.Provider], c))
	}
	return report, nil
}

func (s *Service) note(ctx context.Context, report *Report, message string, err error) {
	if err != nil {
		report.Failed++
		s.Logger.ErrorContext(ctx, message, "error", err)
	}
}
