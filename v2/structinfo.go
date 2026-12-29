package json

import (
	"encoding/json/jsontext"
	"reflect"
	"slices"
	"strings"
	"sync"
)

// structInfo describes what the observer needs to know about the members
// that stdlib writes for a struct type: their tags, and whether an embedded
// fallback can write members of its own. It is computed as stdlib computes
// its own field list, for struct types that need it.
type structInfo struct {
	fields []fieldInfo    // In the order stdlib writes them.
	byName map[string]int // Index into fields.
	embed  fallbackKind   // The struct's embedded fallback, if any.
}

type fallbackKind uint8

const (
	noFallback fallbackKind = iota
	// mapFallback marshals each member value through the marshal
	// functions, so the observer sees them.
	mapFallback
	// rawFallback, an embedded jsontext.Value, writes its members without
	// any marshal call.
	rawFallback
)

type fieldInfo struct {
	typ       reflect.Type
	omitempty bool
	stringTag bool
	format    bool
}

// risky reports whether stdlib, given an empty value for the field, would
// omit it without marshaling it, but would fail or write a non-empty value
// if it did marshal it. With a marshal function that matches every type,
// stdlib marshals it. A type with a marshal method of its own is always
// marshaled.
func (f *fieldInfo) risky() bool {
	return f.omitempty && (f.stringTag || f.format) && emptyKind(f.typ.Kind()) && !hasAnyMethod(f.typ)
}

// emptyKind reports whether stdlib checks a value of kind k for emptiness
// before it marshals an omitempty field.
func emptyKind(k reflect.Kind) bool {
	switch k {
	case reflect.String, reflect.Map, reflect.Array, reflect.Slice, reflect.Pointer, reflect.Interface:
		return true
	default:
		return false
	}
}

// isEmpty reports whether v is empty as stdlib's omitempty fast path
// judges it, for a value of a kind that emptyKind accepts.
func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		return v.IsNil()
	default:
		return v.Len() == 0
	}
}

var structInfos sync.Map // reflect.Type to *structInfo, nil if not needed.

// structInfoFor returns the members of struct type t, or nil if none of
// them needs the observer's attention.
func structInfoFor(t reflect.Type) *structInfo {
	if v, ok := structInfos.Load(t); ok {
		return v.(*structInfo) //nolint:forcetypeassert,errcheck // Only *structInfo is stored.
	}
	info := makeStructInfo(t)
	v, _ := structInfos.LoadOrStore(t, info)
	return v.(*structInfo) //nolint:forcetypeassert,errcheck // Only *structInfo is stored.
}

type candidate struct {
	index   []int
	name    string
	hasName bool
	embed   bool
	fieldInfo
}

// makeStructInfo follows stdlib's makeStructFields: a breadth-first walk of
// the embedded structs, then the dominant field for each name, in index
// order. A struct that stdlib rejects gets an error before any member is
// written, so this need not match stdlib for it.
func makeStructInfo(root reflect.Type) *structInfo {
	type entry struct {
		typ   reflect.Type
		index []int
		visit bool
	}
	queue := []entry{{root, nil, true}}
	seen := map[reflect.Type]bool{root: true}
	var all []candidate
	embed := noFallback
	for len(queue) > 0 {
		qe := queue[0]
		queue = queue[1:]
		for i := range qe.typ.NumField() {
			sf := qe.typ.Field(i)
			c, ignored, ok := parseField(sf)
			if !ok {
				return nil // stdlib reports the malformed tag
			}
			if ignored {
				continue
			}
			c.index = append(slices.Clip(qe.index), i)
			tf := sf.Type
			if tf.Kind() == reflect.Pointer {
				tf = tf.Elem()
			}
			if c.embedded(sf) {
				switch {
				case tf.Kind() == reflect.Struct && tf != jsontextValueType:
					if qe.visit {
						queue = append(queue, entry{tf, c.index, !seen[tf]})
					}
					seen[tf] = true
				case tf == jsontextValueType:
					embed = rawFallback
				case tf.Kind() == reflect.Map:
					embed = max(embed, mapFallback)
				}
				continue
			}
			all = append(all, c)
		}
	}

	// The dominant field for a name is the only one at the shallowest
	// depth, or the only one there with a name from its tag.
	slices.SortStableFunc(all, cmpCandidates)
	var fields []candidate
	for i := 0; i < len(all); {
		j := i + 1
		for j < len(all) && all[j].name == all[i].name {
			j++
		}
		if dominant, ok := dominantField(all[i:j]); ok {
			fields = append(fields, dominant)
		}
		i = j
	}
	slices.SortFunc(fields, func(x, y candidate) int { return slices.Compare(x.index, y.index) })

	info := &structInfo{byName: make(map[string]int, len(fields)), embed: embed}
	var needed bool
	for i, f := range fields {
		info.fields = append(info.fields, f.fieldInfo)
		info.byName[f.name] = i
		needed = needed || f.risky() || f.stringTag || f.format || (embed == rawFallback && f.omitempty)
	}
	if !needed {
		return nil
	}
	return info
}

// cmpCandidates orders by name, then depth, then tagged names first.
func cmpCandidates(x, y candidate) int {
	if c := strings.Compare(x.name, y.name); c != 0 {
		return c
	}
	if c := len(x.index) - len(y.index); c != 0 {
		return c
	}
	switch {
	case x.hasName && !y.hasName:
		return -1
	case !x.hasName && y.hasName:
		return +1
	}
	return 0
}

func dominantField(fs []candidate) (candidate, bool) {
	if len(fs) > 1 && len(fs[0].index) == len(fs[1].index) && fs[0].hasName == fs[1].hasName {
		return candidate{}, false
	}
	return fs[0], true
}

// embedded reports whether stdlib embeds the field's members in place of
// writing it as a member.
func (c *candidate) embedded(sf reflect.StructField) bool {
	return (sf.Anonymous && !c.hasName) || c.embed
}

// parseField reads the json tag of sf as stdlib's parseFieldOptions does,
// as far as the observer needs. It reports false for a tag it can't read,
// which stdlib rejects.
func parseField(sf reflect.StructField) (c candidate, ignored, ok bool) {
	tag, hasTag := sf.Tag.Lookup("json")
	if tag == "-" {
		return c, true, true
	}
	if !sf.IsExported() && !sf.Anonymous {
		return c, true, !hasTag
	}
	c.name = sf.Name
	c.typ = sf.Type
	if tag != "" && !strings.HasPrefix(tag, ",") {
		n := strings.IndexByte(tag, ',')
		if n < 0 {
			n = len(tag)
		}
		if strings.ContainsAny(tag[:n], "\\'\"`") {
			return c, false, false
		}
		c.name, c.hasName = tag[:n], true
		tag = tag[n:]
	}
	for _, opt := range strings.Split(strings.TrimPrefix(tag, ","), ",") {
		switch {
		case opt == "embed":
			c.embed = true
		case opt == "omitempty":
			c.omitempty = true
		case opt == "string":
			c.stringTag = true
		case strings.HasPrefix(opt, "format:"):
			// The format option is last, and its value may hold commas.
			c.format = true
			return c, false, true
		}
	}
	return c, false, true
}

var jsontextValueType = reflect.TypeFor[jsontext.Value]()
