package skill

import (
	"reflect"
	"testing"
)

func set(names ...string) map[string]bool {
	out := make(map[string]bool)
	for _, name := range names {
		out[name] = true
	}
	return out
}

// r: top requires mid, mid requires base, side requires base.
var testRequires = Requires{
	"top":  {"mid"},
	"mid":  {"base"},
	"side": {"base"},
}

func TestEnable(t *testing.T) {
	all := func(string) bool { return true }
	next, added, blocked := testRequires.Enable(set("side", "base"), []string{"top"}, all)
	if blocked != nil {
		t.Fatalf("blocked = %v", blocked)
	}
	if want := set("side", "base", "top", "mid"); !reflect.DeepEqual(next, want) {
		t.Errorf("next = %v, want %v", next, want)
	}
	if want := map[string]string{"mid": "top"}; !reflect.DeepEqual(added, want) {
		t.Errorf("added = %v, want %v (base was already enabled)", added, want)
	}

	noBase := func(name string) bool { return name != "base" }
	next, added, blocked = testRequires.Enable(set(), []string{"top"}, noBase)
	if next != nil || added != nil {
		t.Errorf("a blocked Enable returned next=%v added=%v", next, added)
	}
	if want := []Need{{Name: "base", By: "mid"}}; !reflect.DeepEqual(blocked, want) {
		t.Errorf("blocked = %v, want %v", blocked, want)
	}

	start := set("side")
	testRequires.Enable(start, []string{"top"}, all)
	if !reflect.DeepEqual(start, set("side")) {
		t.Errorf("Enable changed its input set: %v", start)
	}
}

func TestDisable(t *testing.T) {
	full := set("top", "mid", "base", "side")

	next, kept := testRequires.Disable(full, []string{"base"})
	if !reflect.DeepEqual(next, full) {
		t.Errorf("next = %v, want base kept", next)
	}
	if kept["base"] == "" || len(kept) != 1 {
		t.Errorf("kept = %v, want base", kept)
	}

	next, kept = testRequires.Disable(full, []string{"top", "mid"})
	if want := set("base", "side"); !reflect.DeepEqual(next, want) || len(kept) != 0 {
		t.Errorf("next = %v kept = %v, want %v and nothing kept", next, kept, want)
	}

	// Disable never adds a requirement that was not enabled.
	next, kept = testRequires.Disable(set("top", "side"), []string{"side"})
	if want := set("top"); !reflect.DeepEqual(next, want) || len(kept) != 0 {
		t.Errorf("next = %v kept = %v, want %v", next, kept, want)
	}
}

func TestDependentsAndClosure(t *testing.T) {
	if got := testRequires.Dependents(set("top", "mid", "side"), "base"); !reflect.DeepEqual(got, []string{"mid", "side"}) {
		t.Errorf("Dependents = %v", got)
	}
	if got := testRequires.Closure([]string{"top"}); !reflect.DeepEqual(got, []string{"base", "mid", "top"}) {
		t.Errorf("Closure = %v", got)
	}
	cyclic := Requires{"a": {"b"}, "b": {"a"}}
	if got := cyclic.Closure([]string{"a"}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("cyclic Closure = %v", got)
	}
}

func TestDescribeNeeds(t *testing.T) {
	if got := DescribeNeeds(map[string]string{"b": "x", "a": "y"}); got != "a (for y), b (for x)" {
		t.Errorf("DescribeNeeds = %q", got)
	}
}
