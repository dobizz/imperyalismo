package content_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dobizz/imperyalismo/server/internal/content"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// playable lists the nations that docs/design/world-and-history.md offers to players.
var playable = []string{
	"austria", "ayutthaya", "aztec_triple_alliance", "castile_and_aragon", "delhi_sultanate", "denmark",
	"england", "ethiopia", "france", "inca_empire", "japan", "joseon_korea", "kongo", "mamluk_sultanate",
	"ming_china", "morocco", "muscovy", "ottoman_empire", "poland_lithuania", "portugal", "safavid_persia",
	"songhai", "venice", "vijayanagara",
}

func repositoryContent(t *testing.T) *content.Set {
	t.Helper()
	set, err := content.Load(os.DirFS("../../../content"))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// TestRepositoryNations checks that the real content is complete for every playable nation. That
// each has a source is a rule of Load.
func TestRepositoryNations(t *testing.T) {
	set := repositoryContent(t)
	for _, key := range playable {
		n, ok := set.Nations.Get(key)
		if !ok {
			t.Errorf("%s is missing", key)
			continue
		}
		if len(n.Rulers) == 0 {
			t.Errorf("%s has no ruler", key)
		}
		for _, r := range n.Rulers {
			if r.From > 1500 && !n.Ahistorical {
				t.Errorf("%s: %s ruled only from %d, but nothing says that this is ahistorical", key, r.Name, r.From)
			}
		}
		// A second source guards against a mistake in one encyclopedia.
		if !slices.ContainsFunc(n.Sources, func(s string) bool { return !strings.HasPrefix(s, "Wikipedia") }) {
			t.Errorf("%s cites only Wikipedia", key)
		}
		for _, s := range n.Sources {
			if strings.HasPrefix(s, "Wikipedia") && !strings.Contains(s, "(revision ") {
				t.Errorf("%s: no revision in %s", key, s)
			}
		}
		// Foreign provinces cost more to govern, so a misspelt culture would punish the nation.
		if !slices.ContainsFunc(n.Provinces, func(ref content.ProvinceRef) bool {
			p, _ := set.Map.Get(string(ref))
			return p.Culture == n.Culture
		}) {
			t.Errorf("%s has the culture %q, but none of its provinces do", key, n.Culture)
		}
	}
}

// TestRepositoryWorld builds a world in which every playable nation takes part. World.New checks
// that no province has two owners.
func TestRepositoryWorld(t *testing.T) {
	set := repositoryContent(t)
	w, err := world.New(set, playable)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for n := range w.Nations() {
		count++
		capital, ok := w.Province(n.Capital)
		if !ok || capital.Owner != n.ID || capital.Town == 0 {
			t.Errorf("the capital of %s is %+v", n.Key, capital)
		}
	}
	if count != 24 {
		t.Errorf("%d nations take part, want 24", count)
	}
}
