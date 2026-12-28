package vision

import (
	"cmp"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"slices"

	"github.com/dobizz/imperyalismo/server/internal/sim/kernel"
	"github.com/dobizz/imperyalismo/server/internal/sim/world"
)

// Secret is what the IDs of a match are made with. Whoever has it can link the IDs of all players.
type Secret [16]byte

// drawSecret takes a secret from a random stream. The raw draws stay on the server, because the IDs
// come out of AES.
func drawSecret(random *kernel.Stream) (Secret, error) {
	var s Secret
	for i := 0; i < len(s); i += 4 {
		word, err := random.Int64N(1 << 32)
		if err != nil {
			return Secret{}, err
		}
		binary.BigEndian.PutUint32(s[i:], uint32(word)) //nolint:gosec // Below 2^32.
	}
	return s, nil
}

// issuer makes the IDs that players see.
//
// Each viewer counts the units that come into its view: 1, 2, 3 and so on. An ID is this serial number
// and the viewer, encrypted into 64 bits. Without the secret it looks random, and because encryption
// can be undone, no two viewers and no two serial numbers can ever share an ID. A viewer's IDs depend
// only on what that viewer sees, so they say nothing about others.
type issuer struct {
	block cipher.Block
	data  [aes.BlockSize]byte // Scratch space.
}

const (
	// serialBits is the part of an ID for the serial number. The other 16 bits are for the nation,
	// and a match has far fewer than 65,536.
	serialBits = 48
	// maxSerial is the highest serial number accepted from a snapshot. As many again are left.
	maxSerial = 1 << (serialBits - 1)
	// rounds is enough for a Feistel network to look random in both directions (Luby and Rackoff).
	rounds = 4
)

func newIssuer(secret Secret) *issuer {
	block, _ := aes.NewCipher(secret[:]) // Only a wrong key size gives an error.
	return &issuer{block: block}
}

// id returns the ID that a viewer has for the unit with a serial number.
func (n *issuer) id(viewer world.NationID, serial uint64) uint64 {
	whole := uint64(viewer)<<serialBits | serial
	left, right := uint32(whole>>32), uint32(whole) //nolint:gosec // The two halves.
	for round := range rounds {
		left, right = right, left^n.mix(round, right)
	}
	return uint64(left)<<32 | uint64(right)
}

// serial is the reverse of id. Every number is the ID of something, so the caller must look whether
// the viewer has this one.
func (n *issuer) serial(id uint64) (viewer world.NationID, serial uint64) {
	left, right := uint32(id>>32), uint32(id) //nolint:gosec // The two halves.
	for round := rounds - 1; round >= 0; round-- {
		left, right = right^n.mix(round, left), left
	}
	whole := uint64(left)<<32 | uint64(right)
	return world.NationID(whole >> serialBits), whole & (1<<serialBits - 1) //nolint:gosec // 16 bits.
}

func (n *issuer) mix(round int, half uint32) uint32 {
	n.data = [aes.BlockSize]byte{byte(round)} //nolint:gosec // At most 3.
	binary.BigEndian.PutUint32(n.data[4:], half)
	n.block.Encrypt(n.data[:], n.data[:])
	return binary.BigEndian.Uint32(n.data[:])
}

// number gives serial numbers to the units that each nation sees in v.state. A unit that was visible at
// the last update too keeps its number, even if it left and came back in between, because vision has
// only one moment per tick. For the same reason a unit that came and went in between gets none.
func (v *Vision) number() {
	units := v.state.units
	for id, s := range v.nations {
		if s == nil {
			continue
		}
		fresh := v.fresh[:0]
		if v.settled && !s.shifted { // Only a unit that has moved can have come or gone.
			for _, position := range v.moved {
				if u := &units[position]; !s.shows(u, id) {
					s.serials[position] = 0
				} else if s.serials[position] == 0 {
					fresh = append(fresh, position)
				}
			}
		} else {
			next := s.spareSerials[:0]
			for position := range units {
				u := &units[position]
				var serial uint64
				if s.shows(u, id) {
					if u.previous >= 0 {
						serial = s.serials[u.previous]
					}
					if serial == 0 {
						fresh = append(fresh, int32(position)) //nolint:gosec // Far fewer than 2^31 fit in memory.
					}
				}
				next = append(next, serial)
			}
			s.serials, s.spareSerials, s.shifted = next, s.serials, false
		}
		// The order follows what the nation sees, so that nothing hidden can change it. Server IDs only
		// decide between units that look the same, so that every run does the same.
		slices.SortFunc(fresh, func(a, b int32) int {
			first, second := &units[a], &units[b]
			return cmp.Or(
				cmp.Compare(first.index, second.index),
				compareSeen(first.seen(), second.seen()),
				cmp.Compare(first.ID, second.ID),
			)
		})
		for _, position := range fresh {
			s.issued++
			s.serials[position] = s.issued
		}
		v.fresh = fresh
	}
}

// shows reports whether the nation with an ID, whose sight this is, sees a unit. It always sees its own units, so the
// first condition is only a safeguard. Who is aboard a ship of another nation is not seen.
func (s *sight) shows(u *source, id int) bool {
	return int(u.Owner) == id || u.Carrier == 0 && s.sources[u.index] > 0
}

// Unit returns the unit that a nation means by an ID from its view, and whether there is one. Take the
// nation from the session.
//
// There is one answer for every ID that is not in the nation's view as of the last update: one that
// never existed, one of another player, and one of a unit that has died or is out of sight, even if
// it came back since. Send INVALID_TARGET for all of them, and also if the world has no such unit
// any more, because it was lost since the last update.
func (v *Vision) Unit(nation world.NationID, id uint64) (world.UnitID, bool) {
	position, ok := v.position(nation, id)
	if !ok {
		return 0, false
	}
	return v.state.units[position].ID, true
}

// position returns the place in v.state of the unit that a nation means by an ID.
func (v *Vision) position(nation world.NationID, id uint64) (int, bool) {
	s := v.sightOf(nation)
	if s == nil {
		return 0, false
	}
	viewer, serial := v.issuer.serial(id)
	if viewer != nation || serial == 0 {
		return 0, false
	}
	position := slices.Index(s.serials, serial)
	return position, position >= 0
}
