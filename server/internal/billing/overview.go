package billing

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/dobizz/imperyalismo/server/internal/store"
)

// showAttempts is how long the store tells of an attempt to pay that came to nothing.
const showAttempts = 7 * 24 * time.Hour

// Overview is everything that the pages of the store show to one player. The client decides nothing about it.
type Overview struct {
	// Open is false while payments are off. Then nothing is for sale, but what was bought is still listed.
	Open     bool       `json:"open"`
	Products []Offer    `json:"products"`
	Has      []Right    `json:"has"`
	Sales    []SaleView `json:"sales"`
}

// Offer is a product that is for sale.
type Offer struct {
	Key       string   `json:"key"`
	Title     string   `json:"title"`
	Price     Price    `json:"price"`
	Recurring bool     `json:"recurring"`
	Period    Period   `json:"period"`
	Gives     []Item   `json:"gives"`
	Sellers   []Seller `json:"sellers"`
	// Obstacle says why the player cannot buy it now, or is empty: "owned", "pending" or "covered".
	Obstacle string `json:"obstacle"`
	// CoveredUntil is when a covered product can be bought, or null if that never happens by itself.
	CoveredUntil *time.Time `json:"covered_until"`
}

// Seller is a provider that sells a product.
type Seller struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// Right is something that a player may use for a time.
type Right struct {
	Item
	// From is when it begins.
	From time.Time `json:"from"`
	// Until is null if it does not end.
	Until *time.Time `json:"until"`
	// State is "now", "later" or "over", so that no client has to compare the times with a clock of its own.
	State string `json:"state"`
}

// SaleView is one sale as the player sees it.
type SaleView struct {
	// ID is that of the checkout, which is also in the return address of the payment page.
	ID        string    `json:"id"`
	Product   string    `json:"product"`
	Title     string    `json:"title"`
	Seller    string    `json:"seller"`
	Price     Price     `json:"price"`
	Recurring bool      `json:"recurring"`
	CreatedAt time.Time `json:"created_at"`
	// Status is that of the checkout until it is paid, and then that of the subscription or purchase.
	Status string `json:"status"`
	// PaidUntil is the end of what was paid for, or null if that does not end or nothing was paid.
	PaidUntil *time.Time `json:"paid_until"`
	// Revoked says that all it gave was taken back, because of a refund or a dispute.
	Revoked bool `json:"revoked"`
	// Duplicate says that the player had all of it from another sale, so it was not taken or does not renew.
	Duplicate bool    `json:"duplicate"`
	Gives     []Right `json:"gives"`
	// Renews says that the provider may charge again.
	Renews bool `json:"renews"`
	// CanCancel says that this can be stopped here. It cannot while the provider is switched off.
	CanCancel bool `json:"can_cancel"`
}

// Open says whether anything can be sold.
func (s *Service) Open() bool { return len(s.providers) > 0 }

// Overview returns what the store shows to a player. It asks only our own records, never a provider.
func (s *Service) Overview(ctx context.Context, user store.UserID) (Overview, error) {
	now := s.Now()
	account, err := s.account(ctx, user, now)
	if err != nil {
		return Overview{}, err
	}
	o := Overview{Open: s.Open(), Products: []Offer{}, Has: account.has(now), Sales: []SaleView{}}
	for _, key := range s.Catalogue.order {
		p := s.Catalogue.products[key]
		sellers := s.sellers(p)
		if p.Retired || len(sellers) == 0 {
			continue
		}
		offer := Offer{
			Key: p.Key, Title: p.Title, Price: priceOf(p.Price), Recurring: p.Recurring, Period: p.Period, Gives: p.Grants, Sellers: sellers,
		}
		until, why := account.obstacle(p, now)
		offer.Obstacle, offer.CoveredUntil = obstacles[why], orNull(until)
		o.Products = append(o.Products, offer)
	}
	for _, sale := range account.sales {
		o.Sales = append(o.Sales, s.show(sale, account.rights, now))
	}
	return o, nil
}

var obstacles = map[error]string{ErrAlreadyOwned: "owned", ErrPending: "pending", ErrCovered: "covered"}

func (s *Service) sellers(p Product) []Seller {
	var list []Seller
	for name := range p.Providers {
		if provider, ok := s.providers[name]; ok {
			list = append(list, Seller{Key: name, Title: provider.Title()})
		}
	}
	slices.SortFunc(list, func(a, b Seller) int { return strings.Compare(a.Key, b.Key) })
	return list
}

func (s *Service) show(sale store.Sale, rights []store.Entitlement, now time.Time) SaleView {
	v := SaleView{
		ID: sale.ID, Product: sale.Product, Title: sale.Product, Seller: sale.Provider,
		Price:     priceOf(Money{Minor: sale.AmountMinor, Currency: sale.Currency}),
		Recurring: sale.Plan != "", CreatedAt: sale.CreatedAt, Status: sale.Status, PaidUntil: orNull(sale.PaidUntil), Gives: []Right{},
		Duplicate: sale.Duplicate,
	}
	if p, ok := s.Catalogue.products[sale.Product]; ok {
		v.Title = p.Title
	}
	provider, on := s.providers[sale.Provider]
	if on {
		v.Seller = provider.Title()
	}
	if sale.Source != "" {
		v.Status = sale.State
		for _, r := range rights {
			if r.Source == sale.Source && r.RevokedAt.IsZero() {
				v.Gives = append(v.Gives, right(r, now))
			}
		}
		v.Revoked = len(v.Gives) == 0
	}
	// Also one whose payment did not match: nothing says that it will not charge again.
	v.Renews = v.Recurring && !slices.Contains([]string{"canceled", store.CheckoutOpen, store.CheckoutFailed, store.CheckoutExpired}, v.Status)
	v.CanCancel = v.Renews && on
	return v
}

