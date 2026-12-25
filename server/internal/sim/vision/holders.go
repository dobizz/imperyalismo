package vision

import "github.com/dobizz/imperyalismo/server/internal/sim/world"

// holder is what a nation knows of who holds a province. The units of a nation with allies ask for it often, and it is
// slow to find out, so it is kept until the nation sees another hex of the province, or the province changes hands. A
// hex that goes out of sight changes nothing: the nation remembers what it saw.
type holder struct {
	owner, occupier world.NationID
	known, stale    bool
}

// outdate makes a nation look again at who holds a province, once somebody asks.
func (s *sight) outdate(p world.ProvinceID) {
	if !s.holders[p].stale {
		s.holders[p].stale = true
		s.stale = append(s.stale, p)
	}
}

// outdate does so for all nations.
func (v *Vision) outdate(p world.ProvinceID) {
	for _, s := range v.nations {
		if s != nil {
			s.outdate(p)
		}
	}
}

// refresh looks again at all provinces that may have another holder than a nation knew.
func (v *Vision) refresh(s *sight) {
	for _, p := range s.stale {
		before := s.holders[p]
		now := holder{}
		now.owner, now.known = v.findOwner(s, p)
		if i := v.townHexes[p]; i >= 0 && s.level(i) != Unexplored {
			now.occupier = v.known(s, i).occupier
		}
		s.holders[p] = now
		before.stale = false
		if before != now {
			s.lands++
		}
	}
	s.stale = s.stale[:0]
}

func (v *Vision) findOwner(s *sight, province world.ProvinceID) (owner world.NationID, known bool) {
	last := uint32(0)
	for _, i := range v.tiles[province] {
		switch h := v.known(s, i); {
		case h.visible():
			return h.owner, true
		case h.mark > last:
			owner, last = h.owner, h.mark
		}
	}
	return owner, last > 0
}

// holderOf returns what a nation knows of a province, which is nothing if there is none of the two.
func (v *Vision) holderOf(nation world.NationID, province world.ProvinceID) holder {
	s := v.sightOf(nation)
	if s == nil || int64(province) >= int64(len(s.holders)) {
		return holder{}
	}
	if s.holders[province].stale {
		v.refresh(s)
	}
	return s.holders[province]
}

// KnownOwner returns who owned a province when the nation last saw any of it, or 0 for nobody, and whether it has
// ever seen some of it. It says nothing that is not in the view.
func (v *Vision) KnownOwner(nation world.NationID, province world.ProvinceID) (owner world.NationID, known bool) {
	h := v.holderOf(nation, province)
	return h.owner, h.known
}

// KnownOccupier returns who occupied the town of a province when the nation last saw its hex, or 0 for nobody or if
// it has never seen it. It says nothing that is not in the view.
func (v *Vision) KnownOccupier(nation world.NationID, province world.ProvinceID) world.NationID {
	return v.holderOf(nation, province).occupier
}
