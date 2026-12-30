package paypal

import (
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

// What a player is shown and what PayPal is asked for must be the same amount.
func TestPlacesAreThoseThatPlayersSee(t *testing.T) {
	t.Parallel()
	for code, c := range currencies {
		if places := (billing.Money{Currency: code}).Places(); places != c.places {
			t.Errorf("%s has %d places here and %d in the store", code, c.places, places)
		}
	}
	if places := (billing.Money{Currency: "KWD"}).Places(); places != 3 {
		t.Errorf("KWD has %d places", places)
	}
}
