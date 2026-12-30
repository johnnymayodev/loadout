package settings

import (
	"encoding/json"
	"strings"
	"testing"
)

const managed = `{"attribution": {"commit": "", "pr": ""}}`

func values(t *testing.T, doc string) []Value {
	t.Helper()
	v, err := Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse(%s): %v", doc, err)
	}
	return v
}

func merge(t *testing.T, doc string, want, owned []Value, replace bool) Result {
	t.Helper()
	r, err := Merge([]byte(doc), want, owned, replace)
	if err != nil {
		t.Fatalf("Merge(%s): %v", doc, err)
	}
	if !json.Valid(r.Data) {
		t.Fatalf("Merge(%s) wrote invalid JSON:\n%s", doc, r.Data)
	}
	return r
}

func TestMergeAddsInTheFilesOwnStyle(t *testing.T) {
	for name, tc := range map[string]struct{ in, out string }{
		"empty object": {"{}", "{\n  \"attribution\": {\n    \"commit\": \"\",\n    \"pr\": \"\"\n  }\n}"},
		"two spaces, order and unknown keys": {
			"{\n  \"zeta\": [1,  2],\n  \"alpha\": {\"x\": null}\n}\n",
			"{\n  \"zeta\": [1,  2],\n  \"alpha\": {\"x\": null},\n  \"attribution\": {\n    \"commit\": \"\",\n    \"pr\": \"\"\n  }\n}\n",
		},
		"tabs": {
			"{\n\t\"a\": 1\n}\n",
			"{\n\t\"a\": 1,\n\t\"attribution\": {\n\t\t\"commit\": \"\",\n\t\t\"pr\": \"\"\n\t}\n}\n",
		},
		"CRLF": {
			"{\r\n  \"a\": 1\r\n}\r\n",
			"{\r\n  \"a\": 1,\r\n  \"attribution\": {\r\n    \"commit\": \"\",\r\n    \"pr\": \"\"\r\n  }\r\n}\r\n",
		},
		"compact":       {`{"a":1}`, `{"a":1,"attribution":{"commit":"","pr":""}}`},
		"one line":      {`{"a": 1}`, `{"a": 1, "attribution": {"commit": "", "pr": ""}}`},
		"padded braces": {`{ "a": 1 }`, `{ "a": 1, "attribution": {"commit": "", "pr": ""} }`},
		"other keys in attribution": {
			"{\n  \"attribution\": {\n    \"sessionUrl\": true\n  },\n  \"b\": 2\n}\n",
			"{\n  \"attribution\": {\n    \"sessionUrl\": true,\n    \"commit\": \"\",\n    \"pr\": \"\"\n  },\n  \"b\": 2\n}\n",
		},
		"one-line attribution in a tall file": {
			"{\n  \"attribution\": {\"commit\": \"\"}\n}\n",
			"{\n  \"attribution\": {\"commit\": \"\", \"pr\": \"\"}\n}\n",
		},
		"numbers and strings keep their spelling": {
			"{\n  \"big\": 123456789012345678901234567890,\n  \"f\": 1.10e400,\n  \"s\": \"\\u003ca\\\"}{,\"\n}",
			"{\n  \"big\": 123456789012345678901234567890,\n  \"f\": 1.10e400,\n  \"s\": \"\\u003ca\\\"}{,\",\n  \"attribution\": {\n    \"commit\": \"\",\n    \"pr\": \"\"\n  }\n}",
		},
	} {
		t.Run(name, func(t *testing.T) {
			want := values(t, managed)
			r := merge(t, tc.in, want, nil, false)
			if string(r.Data) != tc.out {
				t.Fatalf("got:\n%s\nwant:\n%s", r.Data, tc.out)
			}
			again := merge(t, string(r.Data), want, r.Owned, false)
			if again.Changed || string(again.Data) != tc.out || !SameValues(again.Owned, r.Owned) {
				t.Errorf("a second merge is not a no-op: %+v", again)
			}
			undone := merge(t, string(r.Data), nil, r.Owned, false)
			if string(undone.Data) != tc.in {
				t.Errorf("undo gave:\n%s\nwant:\n%s", undone.Data, tc.in)
			}
		})
	}
}

