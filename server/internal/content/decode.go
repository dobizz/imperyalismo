package content

import (
	"cmp"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v4"
)

// intPattern allows one spelling per number. YAML also has forms that are easy to misread, such as
// 010 for eight.
var intPattern = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)

// decoder turns the YAML nodes of one file into Go values and reports what does not fit.
type decoder struct {
	*loader
	file string
}

func (d *decoder) reportAt(n *yaml.Node, field, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if field != "" {
		message = field + ": " + message
	}
	d.report(position{d.file, n.Line}, "%s", message)
}

// plain reports YAML features that hide or change what a reader sees.
func (d *decoder) plain(n *yaml.Node, field string) bool {
	switch {
	case n.Kind == yaml.AliasNode, n.Anchor != "":
		d.reportAt(n, field, "YAML anchors and aliases are not allowed")
	case n.Style&yaml.TaggedStyle != 0, n.Tag == "!":
		d.reportAt(n, field, "YAML tags are not allowed")
	default:
		return true
	}
	return false
}

// decode stores n in v, which must be settable. The field is the path to n within its entry. It
// returns false if it reported a problem with n itself.
func (d *decoder) decode(n *yaml.Node, v reflect.Value, field string) bool {
	if !d.plain(n, field) {
		return false
	}
	switch v.Kind() {
	case reflect.Struct:
		return d.decodeStruct(n, v, field)
	case reflect.Slice:
		return d.decodeSlice(n, v, field)
	case reflect.String:
		return d.decodeString(n, v, field)
	case reflect.Bool:
		if n.ShortTag() != "!!bool" {
			d.reportAt(n, field, "must be true or false, not %s", describe(n))
			return false
		}
		v.SetBool(strings.EqualFold(n.Value, "true"))
		return true
	case reflect.Int64:
		return d.decodeInt(n, v, field)
	default:
		panic(fmt.Sprintf("content: unsupported field type %s", v.Type()))
	}
}

func (d *decoder) decodeInt(n *yaml.Node, v reflect.Value, field string) bool {
	if n.ShortTag() != "!!int" && n.ShortTag() != "!!float" {
		d.reportAt(n, field, "must be a whole number, not %s", describe(n))
		return false
	}
	if !intPattern.MatchString(n.Value) {
		d.reportAt(n, field, "must be a whole number in plain decimal digits, not %s", n.Value)
		return false
	}
	i, err := strconv.ParseInt(n.Value, 10, 64)
	if err != nil {
		d.reportAt(n, field, "number %s is out of range", n.Value)
		return false
	}
	v.SetInt(i)
	return true
}

func (d *decoder) decodeString(n *yaml.Node, v reflect.Value, field string) bool {
	switch {
	case n.Kind == yaml.ScalarNode && n.ShortTag() != "!!str" && n.ShortTag() != "!!null":
		d.reportAt(n, field, "must be text, but YAML reads %s as another type: put it in quotes", n.Value)
		return false
	case n.ShortTag() != "!!str":
		d.reportAt(n, field, "must be text, not %s", describe(n))
		return false
	case strings.TrimSpace(n.Value) == "":
		d.reportAt(n, field, "must not be blank")
		return false
	case strings.ContainsFunc(n.Value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }):
		d.reportAt(n, field, "must not contain control characters")
		return false
	}
	v.SetString(n.Value)
	if ref, ok := v.Interface().(reference); ok {
		d.uses = append(d.uses, use{position{d.file, n.Line}, field, ref.refersTo(), n.Value})
	}
	return true
}

func (d *decoder) decodeSlice(n *yaml.Node, v reflect.Value, field string) bool {
	if n.Kind != yaml.SequenceNode {
		d.reportAt(n, field, "must be a list, not %s", describe(n))
		return false
	}
	list := reflect.MakeSlice(v.Type(), len(n.Content), len(n.Content))
	isRef := v.Type().Elem().Implements(reflect.TypeFor[reference]())
	seen := map[string]bool{}
	for i, item := range n.Content {
		at := fmt.Sprintf("%s[%d]", field, i)
		if !d.decode(item, list.Index(i), at) || !isRef {
			continue
		}
		if seen[item.Value] {
			d.reportAt(item, at, "%q is listed more than once", item.Value)
		}
		seen[item.Value] = true
	}
	v.Set(list)
	return true
}

func (d *decoder) decodeStruct(n *yaml.Node, v reflect.Value, field string) bool {
	if n.Kind != yaml.MappingNode {
		d.reportAt(n, field, "must be a set of named fields, not %s", describe(n))
		return false
	}
	schema := map[string]schemaField{}
	for _, f := range schemaOf(v.Type()) {
		schema[f.name] = f
	}
	given := map[string]*yaml.Node{}
	failed := map[string]bool{} // fields with a problem already, so rules about them would only add noise
	for i := 0; i < len(n.Content); i += 2 {
		key, value := n.Content[i], n.Content[i+1]
		if !d.plain(key, field) {
			continue
		}
		if key.Kind != yaml.ScalarNode {
			d.reportAt(key, field, "a field name must be text, not %s", describe(key))
			continue
		}
		name, at := key.Value, join(field, key.Value)
		if first, taken := given[name]; taken {
			d.reportAt(key, at, "field is given more than once, first on line %d", first.Line)
			continue
		}
		given[name] = key
		f, known := schema[name]
		if !known {
			d.reportAt(key, "", "unknown field %q", at)
			continue
		}
		target := v.FieldByIndex(f.index)
		if !d.decode(value, target, at) {
			failed[name] = true
		} else if !f.optional && target.Kind() == reflect.Slice && target.Len() == 0 {
			d.reportAt(value, at, "must have at least one item")
		}
	}
	for _, f := range schemaOf(v.Type()) {
		if given[f.name] == nil && !f.optional {
			failed[f.name] = true
			d.reportAt(n, "", "missing field %q", join(field, f.name))
		}
	}
	for _, broken := range violations(v) {
		if failed[broken.field] {
			continue
		}
		at := field // a rule about the whole struct names no field
		if broken.field != "" {
			at = join(field, broken.field)
		}
		d.reportAt(cmp.Or(given[broken.field], n), at, "%s", broken.message)
	}
	return true
}

// violations runs the validate methods of a struct and of the structs embedded in it.
func violations(v reflect.Value) []violation {
	var out []violation
	if r, ok := v.Interface().(validator); ok {
		out = r.validate()
	}
	for i := range v.NumField() {
		if v.Type().Field(i).Anonymous {
			out = append(out, violations(v.Field(i))...)
		}
	}
	return out
}

// schemaField is one field that a content struct accepts.
type schemaField struct {
	name     string
	index    []int
	optional bool
}

// schemaOf lists the fields of a content struct, including those of embedded structs.
func schemaOf(t reflect.Type) []schemaField {
	var out []schemaField
	for _, f := range reflect.VisibleFields(t) {
		if f.Anonymous {
			continue
		}
		name, option, _ := strings.Cut(f.Tag.Get("content"), ",")
		out = append(out, schemaField{name, f.Index, option == "optional"})
	}
	return out
}

func join(parent, name string) string {
	if parent == "" {
		return name
	}
	return parent + "." + name
}

// describe names what the author wrote, for messages.
func describe(n *yaml.Node) string {
	switch {
	case n.Kind == yaml.SequenceNode:
		return "a list"
	case n.Kind == yaml.MappingNode:
		return "a set of named fields"
	case n.ShortTag() == "!!null":
		return "an empty value"
	}
	return strconv.Quote(n.Value)
}
