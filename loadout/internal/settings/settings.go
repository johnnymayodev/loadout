// Package settings merges a set of managed values into a JSON settings file
// that the user and the harness also write to. It only computes the new
// document; reading and writing the file is the planner's job.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// Value is one setting: the keys that lead to it and its JSON value. An empty
// string is a value like any other.
type Value struct {
	Path  []string        `json:"path"`
	Value json.RawMessage `json:"value"`
}

func (v Value) String() string { return displayPath(v.Path) + " = " + display(string(v.Value)) }

// Change is a setting whose value in the file differs from the managed one.
type Change struct {
	Value
	Old json.RawMessage
}

func (c Change) String() string {
	return displayPath(c.Path) + ": " + display(string(c.Old)) + " → " + display(string(c.Value.Value))
}

// Conflict describes a change that was not made.
func (c Change) Conflict() string {
	return displayPath(c.Path) + " is " + display(string(c.Old)) + ", not " + display(string(c.Value.Value))
}

// Parse reads a file of managed settings and returns its values. Objects are
// followed down to the values inside them, so each value is merged on its
// own; anything else, including an array or an empty object, is one value.
func Parse(data []byte) ([]Value, error) {
	if err := checkObject(data); err != nil {
		return nil, err
	}
	var values []Value
	var walk func(object int, path []string) error
	walk = func(object int, path []string) error {
		list, _ := members(data, object)
		seen := make(map[string]bool)
		for _, m := range list {
			at := append(slices.Clone(path), m.key)
			if seen[m.key] {
				return fmt.Errorf("%s is set more than once", displayPath(at))
			}
			seen[m.key] = true
			if data[m.start] == '{' {
				if inner, _ := members(data, m.start); len(inner) > 0 {
					if err := walk(m.start, at); err != nil {
						return err
					}
					continue
				}
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, data[m.start:m.end]); err != nil {
				return err
			}
			values = append(values, Value{Path: at, Value: compact.Bytes()})
		}
		return nil
	}
	if err := walk(skipSpace(data, 0), nil); err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return nil, errors.New("no settings")
	}
	return values, nil
}

// Result is a computed merge.
type Result struct {
	// Data is the new document. It is the input itself when nothing changes.
	Data    []byte
	Changed bool

	Add       []Value  // missing from the file
	Update    []Change // loadout's own older value, now out of date
	Replace   []Change // someone else's value, replaced on request
	Remove    []Value  // loadout's own value, no longer wanted
	Present   []Value  // already in the file
	Conflicts []Change // someone else's value, left alone
	// Kept are values loadout added that were changed since; they are no
	// longer loadout's and stay.
	Kept []Value

	// Owned is what loadout put in the file and is still there. An object
	// created to hold a value is recorded, before the value, as {}.
	Owned []Value
}

// emptyObject is the recorded value of an object created to hold a setting.
var emptyObject = json.RawMessage("{}")

// Merge computes doc with every wanted value in it. A nil doc means there is
// no file yet. owned is the Owned list of the previous merge: only those
// values are updated or removed, and only while they are unchanged. A
// different value that is not loadout's is a conflict and stays, unless
// replace is true. With no wanted values, Merge undoes the previous merge.
//
// A document that is not a JSON object, or that has something other than an
// object where a wanted value's parent belongs, is an error.
func Merge(doc []byte, want, owned []Value, replace bool) (Result, error) {
	r := Result{Data: doc}
	work := doc
	if doc == nil {
		work = []byte("{}\n")
	}
	if err := checkObject(work); err != nil {
		return Result{}, err
	}

	// Values that are no longer wanted go first, innermost first, so an
	// object loadout created is empty by the time it is looked at.
	for _, o := range slices.Backward(owned) {
		if wanted(want, o) {
			continue
		}
		container := equal(o.Value, emptyObject)
		loc, err := locate(work, o.Path)
		if errors.As(err, new(errNotObject)) {
			loc.index = -1
		} else if err != nil {
			return Result{}, err
		}
		switch {
		case loc.index >= 0 && equal(work[loc.value.start:loc.value.end], o.Value):
			work = remove(work, loc)
			r.Changed = true
			if !container {
				r.Remove = append(r.Remove, o)
			}
		case !container && (loc.index >= 0 || err != nil):
			r.Kept = append(r.Kept, o)
		}
	}
	slices.Reverse(r.Remove)
	slices.Reverse(r.Kept)

	own := func(v Value) {
		if _, ok := find(r.Owned, v.Path); !ok {
			r.Owned = append(r.Owned, v)
		}
	}
	for _, w := range want {
		loc, err := locate(work, w.Path)
		if err != nil {
			return Result{}, err
		}
		// Objects above the value: loadout's own when it creates them now, or
		// created them before and they are still there.
		for depth := 1; depth < len(w.Path); depth++ {
			parent := Value{Path: w.Path[:depth], Value: emptyObject}
			missing := loc.index < 0 && depth > loc.depth
			if _, before := find(owned, parent.Path); before || missing {
				own(parent)
			}
		}

		previous, had := find(owned, w.Path)
		if loc.index < 0 {
			if work, err = set(work, w.Path, w.Value); err != nil {
				return Result{}, err
			}
			r.Changed = true
			r.Add = append(r.Add, w)
			own(w)
			continue
		}

		current := json.RawMessage(bytes.Clone(work[loc.value.start:loc.value.end]))
		ours := had && equal(previous.Value, current)
		change := Change{Value: w, Old: current}
		switch {
		case equal(current, w.Value):
			r.Present = append(r.Present, w)
			if ours {
				own(previous)
			}
			continue
		case ours:
			r.Update = append(r.Update, change)
		case replace:
			r.Replace = append(r.Replace, change)
		default:
			r.Conflicts = append(r.Conflicts, change)
			continue
		}
		if work, err = set(work, w.Path, w.Value); err != nil {
			return Result{}, err
		}
		r.Changed = true
		own(w)
	}

	if r.Changed {
		if err := checkObject(work); err != nil {
			return Result{}, fmt.Errorf("internal error: the merged settings are %w", err)
		}
		r.Data = work
	}
	return r, nil
}

// wanted reports whether o is still needed: a wanted value has its path, or o
// is an object created above one.
func wanted(want []Value, o Value) bool {
	for _, w := range want {
		if slices.Equal(w.Path, o.Path) {
			return true
		}
		if len(w.Path) > len(o.Path) && slices.Equal(w.Path[:len(o.Path)], o.Path) && equal(o.Value, emptyObject) {
			return true
		}
	}
	return false
}

func find(values []Value, path []string) (Value, bool) {
	for _, v := range values {
		if slices.Equal(v.Path, path) {
			return v, true
		}
	}
	return Value{}, false
}

// SameValues reports whether two Owned lists are the same.
func SameValues(a, b []Value) bool {
	return slices.EqualFunc(a, b, func(x, y Value) bool {
		return slices.Equal(x.Path, y.Path) && equal(x.Value, y.Value)
	})
}

func displayPath(path []string) string { return display(strings.Join(path, ".")) }

// display escapes characters that are not printable, so neither the source
// nor the settings file can send escape sequences to the terminal.
func display(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}