func TestMergeCreatesMissingFile(t *testing.T) {
	r, err := Merge(nil, values(t, managed), nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := "{\n  \"attribution\": {\n    \"commit\": \"\",\n    \"pr\": \"\"\n  }\n}\n"; string(r.Data) != want {
		t.Errorf("got:\n%s\nwant:\n%s", r.Data, want)
	}
}

func TestMergeRejectsWhatItCannotMergeInto(t *testing.T) {
	for doc, message := range map[string]string{
		"":                                      "not valid JSON",
		`{"a": 1,}`:                             "not valid JSON",
		"{} // comment":                         "not valid JSON",
		`[]`:                                    "top level is not a JSON object",
		`null`:                                  "top level is not a JSON object",
		`{"attribution": "off"}`:                "attribution is not a JSON object",
		`{"attribution": null}`:                 "attribution is not a JSON object",
		`{"attribution": []}`:                   "attribution is not a JSON object",
		`{"attribution": {}, "attribution":{}}`: "attribution is set more than once",
		`{"attribution": {"pr": 1, "pr": 2}}`:   "attribution.pr is set more than once",
	} {
		for _, replace := range []bool{false, true} {
			if _, err := Merge([]byte(doc), values(t, managed), nil, replace); err == nil || !strings.Contains(err.Error(), message) {
				t.Errorf("Merge(%q, replace %v) error = %v, want %q", doc, replace, err, message)
			}
		}
	}
}

func TestMergeConflicts(t *testing.T) {
	doc := `{"attribution": {"commit": "mine", "x": 1}}`
	r := merge(t, doc, values(t, managed), nil, false)
	if want := `{"attribution": {"commit": "mine", "x": 1, "pr": ""}}`; string(r.Data) != want {
		t.Errorf("got %s, want %s", r.Data, want)
	}
	if len(r.Conflicts) != 1 || r.Conflicts[0].Conflict() != `attribution.commit is "mine", not ""` {
		t.Errorf("conflicts = %v", r.Conflicts)
	}
	if undone := merge(t, string(r.Data), nil, r.Owned, false); string(undone.Data) != doc {
		t.Errorf("undo gave %s, want %s", undone.Data, doc)
	}

	r = merge(t, doc, values(t, managed), nil, true)
	if want := `{"attribution": {"commit": "", "x": 1, "pr": ""}}`; string(r.Data) != want || len(r.Replace) != 1 {
		t.Errorf("replace got %s (%+v), want %s", r.Data, r.Replace, want)
	}
}

func TestMergeFollowsTheManagedSettings(t *testing.T) {
	first := merge(t, `{"keep": 1}`, values(t, `{"a": 1, "o": {"b": [1, 2], "c": true}}`), nil, false)

	// a changes, o.b is dropped, and d is new; the user changed o.c.
	edited := strings.Replace(string(first.Data), `"c": true`, `"c": false`, 1)
	next := values(t, `{"a": 2, "d": {}, "o": {"c": true}}`)
	r := merge(t, edited, next, first.Owned, false)
	if want := `{"keep": 1, "a": 2, "o": {"c": false}, "d": {}}`; string(r.Data) != want {
		t.Errorf("got %s, want %s", r.Data, want)
	}
	if len(r.Update) != 1 || len(r.Remove) != 1 || len(r.Add) != 1 || len(r.Conflicts) != 1 {
		t.Errorf("result = %+v", r)
	}

	// The user's o.c stays, so the object around it does too.
	undone := merge(t, string(r.Data), nil, r.Owned, false)
	if want := `{"keep": 1, "o": {"c": false}}`; string(undone.Data) != want {
		t.Errorf("undo gave %s, want %s", undone.Data, want)
	}
}

func TestUndoLeavesWhatItDoesNotOwn(t *testing.T) {
	want := values(t, managed)
	present := `{"attribution": {"commit": "", "pr": ""}}`
	r := merge(t, present, want, nil, false)
	if r.Changed || len(r.Owned) != 0 || len(r.Present) != 2 {
		t.Fatalf("merging settings that are already there: %+v", r)
	}
	if undone := merge(t, present, nil, r.Owned, false); undone.Changed {
		t.Errorf("undo removed values loadout did not add: %s", undone.Data)
	}

	r = merge(t, `{}`, want, nil, false)
	for doc, out := range map[string]string{
		`{"attribution": {"commit": "mine", "pr": ""}}`:        `{"attribution": {"commit": "mine"}}`,
		`{"attribution": {"commit": "", "pr": "", "x": 9}}`:    `{"attribution": {"x": 9}}`,
		`{"attribution": {"commit": "", "x": 9, "pr": ""}}`:    `{"attribution": {"x": 9}}`,
		`{"attribution": "off"}`:                               `{"attribution": "off"}`,
		`{"other": true}`:                                      `{"other": true}`,
		`{"attribution": {"commit": "", "pr": ""}, "last": 1}`: `{"last": 1}`,
	} {
		if undone := merge(t, doc, nil, r.Owned, false); string(undone.Data) != out {
			t.Errorf("undo of %s gave %s, want %s", doc, undone.Data, out)
		}
	}
}

func TestParse(t *testing.T) {
	for doc, message := range map[string]string{
		`{}`:               "no settings",
		`[1]`:              "top level",
		`{"a": 1, "a": 2}`: "a is set more than once",
		`{`:                "not valid JSON",
	} {
		if _, err := Parse([]byte(doc)); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("Parse(%s) error = %v, want %q", doc, err, message)
		}
	}
	got := values(t, "{\"a\": {\"b\": [1,\n 2]}, \"e\": \"\\u001b[31m\u202e\"}")
	if len(got) != 2 || got[0].String() != "a.b = [1,2]" {
		t.Errorf("values = %v", got)
	}
	if s := got[1].String(); strings.ContainsAny(s, "\x1b\u202e") {
		t.Errorf("unprintable characters reach the terminal: %q", s)
	}
}

// FuzzMerge checks that a merge only ever adds the managed values, and that
// undoing it gives back an equal document.
func FuzzMerge(f *testing.F) {
	for _, seed := range []string{`{}`, `{"a":1}`, "{\n\t\"a\" : [ {}, \"\\\\\" ] ,\"attribution\":{ }\n}", `{"attribution":{"pr":"x"},"b":-0.0}`, "{\"a\"\n:\n1}"} {
		f.Add(seed)
	}
	want, err := Parse([]byte(managed))
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, doc string) {
		r, err := Merge([]byte(doc), want, nil, false)
		if err != nil {
			return
		}
		again, err := Merge(r.Data, want, r.Owned, false)
		if err != nil || again.Changed {
			t.Fatalf("second merge of %q: changed %v, %v", r.Data, again.Changed, err)
		}
		undone, err := Merge(r.Data, nil, r.Owned, false)
		if err != nil || !equal(undone.Data, []byte(doc)) {
			t.Fatalf("%q became %q after an undo (%v)", doc, undone.Data, err)
		}
	})
}
