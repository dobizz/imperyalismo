package paypal

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

// currency says how amounts are written. ISO 4217 gives the forint and the Taiwan dollar two decimal
// places, so our minor units have them, but PayPal accepts only whole ones.
type currency struct {
	places int // decimal places of our minor unit
	whole  bool
}

// currencies are the ones that PayPal accepts. Their places are those of billing.Money, which a test checks.
var currencies = map[string]currency{
	"AUD": {places: 2}, "BRL": {places: 2}, "CAD": {places: 2}, "CNY": {places: 2}, "CZK": {places: 2},
	"DKK": {places: 2}, "EUR": {places: 2}, "HKD": {places: 2}, "ILS": {places: 2}, "MYR": {places: 2},
	"MXN": {places: 2}, "NZD": {places: 2}, "NOK": {places: 2}, "PHP": {places: 2}, "PLN": {places: 2},
	"GBP": {places: 2}, "SGD": {places: 2}, "SEK": {places: 2}, "CHF": {places: 2}, "THB": {places: 2},
	"USD": {places: 2},
	"HUF": {places: 2, whole: true}, "TWD": {places: 2, whole: true},
	"JPY": {places: 0, whole: true},
}

// money is an amount as PayPal writes it.
type money struct {
	Currency string `json:"currency_code"`
	Value    string `json:"value"`
}

func formatAmount(m billing.Money) (string, error) {
	c, ok := currencies[m.Currency]
	if !ok {
		return "", fmt.Errorf("%w: PayPal does not take %q", billing.ErrUnsupported, m.Currency)
	}
	digits := fmt.Sprintf("%0*d", c.places+1, m.Minor)
	whole, fraction := digits[:len(digits)-c.places], digits[len(digits)-c.places:]
	if !c.whole {
		return whole + "." + fraction, nil
	}
	if strings.Trim(fraction, "0") != "" {
		return "", fmt.Errorf("%w: PayPal takes only whole %s", billing.ErrUnsupported, m.Currency)
	}
	return whole, nil
}

// parse reads an amount exactly, or fails.
func (m money) parse() (billing.Money, error) {
	c, ok := currencies[m.Currency]
	whole, fraction, _ := strings.Cut(m.Value, ".")
	if !ok || whole == "" || len(fraction) > c.places || strings.ContainsAny(m.Value, "+-") {
		return billing.Money{}, fmt.Errorf("unexpected amount %q %q from PayPal", m.Value, m.Currency)
	}
	minor, err := strconv.ParseInt(whole+fraction+strings.Repeat("0", c.places-len(fraction)), 10, 64)
	if err != nil {
		return billing.Money{}, fmt.Errorf("unexpected amount %q %q from PayPal", m.Value, m.Currency)
	}
	return billing.Money{Minor: minor, Currency: m.Currency}, nil
}
