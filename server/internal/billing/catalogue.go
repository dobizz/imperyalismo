package billing

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
)

// Catalogue is everything that can be sold. It comes from the server's configuration, never from a
// client, because prices and plan IDs differ between test and live accounts.
type Catalogue struct {
	products map[string]Product
	// order has the keys as the file lists them, which is how the store shows them.
	order []string
}

// Product is something for sale.
type Product struct {
	// Key names the product for ever: sales refer to it. Set Retired instead of removing it.
	Key string `json:"key"`
	// Title is what the player sees in the store and on the payment page.
	Title string `json:"title"`
	// Price is all that the player pays for one period, with every tax. Nothing is ever added to it.
	Price Money `json:"price"`
	// Recurring products are charged again every period. Others are one payment, which buys one
	// period, or lasts for ever without one.
	Recurring bool   `json:"recurring"`
	Period    Period `json:"period"`
	Grants    []Item `json:"grants"`
	// Providers names who sells the product. The value is the provider's plan ID for a recurring
	// product, and empty otherwise.
	Providers map[string]string `json:"providers"`
	// Retired products are no longer sold, but still work for those who have them.
	Retired bool `json:"retired"`
}

// Period is a length of time in the calendar.
type Period struct {
	Months int `json:"months"`
	Days   int `json:"days"`
}

// Item is one thing that a product gives.
type Item struct {
	Key Key `json:"key"`
	// Item says which cosmetic, and is empty for every other key.
	Item string `json:"item"`
}

var (
	productKey   = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)
	currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)
)

// maxTitle keeps titles short enough for the payment page of every provider.
const maxTitle = 100

// ReadCatalogue reads a catalogue in JSON and checks it.
func ReadCatalogue(r io.Reader) (Catalogue, error) {
	var file struct {
		Products []Product `json:"products"`
	}
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return Catalogue{}, fmt.Errorf("read catalogue: %w", err)
	}
	c := Catalogue{products: make(map[string]Product, len(file.Products))}
	for _, p := range file.Products {
		if _, twice := c.products[p.Key]; twice {
			return Catalogue{}, fmt.Errorf("product %q: listed twice", p.Key)
		}
		if err := p.check(); err != nil {
			return Catalogue{}, fmt.Errorf("product %q: %w", p.Key, err)
		}
		c.products[p.Key] = p
		c.order = append(c.order, p.Key)
	}
	return c, nil
}

func (p Product) check() error {
	switch {
	case !productKey.MatchString(p.Key):
		return errors.New("the key must be 1 to 64 small letters, digits or underscores")
	case p.Title == "" || len([]rune(p.Title)) > maxTitle:
		return fmt.Errorf("the title must have 1 to %d characters", maxTitle)
	case p.Price.Minor <= 0 || !currencyCode.MatchString(p.Price.Currency):
		return errors.New("the price must be positive and have a currency")
	case p.Period.Months < 0 || p.Period.Days < 0:
		return errors.New("the period is negative")
	case p.Recurring && p.Period == Period{}:
		return errors.New("a recurring product needs a period")
	case len(p.Grants) == 0:
		return errors.New("it gives nothing")
	}
	for _, g := range p.Grants {
		switch g.Key {
		case NationPick, InfiniteMatch, MCPAccess, Cosmetic:
		default:
			return fmt.Errorf("unknown entitlement %q", g.Key)
		}
		if (g.Key == Cosmetic) != (g.Item != "") {
			return errors.New("a cosmetic needs an item, and nothing else has one")
		}
	}
	for name, plan := range p.Providers {
		if p.Recurring != (plan != "") {
			return fmt.Errorf("provider %q: a recurring product needs a plan, and nothing else has one", name)
		}
	}
	return nil
}
