package skill

import (
	"fmt"
	"sort"
	"strings"
)

// Requires maps a skill name to the names of the skills it requires. Both
// tabs and the link commands use it on a set of enabled skill names: the
// skills in the store, or the skills linked into one harness.
type Requires map[string][]string

// Need is a required skill: Name is required by By.
type Need struct {
	Name, By string
}

// Enable returns set with names added, along with every skill they require,
// directly or through other required skills. added maps each name it pulled
// in to a skill that requires it. When can refuses a required skill, next is
// nil and blocked lists the refused needs.
func (r Requires) Enable(set map[string]bool, names []string, can func(string) bool) (next map[string]bool, added map[string]string, blocked []Need) {
	next = copySet(set)
	for _, name := range names {
		next[name] = true
	}
	added, blocked = r.close(next, names, can)
	if len(blocked) > 0 {
		return nil, nil, blocked
	}
	for _, name := range names {
		delete(added, name)
	}
	return next, added, nil
}

// Disable returns set without names, except for the names a remaining
// skill still requires: kept maps each of those to a skill that requires
// it. Disable never adds a skill that was not in set.
func (r Requires) Disable(set map[string]bool, names []string) (next map[string]bool, kept map[string]string) {
	next = copySet(set)
	for _, name := range names {
		delete(next, name)
	}
	kept, _ = r.close(next, sortedNames(next), func(name string) bool { return set[name] })
	return next, kept
}

// Dependents returns the members of set that require name directly, sorted.
func (r Requires) Dependents(set map[string]bool, name string) []string {
	var out []string
	for member := range set {
		for _, req := range r[member] {
			if req == name {
				out = append(out, member)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

// Closure returns names and every skill they require, directly or through
// other required skills, sorted.
func (r Requires) Closure(names []string) []string {
	set := make(map[string]bool)
	for _, name := range names {
		set[name] = true
	}
	r.close(set, names, func(string) bool { return true })
	return sortedNames(set)
}

// close adds to set, in place, every skill the start names require,
// transitively, when can allows it.
func (r Requires) close(set map[string]bool, start []string, can func(string) bool) (added map[string]string, blocked []Need) {
	added = make(map[string]string)
	queue := append([]string(nil), start...)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		for _, req := range r[name] {
			if set[req] {
				continue
			}
			if !can(req) {
				blocked = append(blocked, Need{Name: req, By: name})
				continue
			}
			set[req] = true
			added[req] = name
			queue = append(queue, req)
		}
	}
	return added, blocked
}

// DescribeNeeds renders needs as "a (for b), c (for d)", sorted by name.
func DescribeNeeds(needs map[string]string) string {
	parts := make([]string, 0, len(needs))
	for _, name := range sortedNames(boolSet(needs)) {
		parts = append(parts, fmt.Sprintf("%s (for %s)", name, needs[name]))
	}
	return strings.Join(parts, ", ")
}

func copySet(set map[string]bool) map[string]bool {
	out := make(map[string]bool, len(set))
	for name, on := range set {
		if on {
			out[name] = true
		}
	}
	return out
}

func boolSet(m map[string]string) map[string]bool {
	out := make(map[string]bool, len(m))
	for name := range m {
		out[name] = true
	}
	return out
}

func sortedNames(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for name, on := range set {
		if on {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
