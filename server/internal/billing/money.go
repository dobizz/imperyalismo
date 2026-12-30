package billing

// decimals has the currencies whose minor unit is not a hundredth, as ISO 4217 lists them.
var decimals = map[string]int{
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0, "KRW": 0, "PYG": 0, "RWF": 0, "UGX": 0, "VND": 0,
	"VUV": 0, "XAF": 0, "XOF": 0, "XPF": 0,
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
}

// Places returns how many decimal places the amount has. A client must not take them from its browser, which knows the habits of
// a country and not our minor unit: it gives the forint none, and would show a hundred times the price.
func (m Money) Places() int {
	if places, ok := decimals[m.Currency]; ok {
		return places
	}
	return 2
}

// Price is an amount for a client to show.
type Price struct {
	Money
	Places int `json:"places"`
}

func priceOf(m Money) Price { return Price{Money: m, Places: m.Places()} }
