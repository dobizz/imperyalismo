package mcpserver

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// Some arguments are whole messages of the protocol, such as the terms of a treaty. They have the form in which the tools that
// read show them, see shape.go, so that an agent can send back what it was shown. This is the way back.

// parse sets the fields of a message from what plain would have made of it. It refuses what the message could not say. Whether
// that makes sense, the match decides.
func parse(m protoreflect.Message, data []byte, where string) error {
	var fields map[string]json.RawMessage
	if err := unmarshal(data, &fields); err != nil || fields == nil {
		return problem(where + " must be an object.")
	}
	for name, value := range fields {
		at := where + "." + name
		f := m.Descriptor().Fields().ByName(protoreflect.Name(name))
		if f == nil {
			return problem(where + " has a field that is not known. The description of the tool says which there are.")
		}
		if one := f.ContainingOneof(); one != nil && m.WhichOneof(one) != nil {
			return problem(where + " can have only one of the fields that exclude each other.")
		}
		if !f.IsList() {
			parsed, err := parseValue(f, m.NewField(f), value, at)
			if err != nil {
				return err
			}
			m.Set(f, parsed)
			continue
		}
		var values []json.RawMessage
		if err := unmarshal(value, &values); err != nil {
			return problem(at + " must be a list.")
		}
		list := m.NewField(f).List()
		for i, value := range values {
			parsed, err := parseValue(f, list.NewElement(), value, fmt.Sprintf("%s[%d]", at, i))
			if err != nil {
				return err
			}
			list.Append(parsed)
		}
		m.Set(f, protoreflect.ValueOfList(list))
	}
	return nil
}

// parseValue returns the value of a field that is no list, or of an entry of one. fresh is an empty one.
func parseValue(f protoreflect.FieldDescriptor, fresh protoreflect.Value, data []byte, where string) (protoreflect.Value, error) {
	bad := func(what string) (protoreflect.Value, error) {
		return protoreflect.Value{}, problem(where + " must be " + what + ".")
	}
	switch f.Kind() {
	case protoreflect.MessageKind:
		return fresh, parse(fresh.Message(), data, where)
	case protoreflect.BoolKind:
		var is bool
		if unmarshal(data, &is) != nil {
			return bad("true or false")
		}
		return protoreflect.ValueOfBool(is), nil
	case protoreflect.EnumKind, protoreflect.StringKind:
		var text string
		if unmarshal(data, &text) != nil {
			return bad("text")
		}
		if f.Kind() == protoreflect.StringKind {
			return protoreflect.ValueOfString(text), nil
		}
		number, ok := enumNumber(f.Enum(), text)
		if !ok {
			return bad("one of the names in the description of the tool")
		}
		return protoreflect.ValueOfEnum(number), nil
	}
	var number int64
	if unmarshal(data, &number) != nil {
		return bad("a whole number")
	}
	switch f.Kind() {
	case protoreflect.Uint32Kind:
		if number == int64(uint32(number)) { //nolint:gosec // That is the question.
			return protoreflect.ValueOfUint32(uint32(number)), nil //nolint:gosec // It fits.
		}
	case protoreflect.Sint32Kind:
		if number == int64(int32(number)) { //nolint:gosec // That is the question.
			return protoreflect.ValueOfInt32(int32(number)), nil //nolint:gosec // It fits.
		}
	case protoreflect.Int64Kind:
		return protoreflect.ValueOfInt64(number), nil
	default: // A test makes sure that no argument has another kind.
		return protoreflect.Value{}, fmt.Errorf("an argument cannot be a %s", f.Kind())
	}
	return bad("a number in range")
}

// unmarshal does not take null for a value, as json.Unmarshal does.
func unmarshal(data []byte, into any) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		return strconv.ErrSyntax
	}
	return json.Unmarshal(data, into)
}

// enumNumber is the way back from enumName. The first value, which means nothing, has no name.
func enumNumber(d protoreflect.EnumDescriptor, name string) (protoreflect.EnumNumber, bool) {
	for i := range d.Values().Len() {
		if v := d.Values().Get(i); v.Number() != 0 && enumName(v) == name {
			return v.Number(), true
		}
	}
	return 0, false
}

// enumNames returns all names of an enum.
func enumNames(d protoreflect.EnumDescriptor) (names []string) {
	for i := range d.Values().Len() {
		if v := d.Values().Get(i); v.Number() != 0 {
			names = append(names, enumName(v))
		}
	}
	return names
}

// form returns the schema of a message as an argument, with the messages inside it. Of fields that exclude each other it says so.
func form(d protoreflect.MessageDescriptor) map[string]any {
	properties := map[string]any{}
	description := ""
	for i := range d.Fields().Len() {
		f := d.Fields().Get(i)
		var value map[string]any
		switch f.Kind() {
		case protoreflect.MessageKind:
			value = form(f.Message())
		case protoreflect.EnumKind:
			value = map[string]any{"type": "string", "enum": enumNames(f.Enum())}
		case protoreflect.StringKind:
			value = map[string]any{"type": "string"}
		case protoreflect.BoolKind:
			value = map[string]any{"type": "boolean"}
		default:
			value = map[string]any{"type": "integer"}
		}
		if f.IsList() {
			value = map[string]any{"type": "array", "items": value}
		}
		if text := words[string(d.Name())+"."+string(f.Name())]; text != "" {
			value["description"] = text
		}
		properties[string(f.Name())] = value
	}
	if ones := d.Oneofs(); ones.Len() > 0 {
		description = "Has exactly one of:"
		for i := range ones.Get(0).Fields().Len() {
			if i > 0 {
				description += ","
			}
			description += " " + string(ones.Get(0).Fields().Get(i).Name())
		}
		description += "."
	}
	out := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	if description != "" {
		out["description"] = description
	}
	return out
}
