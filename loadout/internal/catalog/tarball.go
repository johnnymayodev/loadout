package catalog

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing/fstest"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
)

// CodeloadURL serves GitHub repository tarballs.
const CodeloadURL = "https://codeload.github.com"

// Limits on a downloaded tarball. The archive covers the whole repository, so
// the stream limit leaves room for committed release binaries; only the
// instructions file, settings file, and skills are kept. Tests lower them.
var (
	maxArchiveBytes int64 = 256 << 20
	maxKeptBytes    int64 = 128 << 20
	maxFileBytes    int64 = 8 << 20
)

// Repo is a GitHub repository and the ref to read from it.
type Repo struct {
	Owner, Name, Ref string
}

func (r Repo) String() string { return r.Owner + "/" + r.Name + "@" + r.Ref }

var (
	repoPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	refChars = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// ParseRepo parses "owner/name" or "owner/name@ref". The ref defaults to
// main.
func ParseRepo(s string) (Repo, error) {
	spec, ref, hasRef := strings.Cut(s, "@")
	if !hasRef {
		ref = "main"
	}
	owner, name, ok := strings.Cut(spec, "/")
	if !ok || !validRepoPart(owner) || !validRepoPart(name) {
		return Repo{}, fmt.Errorf("invalid repository %q: want owner/name[@ref]", s)
	}
	if !refChars.MatchString(ref) || strings.Contains(ref, "..") || strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") {
		return Repo{}, fmt.Errorf("invalid ref in repository %q", s)
	}
	return Repo{Owner: owner, Name: name, Ref: ref}, nil
}

func validRepoPart(s string) bool {
	return repoPart.MatchString(s) && s != "." && s != ".."
}

// FetchTarball downloads repo's tarball from baseURL (normally CodeloadURL)
// with one GET and keeps the instructions file, settings file, and skills in
// memory.
func FetchTarball(ctx context.Context, client *http.Client, baseURL string, repo Repo) (*Source, error) {
	url := strings.TrimSuffix(baseURL, "/") + "/" + repo.Owner + "/" + repo.Name + "/tar.gz/" + repo.Ref
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", repo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download %s: %s", repo, resp.Status)
	}

	fsys, commit, err := readTarball(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", repo, err)
	}
	if commit == "" {
		commit = repo.Ref
	}
	return &Source{fsys: fsys, Label: repo.Owner + "/" + repo.Name + "@" + commit}, nil
}

// readTarball reads a gzipped GitHub tarball, whose entries all sit under one
// top-level directory, and returns the kept entries with that directory
// stripped, plus the commit from the pax global header. Unsafe names fail the
// whole archive; links and special files fail it only where they would be
// kept.
func readTarball(r io.Reader) (fs.FS, string, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, "", err
	}
	limited := &io.LimitedReader{R: gz, N: maxArchiveBytes + 1}
	tr := tar.NewReader(limited)

	files := fstest.MapFS{}
	var commit, prefix string
	var kept int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if limited.N <= 0 {
			return nil, "", fmt.Errorf("archive is larger than %d bytes", maxArchiveBytes)
		}
		if err != nil {
			return nil, "", err
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			commit = hdr.PAXRecords["comment"]
			continue
		}

		name, err := entryName(hdr.Name, &prefix)
		if err != nil {
			return nil, "", err
		}
		if name == "" || !keep(name) {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			files[name] = &fstest.MapFile{Mode: fs.ModeDir | 0o755}
		case tar.TypeReg:
			if hdr.Size > maxFileBytes {
				return nil, "", fmt.Errorf("archive entry is larger than %d bytes: %s", maxFileBytes, name)
			}
			kept += hdr.Size
			if kept > maxKeptBytes {
				return nil, "", fmt.Errorf("skills and instructions are larger than %d bytes", maxKeptBytes)
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, "", err
			}
			if limited.N <= 0 {
				return nil, "", fmt.Errorf("archive is larger than %d bytes", maxArchiveBytes)
			}
			mode := fs.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				mode = 0o755
			}
			files[name] = &fstest.MapFile{Data: data, Mode: mode}
		default:
			return nil, "", fmt.Errorf("unsupported archive entry (type %q): %s", hdr.Typeflag, name)
		}
	}
	return files, commit, nil
}

// entryName validates an archive entry name and strips the top-level
// directory every entry shares. It returns "" for the top-level directory
// itself.
func entryName(raw string, prefix *string) (string, error) {
	name := strings.TrimSuffix(raw, "/")
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") || !fs.ValidPath(name) {
		return "", fmt.Errorf("unsafe archive entry name: %q", raw)
	}
	top, rest, _ := strings.Cut(name, "/")
	if *prefix == "" {
		*prefix = top
	} else if top != *prefix {
		return "", fmt.Errorf("archive entry outside the top-level directory: %q", raw)
	}
	return rest, nil
}

// keep reports whether a stripped entry name belongs to the catalog.
func keep(name string) bool {
	return name == harness.SourceFileName || name == harness.SettingsFileName || name == skillsDir || strings.HasPrefix(name, skillsDir+"/")
}
