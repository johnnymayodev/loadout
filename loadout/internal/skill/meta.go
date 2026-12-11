package skill

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// maxMetaBytes caps how much of a SKILL.md is read for its frontmatter.
const maxMetaBytes = 64 << 10

// Meta is what loadout reads from the metadata map in a SKILL.md
// frontmatter: metadata.usage, a short note on how to use the skill, and
// metadata.requires, the space- or comma-separated names of the skills it
// needs.
type Meta struct {
	Usage    string
	Requires []string
}

// ReadMeta reads the metadata of the skill directory dir in fsys. A missing
// or unreadable SKILL.md is an error; a file without metadata is not.
func ReadMeta(fsys fs.FS, dir string) (Meta, error) {
	f, err := fsys.Open(path.Join(dir, "SKILL.md"))
	if err != nil {
		return Meta{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxMetaBytes))
	if err != nil {
		return Meta{}, err
	}
	return ParseMeta(data, path.Base(dir)), nil
}

// LoadRequires reads the required skills of each skill from its SKILL.md.
// A skill whose SKILL.md cannot be read requires nothing.
func LoadRequires(skills []Skill) Requires {
	r := make(Requires)
	for _, s := range skills {
		meta, err := ReadMeta(os.DirFS(filepath.Dir(s.SourceDir)), s.Name)
		if err == nil && len(meta.Requires) > 0 {
			r[s.Name] = meta.Requires
		}
	}
	return r
}

// ParseMeta reads metadata.usage and metadata.requires from a SKILL.md
// frontmatter. It reads the single-line scalar forms (plain, single-quoted,
// or double-quoted) and ignores anything else, so a frontmatter it does not
// understand yields empty metadata rather than an error. Required names that
// are invalid, repeated, or equal to self are dropped.
func ParseMeta(data []byte, self string) Meta {
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], " \t") != "---" {
		return Meta{}
	}
	var meta Meta
	inMeta, indent := false, ""
	for _, line := range lines[1:] {
		trimmed := strings.TrimRight(line, " \t")
		if trimmed == "---" || trimmed == "..." {
			break
		}
		if trimmed == "" || strings.HasPrefix(strings.TrimLeft(trimmed, " "), "#") {
			continue
		}
		lead := line[:len(line)-len(strings.TrimLeft(line, " "))]
		if lead == "" {
			inMeta = stripComment(trimmed) == "metadata:"
			indent = ""
			continue
		}
		if !inMeta {
			continue
		}
		if indent == "" {
			indent = lead
		}
		if lead != indent {
			continue
		}
		name, value, ok := strings.Cut(strings.TrimLeft(trimmed, " "), ":")
		if !ok {
			continue
		}
		switch name {
		case "usage":
			meta.Usage = scalar(value)
		case "requires":
			meta.Requires = requireList(scalar(value), self)
		}
	}
	return meta
}

// scalar returns a single-line YAML scalar's value, or "" for a block or
// flow value it does not read.
func scalar(value string) string {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return ""
	case strings.HasPrefix(value, `"`):
		end := closingQuote(value)
		if end < 0 {
			return ""
		}
		var s string
		if err := json.Unmarshal([]byte(value[:end+1]), &s); err != nil {
			return ""
		}
		return s
	case strings.HasPrefix(value, "'"):
		body := value[1:]
		var b strings.Builder
		for i := 0; i < len(body); i++ {
			if body[i] != '\'' {
				b.WriteByte(body[i])
				continue
			}
			if i+1 < len(body) && body[i+1] == '\'' {
				b.WriteByte('\'')
				i++
				continue
			}
			return b.String()
		}
		return ""
	case strings.ContainsAny(value[:1], "|>[{&*!"):
		return ""
	}
	return stripComment(value)
}

// closingQuote returns the index of the quote that ends the double-quoted
// scalar starting at value[0], or -1.
func closingQuote(value string) int {
	for i := 1; i < len(value); i++ {
		switch value[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return -1
}

// stripComment removes a trailing " #" comment from a plain scalar.
func stripComment(value string) string {
	if i := strings.Index(value, " #"); i >= 0 {
		value = value[:i]
	}
	return strings.TrimSpace(value)
}

func requireList(value, self string) []string {
	var names []string
	seen := map[string]bool{self: true}
	for _, name := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
		if seen[name] || ValidateName(name) != nil {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}
