package billing_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/billing"
)

func TestReadCatalogue(t *testing.T) {
	product := func(change ...string) string {
		p := `{"key": "premium", "title": "Premium", "price": {"minor": 599, "currency": "USD"}, "recurring": true,
			"period": {"months": 1}, "grants": [{"key": "nation_pick"}], "providers": {"paypal": "P-1"}}`
		return strings.NewReplacer(change...).Replace(p)
	}
	for _, c := range []struct{ name, products, wantErr string }{
		{"nothing for sale", "", ""},
		{"subscription", product(), ""},
		{"single, for ever", product(`true`, `false`, `"months": 1`, ``, `"P-1"`, `""`), ""},
		{"cosmetic", product(`"nation_pick"`, `"cosmetic", "item": "flag"`), ""},
		{"no JSON", "{", "read catalogue"},
		{"misspelled field", product(`"title"`, `"titel"`), "unknown field"},
		{"twice", product() + "," + product(), "twice"},
		{"bad key", product(`"premium"`, `"Premium!"`), "key"},
		{"no title", product(`"Premium"`, `""`), "title"},
		{"free", product(`599`, `0`), "price"},
		{"unknown currency", product(`USD`, `usd`), "price"},
		{"backwards", product(`"months": 1`, `"months": -1`), "negative"},
		{"without a period", product(`"months": 1`, ``), "period"},
		{"gives nothing", product(`{"key": "nation_pick"}`, ``), "nothing"},
		{"unknown entitlement", product(`nation_pick`, `extra_gold`), "extra_gold"},
		{"cosmetic without an item", product(`nation_pick`, `cosmetic`), "item"},
		{"item for another key", product(`"nation_pick"`, `"nation_pick", "item": "x"`), "item"},
		{"subscription without a plan", product(`"P-1"`, `""`), "plan"},
		{"single payment with a plan", product(`true`, `false`), "plan"},
	} {
		_, err := billing.ReadCatalogue(strings.NewReader(fmt.Sprintf(`{"products": [%s]}`, c.products)))
		if (err == nil) != (c.wantErr == "") || err != nil && !strings.Contains(err.Error(), c.wantErr) {
			t.Errorf("%s: error = %v, want %q", c.name, err, c.wantErr)
		}
	}
}
