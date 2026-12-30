package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// The editor works on the document's bytes, not on a decoded value, so
// everything it does not change keeps its exact spelling: key order,
// whitespace, unknown keys, and numbers too large for a float64.

// member is one "key": value pair, as byte offsets into the document.
type member struct {
	key              string
	keyStart, keyEnd int // the quoted key
	start, end       int // the value
}

// checkObject reports why doc is not one JSON object.
func checkObject(doc []byte) error {
	var raw json.RawMessage
	if err := json.Unmarshal(doc, &raw); err != nil {
		return fmt.Errorf("not valid JSON: %w", err)
	}
	if doc[skipSpace(doc, 0)] != '{' {
		return errors.New("the top level is not a JSON object")
	}
	return nil
}

func skipSpace(doc []byte, i int) int {
	for i < len(doc) && strings.IndexByte(" \t\r\n", doc[i]) >= 0 {
		i++
	}
	return i
}

// stringEnd returns the offset after the string that starts at i.
func stringEnd(doc []byte, i int) int {
	for i++; doc[i] != '"'; i++ {
		if doc[i] == '\\' {
			i++
		}
	}
	return i + 1
}

// valueEnd returns the offset after the value that starts at i.
func valueEnd(doc []byte, i int) int {
	switch doc[i] {
	case '"':
		return stringEnd(doc, i)
	case '{', '[':
		for depth := 0; ; {
			switch doc[i] {
			case '"':
				i = stringEnd(doc, i)
				continue
			case '{', '[':
				depth++
			case '}', ']':
				depth--
			}
			i++
			if depth == 0 {
				return i
			}
		}
	}
	for i < len(doc) && strings.IndexByte(" \t\r\n,]}", doc[i]) < 0 {
		i++
	}
	return i
}

// members lists the object that starts at start, and returns the offset of
// its closing brace. doc must be valid JSON.
func members(doc []byte, start int) (list []member, closing int) {
	i := skipSpace(doc, start+1)
	for doc[i] != '}' {
		m := member{keyStart: i, keyEnd: stringEnd(doc, i)}
		// The key is a valid JSON string, so decoding it cannot fail.
		_ = json.Unmarshal(doc[m.keyStart:m.keyEnd], &m.key)
		colon := skipSpace(doc, m.keyEnd)
		m.start = skipSpace(doc, colon+1)
		m.end = valueEnd(doc, m.start)
		list = append(list, m)
		i = skipSpace(doc, m.end)
		if doc[i] == ',' {
			i = skipSpace(doc, i+1)
		}
	}
	return list, i
}

// location is where a path leads in a document.
type location struct {
	object int // offset of the deepest object on the path
	depth  int // index in the path of the key looked up in that object
	index  int // the last key's member in the object, or -1 when missing
	value  member
}

// errNotObject means a value on the way to a setting is not an object, so
// the setting has nowhere to go.
type errNotObject struct{ path []string }

func (e errNotObject) Error() string { return displayPath(e.path) + " is not a JSON object" }

// locate follows path from the document's top-level object. A key that
// occurs twice in one object is an error, because which one counts is
// ambiguous.
func locate(doc []byte, path []string) (location, error) {
	object := skipSpace(doc, 0)
	for depth, key := range path {
		loc := location{object: object, depth: depth, index: -1}
		list, _ := members(doc, object)
		for i, m := range list {
			if m.key != key {
				continue
			}
			if loc.index >= 0 {
				return loc, fmt.Errorf("%s is set more than once", displayPath(path[:depth+1]))
			}
			loc.index, loc.value = i, m
		}
		if loc.index < 0 || depth == len(path)-1 {
			return loc, nil
		}
		if doc[loc.value.start] != '{' {
			return loc, errNotObject{path[:depth+1]}
		}
		object = loc.value.start
	}
	return location{}, errors.New("empty setting path")
}

