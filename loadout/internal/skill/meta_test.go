package skill

import (
	"reflect"
	"testing"
	"testing/fstest"
)

func TestParseMeta(t *testing.T) {
	for _, tc := range []struct {
		name, data string
		want       Meta
	}{
		{
			name: "double-quoted usage and plain requires",
			data: "---\nname: a\nmetadata:\n  usage: \"Say \\\"go\\\": it runs.\"\n  requires: b c\n---\n# a\n",
			want: Meta{Usage: `Say "go": it runs.`, Requires: []string{"b", "c"}},
		},
		{
			name: "single-quoted and commas",
			data: "---\nmetadata:\n  usage: 'It''s short.'\n  requires: \"b, c,b\"\n---\n",
			want: Meta{Usage: "It's short.", Requires: []string{"b", "c"}},
		},
		{
			name: "plain value with a comment, invalid and self names dropped",
			data: "---\nmetadata:\n  usage: Plain text # note\n  requires: a ../up ok\n---\n",
			want: Meta{Usage: "Plain text", Requires: []string{"ok"}},
		},
		{
			name: "keys outside metadata are ignored",
			data: "---\nusage: \"top\"\nrequires: x\nmetadata:\n  version: \"1\"\n---\n",
			want: Meta{},
		},
		{
			name: "block values are ignored",
			data: "---\nmetadata:\n  usage: |\n    long\n  requires: b\n---\n",
			want: Meta{Requires: []string{"b"}},
		},
		{
			name: "metadata after the frontmatter is ignored",
			data: "---\nname: a\n---\nmetadata:\n  usage: \"no\"\n",
			want: Meta{},
		},
		{
			name: "no frontmatter",
			data: "# a\n",
			want: Meta{},
		},
		{
			name: "CRLF line endings",
			data: "---\r\nmetadata:\r\n  usage: \"Yes.\"\r\n---\r\n",
			want: Meta{Usage: "Yes."},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseMeta([]byte(tc.data), "a"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ParseMeta = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestReadMeta(t *testing.T) {
	fsys := fstest.MapFS{
		"skills/dev/a/SKILL.md": {Data: []byte("---\nmetadata:\n  requires: a b\n---\n")},
	}
	got, err := ReadMeta(fsys, "skills/dev/a")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Requires, []string{"b"}) {
		t.Errorf("Requires = %v, want [b] (self dropped)", got.Requires)
	}
	if _, err := ReadMeta(fsys, "skills/dev/missing"); err == nil {
		t.Error("ReadMeta of a missing skill succeeded")
	}
}