// account is what a player has bought and may use.
type account struct {
	sales  []store.Sale
	rights []store.Entitlement
}

func (s *Service) account(ctx context.Context, user store.UserID, now time.Time) (account, error) {
	var a account
	var err error
	if a.sales, err = s.Store.SalesTo(ctx, user, now.Add(-showAttempts)); err != nil {
		return a, err
	}
	a.rights, err = s.Store.EntitlementsOf(ctx, user)
	return a, err
}

// obstacle returns why the player cannot buy a product now, or nil. For ErrCovered it also returns until when, or the zero time
// if there is no end. The rules are under "The store" in docs/design/monetization.md. They keep a player from paying for nothing.
func (a account) obstacle(p Product, now time.Time) (until time.Time, why error) {
	// A single payment for a time can be made again before the end, and adds to it.
	adds := !p.Recurring && p.Period != Period{}
	own := map[string]bool{}
	for _, sale := range a.sales {
		if sale.Product != p.Key {
			continue
		}
		own[sale.Source] = true
		renews := sale.Plan != "" && sale.State != "" && sale.State != "canceled"
		forEver := sale.Plan == "" && sale.State != "" && sale.State != "refunded" && sale.PaidUntil.IsZero()
		switch {
		case !adds && (renews || forEver):
			return time.Time{}, ErrAlreadyOwned
		case sale.Status == store.CheckoutPending:
			return time.Time{}, ErrPending
		}
	}
	for i, wanted := range p.Grants {
		has, end := a.lasts(wanted, now, func(r store.Entitlement) bool { return !adds || !own[r.Source] })
		if !has {
			return time.Time{}, nil
		}
		// The first thing that the player no longer has makes the product worth something again.
		if i == 0 || until.IsZero() || !end.IsZero() && end.Before(until) {
			until = end
		}
	}
	return until, ErrCovered
}

// without returns the account as it is without one sale.
func (a account) without(checkout string) account {
	var rest account
	source := ""
	for _, sale := range a.sales {
		if sale.ID == checkout {
			source = sale.Source
			continue
		}
		rest.sales = append(rest.sales, sale)
	}
	for _, r := range a.rights {
		if source == "" || r.Source != source {
			rest.rights = append(rest.rights, r)
		}
	}
	return rest
}

// duplicates says whether a checkout that was paid gives only what an earlier sale gives already, and goes on giving: a
// subscription that renews or, for a subscription or something for ever, a single payment for ever. Which of two sales came
// first is the order in which they were stored as paid. So of two that give the same exactly one is the duplicate, in
// whatever order the news about them arrives.
func (a account) duplicates(p Product, checkout string, now time.Time) bool {
	if !p.Recurring && p.Period != (Period{}) {
		return false // It adds to the time left.
	}
	own := ""
	for _, sale := range a.sales {
		if sale.ID == checkout {
			own = order(sale.Source)
		}
	}
	earlier := map[string]bool{}
	for _, sale := range a.sales {
		renews := sale.Plan != "" && sale.State == "active"
		forEver := sale.Plan == "" && sale.State == "paid" && sale.PaidUntil.IsZero()
		if sale.ID != checkout && (own == "" || order(sale.Source) < own) && (forEver || renews && p.Recurring) {
			earlier[sale.Source] = true
		}
	}
	for _, item := range p.Grants {
		if has, _ := a.lasts(item, now, func(r store.Entitlement) bool { return earlier[r.Source] }); !has {
			return false
		}
	}
	return true
}

// order returns the part of a source that sorts by when the sale was stored as paid. It is a UUID of version 7.
func order(source string) string {
	_, id, _ := strings.Cut(source, ":")
	return id
}

// lasts says whether the player has something now, and until when without a gap, or the zero time if it does not end. It counts
// only what counts allows.
func (a account) lasts(what Item, now time.Time, counts func(store.Entitlement) bool) (has bool, until time.Time) {
	until = now
	for _, r := range a.rights { // Those of one kind come in the order in which they begin.
		if r.Key != string(what.Key) || r.Item != what.Item || !r.RevokedAt.IsZero() || r.StartsAt.After(until) || !counts(r) {
			continue
		}
		if r.EndsAt.IsZero() {
			return true, time.Time{}
		}
		if r.EndsAt.After(until) {
			has, until = true, r.EndsAt
		}
	}
	return has, until
}

// has returns what the player may use now, each thing once.
func (a account) has(now time.Time) []Right {
	list := []Right{}
	for _, e := range a.rights {
		r := right(e, now)
		if r.State != "now" || slices.ContainsFunc(list, func(other Right) bool { return other.Item == r.Item }) {
			continue
		}
		_, until := a.lasts(r.Item, now, func(store.Entitlement) bool { return true })
		r.Until = orNull(until)
		list = append(list, r)
	}
	return list
}

func right(e store.Entitlement, now time.Time) Right {
	state := "over"
	switch {
	case inEffect(e, now):
		state = "now"
	case e.RevokedAt.IsZero() && e.StartsAt.After(now):
		state = "later"
	}
	return Right{Item: Item{Key: Key(e.Key), Item: e.Item}, From: e.StartsAt, Until: orNull(e.EndsAt), State: state}
}

// inEffect is the same rule as in store.HasEntitlement.
func inEffect(e store.Entitlement, now time.Time) bool {
	return !e.StartsAt.After(now) && (e.EndsAt.IsZero() || e.EndsAt.After(now)) && (e.RevokedAt.IsZero() || e.RevokedAt.After(now))
}

func orNull(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