func splice(doc []byte, start, end int, text string) []byte {
	out := make([]byte, 0, len(doc)-(end-start)+len(text))
	out = append(out, doc[:start]...)
	out = append(out, text...)
	return append(out, doc[end:]...)
}

// set writes value at path, creating the missing objects on the way.
func set(doc []byte, path []string, value []byte) ([]byte, error) {
	style := styleOf(doc)
	for {
		loc, err := locate(doc, path)
		if err != nil {
			return nil, err
		}
		last := loc.depth == len(path)-1
		switch {
		case loc.index >= 0:
			return splice(doc, loc.value.start, loc.value.end, string(value)), nil
		case last:
			return insert(doc, loc.object, path[loc.depth], string(value), style)
		}
		if doc, err = insert(doc, loc.object, path[loc.depth], "{}", style); err != nil {
			return nil, err
		}
	}
}

// style is how a document is laid out, taken from its first member.
type style struct {
	newline string // "" when the document is on one line
	indent  string // one level
	colon   string // between a key and its value
}

func styleOf(doc []byte) style {
	newline := "\n"
	if bytes.Contains(doc, []byte("\r\n")) {
		newline = "\r\n"
	}
	root := skipSpace(doc, 0)
	list, _ := members(doc, root)
	if len(list) == 0 {
		return style{newline: newline, indent: "  ", colon: ": "}
	}
	first := list[0]
	s := style{colon: string(doc[first.keyEnd:first.start])}
	lead := string(doc[root+1 : first.keyStart])
	if i := strings.LastIndexByte(lead, '\n'); i >= 0 {
		s.newline, s.indent = newline, lead[i+1:]
	}
	return s
}

// insert appends a member to the object that starts at object.
func insert(doc []byte, object int, key, value string, s style) ([]byte, error) {
	var quoted bytes.Buffer
	enc := json.NewEncoder(&quoted)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(key); err != nil {
		return nil, err
	}
	pair := strings.TrimSpace(quoted.String()) + s.colon + value

	list, closing := members(doc, object)
	if len(list) == 0 {
		if s.newline != "" {
			outer := lineIndent(doc, object)
			pair = s.newline + outer + s.indent + pair + s.newline + outer
		}
		return splice(doc, object+1, closing, pair), nil
	}

	// Separate the new member the way the last one is.
	last := list[len(list)-1]
	from := object + 1
	if len(list) > 1 {
		from = list[len(list)-2].end
	}
	lead := strings.TrimLeft(string(doc[from:last.keyStart]), " \t\r\n")
	lead = strings.TrimPrefix(lead, ",")
	if len(list) == 1 {
		lead = string(doc[from:last.keyStart])
		if !strings.Contains(lead, "\n") {
			lead = ""
			if strings.HasSuffix(s.colon, " ") {
				lead = " "
			}
		}
	}
	return splice(doc, last.end, last.end, ","+lead+pair), nil
}

// lineIndent returns the leading whitespace of the line that holds offset.
func lineIndent(doc []byte, offset int) string {
	start := bytes.LastIndexByte(doc[:offset], '\n') + 1
	end := start
	for doc[end] == ' ' || doc[end] == '\t' {
		end++
	}
	return string(doc[start:end])
}

// remove deletes the member at loc, which must exist.
func remove(doc []byte, loc location) []byte {
	list, closing := members(doc, loc.object)
	switch {
	case len(list) == 1:
		return splice(doc, loc.object+1, closing, "")
	case loc.index == len(list)-1:
		return splice(doc, list[loc.index-1].end, loc.value.end, "")
	}
	return splice(doc, loc.value.keyStart, list[loc.index+1].keyStart, "")
}

// equal reports whether two JSON values mean the same, comparing numbers by
// their spelling.
func equal(a, b []byte) bool {
	decode := func(raw []byte) (any, error) {
		var v any
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.UseNumber()
		return v, dec.Decode(&v)
	}
	x, errX := decode(a)
	y, errY := decode(b)
	return errX == nil && errY == nil && reflect.DeepEqual(x, y)
}
