package httpapi

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
)

func getEncyclopedia(t *testing.T, set *content.Set, open gateFor, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/encyclopedia", nil)
	r.Header = header
	NewHandler(nil, testOrigin, NewEncyclopedia(set, open)).ServeHTTP(rec, r)
	return rec
}

func find[T any](t *testing.T, list []T, key string, keyOf func(T) string) T {
	t.Helper()
	i := slices.IndexFunc(list, func(one T) bool { return keyOf(one) == key })
	if i < 0 {
		t.Fatalf("no %s", key)
	}
	return list[i]
}

func TestEncyclopedia(t *testing.T) {
	t.Parallel()
	set := contentOfTheGame(t)
	if rec := getEncyclopedia(t, set, false, http.Header{}); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", rec.Code)
	}
	rec := getEncyclopedia(t, set, true, http.Header{})
	var got encyclopediaView
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("%d, %v", rec.Code, err)
	}
	t.Logf("%d bytes, %d compressed", rec.Body.Len(), len(newStatic(got).zipped))
	if strings.Contains(rec.Body.String(), "null") {
		t.Error("a list is null")
	}
	// Everything that has a page is there, with every source that content/ gives.
	if len(got.Goods) != set.Goods.Len() || len(got.Nations) != set.Nations.Len() || len(got.Techs) != set.Techs.Len() ||
		len(got.Events) != set.Events.Len() || len(got.Topics) != set.Topics.Len() || len(got.Units) != set.Units.Len() {
		t.Errorf("%d goods, %d nations, %d technologies, %d events, %d topics, %d units",
			len(got.Goods), len(got.Nations), len(got.Techs), len(got.Events), len(got.Topics), len(got.Units))
	}
	for _, v := range got.Topics {
		want, _ := set.Topics.Get(v.Key)
		if v.Text == "" || !reflect.DeepEqual(v, topicPage{recordView{v.Key, want.Sources, want.Circa, want.Explanation}, want.Name, want.Text}) {
			t.Errorf("%s = %+v", v.Key, v)
		}
	}
	for _, n := range got.Nations {
		want, _ := set.Nations.Get(n.Key)
		if n.Name != want.Name || n.Text != want.Text || !slices.Equal(n.Sources, want.Sources) || len(n.Rulers) != len(want.Rulers) ||
			n.Minor != want.Minor || n.Culture != want.Culture || n.Capital != string(want.Capital) ||
			!slices.Equal(n.Provinces, keysOf(want.Provinces)) || n.Explanation != want.Explanation || n.Circa != want.Circa || (n.Leaning == nil) != want.Minor {
			t.Errorf("%s = %+v", n.Key, n)
		}
	}
	for _, v := range got.Techs {
		want, _ := set.Techs.Get(v.Key)
		if !reflect.DeepEqual(v, techPage{recordView{v.Key, want.Sources, want.Circa, want.Explanation}, want.Text, want.Common}) {
			t.Errorf("%s = %+v", v.Key, v)
		}
	}
	songhai := find(t, got.Nations, "songhai", func(n nationPage) string { return n.Key })
	want, _ := set.Nations.Get("songhai")
	if songhai.HeadStart != string(want.HeadStart) || !slices.Equal(songhai.Regional, []string{"saharan_caravans"}) ||
		!reflect.DeepEqual(*songhai.Leaning, leaningView{"learning", want.Leaning.Reason, want.Leaning.Sources}) ||
		songhai.Rulers[0] != rulerView(want.Rulers[0]) {
		t.Errorf("songhai = %+v", songhai)
	}
	checkGoodPages(t, set, got)
	war := find(t, got.Events, "chartered_companies", func(e eventPage) string { return e.Key })
	if !reflect.DeepEqual(war, eventPage{
		Key: "chartered_companies", From: 1600, To: 1602, Actors: []string{"england", "portugal"},
		Default: "charter_a_company", Hours: 12, Times: 1,
	}) {
		t.Errorf("the companies = %+v", war)
	}
}

func checkGoodPages(t *testing.T, set *content.Set, got encyclopediaView) {
	t.Helper()
	good := func(key string) goodPage { return find(t, got.Goods, key, func(g goodPage) string { return g.Key }) }
	if g := good("grain"); g.Tier != "food" || g.Start != "staple" || g.Deposit != "" || g.Research || len(g.Regions) != 0 {
		t.Errorf("grain = %+v", g)
	}
	if g := good("silver"); g.Deposit != "hidden" || g.CoinValue != 8000 || g.Luxury || len(g.Regions) == 0 {
		t.Errorf("silver = %+v", g)
	}
	if !good("paper").Research || !good("tea").Luxury {
		t.Error("paper is for research, and tea a luxury")
	}
	for _, g := range got.Goods {
		if want, _ := set.Goods.Get(g.Key); g.Text != want.Text || !slices.Equal(g.Sources, want.Sources) {
			t.Errorf("%s = %+v", g.Key, g)
		}
		if (g.Deposit != "") != (len(g.Regions) > 0) {
			t.Errorf("%s has %d regions and deposit %q", g.Key, len(g.Regions), g.Deposit)
		}
		for _, r := range g.Regions {
			want, _ := set.Deposits.Get(r.Key)
			if string(want.Good) != g.Key || r.Name != want.Name || !slices.Equal(r.Sources, want.Sources) || want.Max == 0 {
				t.Errorf("%s of %s = %+v", r.Key, g.Key, r)
			}
		}
	}
	guns := find(t, got.Units, "arquebusiers", func(u unitCostView) string { return u.Key })
	want, _ := set.Units.Get("arquebusiers")
	if !reflect.DeepEqual(guns.Cost, viewIngredients(want.Cost.Goods)) || len(guns.Cost) == 0 {
		t.Errorf("arquebusiers cost %+v", guns.Cost)
	}
}

func TestStaticAnswersAreSentOnce(t *testing.T) {
	t.Parallel()
	set := &content.Set{}
	plain := getEncyclopedia(t, set, true, http.Header{})
	zipped := getEncyclopedia(t, set, true, http.Header{"Accept-Encoding": {"br, gzip"}})
	reader, err := gzip.NewReader(zipped.Body)
	if err != nil {
		t.Fatal(err)
	}
	if body, err := io.ReadAll(reader); err != nil || string(body) != plain.Body.String() {
		t.Errorf("%q, %v, want %q", body, err, plain.Body)
	}
	if h := zipped.Header(); h.Get("Content-Encoding") != "gzip" || h.Get("Vary") != "Accept-Encoding" ||
		h.Get("Cache-Control") != "private, no-cache" || h.Get("Content-Type") != "application/json" || h.Get("ETag") == plain.Header().Get("ETag") {
		t.Errorf("header = %v", h)
	}
	for _, first := range []*httptest.ResponseRecorder{plain, zipped} {
		again := http.Header{"If-None-Match": {first.Header().Get("ETag")}}
		if e := first.Header().Get("Content-Encoding"); e != "" {
			again.Set("Accept-Encoding", e)
		}
		if rec := getEncyclopedia(t, set, true, again); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Errorf("again: %d with %d bytes", rec.Code, rec.Body.Len())
		}
		if rec := getEncyclopedia(t, set, false, again); rec.Code != http.StatusUnauthorized {
			t.Errorf("again without a session: %d", rec.Code)
		}
	}
}
