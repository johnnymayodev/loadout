// Package skill names portable Agent Skills: the skill type, the matrix cell
// key, skill name validation, and the usage note and required skills read
// from SKILL.md metadata. It does not otherwise parse or validate SKILL.md
// frontmatter, which remains each harness's job.
package skill

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
)

// Skill is one shared skill directory.
type Skill struct {
	// Name is the skill directory's basename and its destination name.
	Name string
	// SourceDir is the path to the skill directory in the canonical root.
	SourceDir string
}

// CellKey is the stable identity of one skill/harness pair. Callers build and
// look up selection maps with this key, so it lives in one package that both
// the matrix UI and the planner import.
//
// The NUL delimiter is safe because a filesystem path component cannot contain
// NUL, so no discovered skill name can collide with the harness ID that
// follows it.
func CellKey(skillName, harnessID string) string {
	return skillName + "\x00" + harnessID
}

// ValidateName accepts one plain path component and rejects anything that
// could escape a skills root, including Windows device names such as NUL when
// running there.
func ValidateName(name string) error {
	if name == "" {
		return errors.New("skill name must not be empty")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid skill name: %q", name)
	}
	if filepath.IsAbs(name) || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) || !filepath.IsLocal(name) {
		return fmt.Errorf("invalid skill name: %q", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("invalid skill name: %q", name)
		}
	}
	return nil
}
