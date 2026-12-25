package vision

// This file is about allies, who see what each other's units, provinces and towns see. See "Pacts and alliances" in
// docs/design/gameplay.md.
//
// Only what a nation sees by its own eyes is shared. What an ally or a spy shows it is not, so sight never passes
// through one nation to the next. Whoever is shown a hex sees it in full, so nothing else has to know about allies: the
// IDs of units, the memory and the change log follow from the visible hexes alone.
//
// An ally adds only the hexes that it begins or ceases to see, not every unit that moves. In a crowd nearly all steps
// change nothing for the allies.

// allianceChanges returns a bit for each nation that is no longer an ally of another one, and one for each that is a new
// one.
func (v *Vision) allianceChanges(next []uint64) (partings, unions uint64) {
	for id, now := range next {
		partings |= v.state.allies[id] &^ now
		unions |= now &^ v.state.allies[id]
	}
	return partings, unions
}

// share works out what changes for each nation in a new state. It first adds all that is new and then removes what is
// gone, so a hex that is visible before and after never counts as hidden, whoever shows it.
//
// A former ally shows nothing new, not even what it came to see in the tick in which the alliance ended.
func (v *Vision) share(next state) {
	v.eachAlly(next.allies, func(s, ally *sight, before, now bool) {
		switch {
		case before && now:
			s.see(ally.lit)
		case now:
			s.see(ally.after)
		}
	})
	v.lookAt(next.watched, v.state.watched, (*sight).see)
	v.eachAlly(next.allies, func(s, ally *sight, before, now bool) {
		switch {
		case before && now:
			s.unsee(ally.unlit)
		case before:
			s.unsee(ally.before)
		}
	})
	v.lookAt(v.state.watched, next.watched, (*sight).unsee)
}

// eachAlly calls do for each nation with each of its allies, and with itself as one that it always has. It says whether
// they were allies at the last update and whether they are now.
func (v *Vision) eachAlly(next []uint64, do func(s, ally *sight, before, now bool)) {
	for id, s := range v.nations {
		if s == nil {
			continue
		}
		before, now := v.state.allies[id]|1<<id, next[id]|1<<id
		for other, ally := range v.nations {
			if ally != nil && (before|now)&(1<<other) != 0 {
				do(s, ally, before&(1<<other) != 0, now&(1<<other) != 0)
			}
		}
	}
}

// listEyes makes a list for each nation that has a bit.
func (v *Vision) listEyes(nations uint64, list func(*sight)) {
	for id, s := range v.nations {
		if nations&(1<<id) != 0 {
			list(s)
		}
	}
}

// listBefore lists what the nation sees by its own eyes before an update, and listAfter after it.
func (s *sight) listBefore() { s.before = s.appendSeen(s.before[:0]) }
func (s *sight) listAfter()  { s.after = s.appendSeen(s.after[:0]) }

// appendSeen appends all hexes that the nation sees by its own eyes.
func (s *sight) appendSeen(list []int32) []int32 {
	for i, eyes := range s.eyes {
		if eyes > 0 {
			list = append(list, int32(i)) //nolint:gosec // Below 54,000.
		}
	}
	return list
}
