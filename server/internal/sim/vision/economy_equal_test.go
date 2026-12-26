package vision

import (
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/dobizz/imperyalismo/server/internal/gen/imperyalismo/v1"
)

// TestEqualLooksAtEveryField changes each field of a full message in turn, however deep it is.
func TestEqualLooksAtEveryField(t *testing.T) {
	finances, province, transport := &pb.Finances{}, &pb.ProvinceEconomy{}, &pb.Transport{}
	offer, own, cargo, partner, price := &pb.Offer{}, &pb.OwnOffer{}, &pb.Cargo{}, &pb.TradePartner{}, &pb.MarketPrice{}
	raid := &pb.Raid{}
	technology, spy, terms := &pb.Technology{}, &pb.Spy{}, &pb.UnitTerms{}
	for _, m := range []struct {
		message proto.Message
		equal   func(proto.Message) bool
	}{
		{finances, func(m proto.Message) bool { return equalFinances(finances, m.(*pb.Finances)) }},
		{transport, func(m proto.Message) bool { return equalTransport(transport, m.(*pb.Transport)) }},
		{technology, func(m proto.Message) bool { return equalTechnology(technology, m.(*pb.Technology)) }},
		{province, func(m proto.Message) bool { return equalProvinces(province, m.(*pb.ProvinceEconomy)) }},
		{terms, func(m proto.Message) bool { return equalTerms(terms, m.(*pb.UnitTerms)) }},
		{spy, func(m proto.Message) bool { return equalSpies(spy, m.(*pb.Spy)) }},
		{offer, func(m proto.Message) bool { return equalOffers(offer, m.(*pb.Offer)) }},
		{own, func(m proto.Message) bool { return equalOwnOffers(own, m.(*pb.OwnOffer)) }},
		{cargo, func(m proto.Message) bool { return equalCargo(cargo, m.(*pb.Cargo)) }},
		{partner, func(m proto.Message) bool { return equalPartners(partner, m.(*pb.TradePartner)) }},
		{raid, func(m proto.Message) bool { return equalRaids(raid, m.(*pb.Raid)) }},
		{price, func(m proto.Message) bool { return equalPrices(price, m.(*pb.MarketPrice)) }},
	} {
		fill(m.message.ProtoReflect())
		if !m.equal(proto.Clone(m.message)) {
			t.Errorf("a copy of %T is not equal", m.message)
		}
		for i := 0; ; i++ {
			changed := proto.Clone(m.message)
			left := i
			path := changeField(changed.ProtoReflect(), &left)
			if path == "" {
				if i < 4 {
					t.Errorf("only %d fields of %T", i, m.message)
				}
				break
			}
			if m.equal(changed) {
				t.Errorf("equal in spite of another %s", path)
			}
		}
	}
	if equalTraining(nil, &pb.Training{}) {
		t.Error("no training is equal to training nobody")
	}
}

// other returns a value of a plain field that differs from its default.
func other(field protoreflect.FieldDescriptor) protoreflect.Value {
	switch field.Kind() {
	case protoreflect.BoolKind:
		return protoreflect.ValueOfBool(true)
	case protoreflect.EnumKind:
		return protoreflect.ValueOfEnum(1)
	case protoreflect.StringKind:
		return protoreflect.ValueOfString("x")
	case protoreflect.Uint32Kind:
		return protoreflect.ValueOfUint32(1)
	case protoreflect.Sint32Kind:
		return protoreflect.ValueOfInt32(1)
	case protoreflect.Fixed64Kind:
		return protoreflect.ValueOfUint64(1)
	case protoreflect.Int64Kind:
		return protoreflect.ValueOfInt64(1)
	default:
		panic("a new kind of field: " + field.Kind().String())
	}
}

// fill gives every message in a message one of each, and every list one entry. Plain fields stay empty.
func fill(m protoreflect.Message) {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		switch field := fields.Get(i); {
		case field.IsList() && field.Message() != nil:
			fill(m.Mutable(field).List().AppendMutable().Message())
		case field.Message() != nil:
			fill(m.Mutable(field).Message())
		}
	}
}

// changeField changes the plain field or the list that comes after so many others, and returns its name.
func changeField(m protoreflect.Message, left *int) string {
	fields := m.Descriptor().Fields()
	for i := range fields.Len() {
		field := fields.Get(i)
		var inner protoreflect.Message
		switch {
		case field.IsList() && field.Message() != nil:
			inner = m.Mutable(field).List().Get(0).Message()
		case field.Message() != nil:
			inner = m.Mutable(field).Message()
		}
		if inner != nil {
			if path := changeField(inner, left); path != "" {
				return path
			}
		}
		if *left--; *left >= 0 {
			continue
		}
		switch {
		case field.IsList() && field.Message() != nil:
			m.Mutable(field).List().Truncate(0)
		case field.IsList():
			m.Mutable(field).List().Append(other(field))
		case field.Message() != nil:
			m.Clear(field)
		default:
			m.Set(field, other(field))
		}
		return string(field.FullName())
	}
	return ""
}
