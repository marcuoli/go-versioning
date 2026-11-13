package buildcounter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

// RebindOptions identifies a single operator-controlled rename of the permanent
// main and external project roots. Writers and sync clients must remain stopped
// from prepare until finalize. The library never moves application directories.
type RebindOptions struct {
	Phase      string
	CounterID  string
	LastNumber uint64
	OldMain    string
	NewMain    string
	OldProject string
	NewProject string
	Apply      bool
}

// Rebinding is the verified migration status; preview never changes bindings.
type Rebinding struct {
	Phase      string `json:"phase"`
	CounterID  string `json:"counter_id"`
	LastNumber uint64 `json:"last_number"`
	OldMain    string `json:"old_main"`
	NewMain    string `json:"new_main"`
	OldProject string `json:"old_project"`
	NewProject string `json:"new_project"`
	OldStore   string `json:"old_store"`
	NewStore   string `json:"new_store"`
	Applied    bool   `json:"applied"`
	Complete   bool   `json:"complete"`
}
type rebindReceipt struct {
	Plan          Rebinding    `json:"plan"`
	Header        header       `json:"original_header"`
	Owner         versionOwner `json:"original_owner"`
	JournalSHA256 string       `json:"journal_sha256"`
	VersionSHA256 string       `json:"version_sha256"`
	CreatedTime   string       `json:"created_time"`
}

func absent(path string) error {
	if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		return fmt.Errorf("original/target root must be absent: %s", path)
	}
	return nil
}
func inside(root, path string) bool {
	rel, e := filepath.Rel(root, path)
	return e == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// Reject aliases, including redirected ancestors. Missing target suffixes are
// permitted, but their existing ancestor must already have its canonical name.
func exactRoot(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("root paths must be exact clean absolute host paths")
	}
	p := path
	for {
		info, e := os.Lstat(p)
		if errors.Is(e, os.ErrNotExist) {
			next := filepath.Dir(p)
			if next == p {
				return e
			}
			p = next
			continue
		}
		if e != nil {
			return e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("root must name an actual directory")
		}
		resolved, e := filepath.EvalSymlinks(p)
		if e != nil {
			return e
		}
		if resolved != p {
			return errors.New("redirected or alternate root path is forbidden")
		}
		return nil
	}
}

// Hash the complete journal tree with relative names and bounded streaming reads;
// operational header, migration receipt and held lock are validated separately.
func journalDigest(root string) (string, error) {
	hash := sha256.New()
	e := filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		if rel == "." {
			return nil
		}
		if rel == ".lock" {
			return filepath.SkipDir
		}
		if rel == "counter.json" || rel == "rebind.json" {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return errors.New("redirected journal content is forbidden")
		}
		if d.IsDir() {
			fmt.Fprintf(hash, "directory %q\n", filepath.ToSlash(rel))
			return nil
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		if !info.Mode().IsRegular() {
			return errors.New("journal content must be regular files")
		}
		fmt.Fprintf(hash, "file %q %d\n", filepath.ToSlash(rel), info.Size())
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		_, readErr := io.Copy(hash, f)
		return errors.Join(readErr, f.Close())
	})
	return hex.EncodeToString(hash.Sum(nil)), e
}
func readRebind(path string, h header) (rebindReceipt, error) {
	var r rebindReceipt
	if e := readJSON(filepath.Join(path, "rebind.json"), &r); e != nil {
		return r, e
	}
	digest, e := fileDigest(filepath.Join(path, "rebind.json"))
	if e != nil {
		return r, e
	}
	if digest != h.RebindSHA256 || r.Header.CounterID != h.CounterID || r.Header.Application != h.Application || r.Header.Schema != 3 || r.Header.VersionPending || r.Header.RebindSHA256 != "" {
		return r, errors.New("rebinding provenance mismatch")
	}
	if _, e = time.Parse(time.RFC3339Nano, r.CreatedTime); e != nil {
		return r, e
	}
	return r, nil
}

// Rebind previews/applies prepare, previews/applies finalize, or reads status.
// Prepare fences even old allocators using schema4 before any native move.
// Finalize verifies exact provenance, original-root absence, ownership, VERSION
// bytes and every journal file before changing bindings. Exact retries resume
// interrupted owner/header publication without ever reserving a build number.
func (s *Store) Rebind(ctx context.Context, o RebindOptions) (result Rebinding, err error) {
	if o.Phase != "prepare" && o.Phase != "finalize" && o.Phase != "status" {
		return result, errors.New("rebinding phase must be prepare, finalize or status")
	}
	for _, p := range []string{o.OldMain, o.NewMain, o.OldProject, o.NewProject} {
		if e := exactRoot(p); e != nil {
			return result, e
		}
	}
	roots := []string{o.OldMain, o.NewMain, o.OldProject, o.NewProject}
	for i, a := range roots {
		for j, b := range roots {
			if i < j && (a == b || inside(a, b) || inside(b, a)) {
				return result, errors.New("migration roots must be distinct and nonoverlapping")
			}
		}
	}
	if s == nil || o.CounterID != s.id {
		return result, errors.New("expected authority identity is required")
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	h, err := readHeader(s.path)
	if err != nil {
		return result, err
	}
	var r rebindReceipt
	if h.Schema == 4 {
		r, err = readRebind(s.path, h)
		if err != nil {
			return result, err
		}
		result = r.Plan
		if result.CounterID != o.CounterID || result.LastNumber != o.LastNumber || result.OldMain != o.OldMain || result.NewMain != o.NewMain || result.OldProject != o.OldProject || result.NewProject != o.NewProject {
			return result, errors.New("retry differs from immutable rebinding plan")
		}
	} else {
		if h.Schema != 3 || h.VersionPending || o.Phase != "prepare" || h.VersionFile != filepath.Join(o.OldMain, "VERSION") || !inside(o.OldProject, s.path) {
			return result, errors.New("prepare requires the original complete schema3 authority and roots")
		}
		rel, _ := filepath.Rel(o.OldProject, s.path)
		result = Rebinding{CounterID: s.id, LastNumber: o.LastNumber, OldMain: o.OldMain, NewMain: o.NewMain, OldProject: o.OldProject, NewProject: o.NewProject, OldStore: s.path, NewStore: filepath.Join(o.NewProject, rel)}
	}
	result.Phase = o.Phase
	activeMain := result.OldMain
	if s.path == result.NewStore {
		activeMain = result.NewMain
	} else if s.path != result.OldStore {
		return result, errors.New("store is neither exact original nor planned target")
	}
	if o.Phase == "prepare" && activeMain != result.OldMain {
		return result, errors.New("prepare must run before native root renames")
	}
	if o.Phase == "finalize" && activeMain != result.NewMain {
		return result, errors.New("finalize requires planned target store")
	}
	if activeMain == result.OldMain {
		if err = absent(result.NewMain); err != nil {
			return result, err
		}
		if err = absent(result.NewProject); err != nil {
			return result, err
		}
	} else {
		if err = absent(result.OldMain); err != nil {
			return result, err
		}
		if err = absent(result.OldProject); err != nil {
			return result, err
		}
	}
	records, err := s.ledgerState(ctx, false)
	if err != nil {
		return result, err
	}
	b, err := s.readBaseline(h)
	if err != nil {
		return result, err
	}
	last, err := lastNumber(b.Seed.Number, uint64(len(records)))
	if err != nil {
		return result, err
	}
	if last != o.LastNumber {
		return result, errors.New("expected high-water differs from complete history")
	}
	file := filepath.Join(activeMain, "VERSION")
	if err = checkNumberFile(file, last, false); err != nil {
		return result, err
	}
	var owner versionOwner
	if err = readJSON(file+".authority.json", &owner); err != nil {
		return result, err
	}
	digest, err := journalDigest(s.path)
	if err != nil {
		return result, err
	}
	versionDigest, err := fileDigest(file)
	if err != nil {
		return result, err
	}
	if h.Schema == 3 {
		if err = s.checkLocation(h, last); err != nil {
			return result, err
		}

		r = rebindReceipt{Plan: result, Header: h, Owner: owner, JournalSHA256: digest, VersionSHA256: versionDigest, CreatedTime: time.Now().UTC().Format(time.RFC3339Nano)}
		r.Plan.Phase = ""
		receiptPath := filepath.Join(s.path, "rebind.json")
		if _, e := os.Lstat(receiptPath); e == nil {
			var prior rebindReceipt
			if e = readJSON(receiptPath, &prior); e != nil {
				return result, e
			}
			stamp := prior.CreatedTime
			prior.CreatedTime = r.CreatedTime
			if !reflect.DeepEqual(prior, r) {
				return result, errors.New("incomplete prepare receipt conflicts with current state")
			}
			if _, e = time.Parse(time.RFC3339Nano, stamp); e != nil {
				return result, e
			}
			r.CreatedTime = stamp
		} else if !errors.Is(e, os.ErrNotExist) {
			return result, e
		}
	} else {
		pending := r.Header
		pending.Schema = 4
		pending.VersionPending = true
		pending.RebindSHA256 = h.RebindSHA256
		completed := pending
		completed.VersionPending = false
		completed.VersionFile = filepath.Join(result.NewMain, "VERSION")
		completed.JournalPath = result.NewStore
		if h != pending && h != completed {
			return result, errors.New("header differs from prepared or completed migration state")
		}
		if digest != r.JournalSHA256 || versionDigest != r.VersionSHA256 {
			return result, errors.New("moved journal or VERSION differs from prepared bytes")
		}
		targetOwner := r.Owner
		targetOwner.VersionFile = completed.VersionFile
		targetOwner.StorePath = completed.JournalPath
		if owner != r.Owner && (activeMain != result.NewMain || owner != targetOwner) {
			return result, errors.New("moved VERSION ownership differs from prepared state")
		}
		result.Complete = h == completed
		if result.Complete && owner != targetOwner {
			return result, errors.New("completed header has incomplete ownership")
		}
	}
	if o.Phase == "status" || !o.Apply {
		return result, nil
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	if h.Schema == 3 {
		receiptPath := filepath.Join(s.path, "rebind.json")
		if _, e := os.Lstat(receiptPath); errors.Is(e, os.ErrNotExist) {
			if err = writeNew(receiptPath, r); err != nil {
				return result, err
			}
		} else if e != nil {
			return result, e
		}
		f, e := os.OpenFile(receiptPath, os.O_RDWR, 0)
		if e != nil {
			return result, e
		}
		if e = errors.Join(f.Sync(), f.Close()); e != nil {
			return result, e
		}
		h.RebindSHA256, err = fileDigest(filepath.Join(s.path, "rebind.json"))
		if err != nil {
			return result, err
		}
		h.Schema = 4
		h.VersionPending = true
		if err = replaceJSON(filepath.Join(s.path, "counter.json"), h); err != nil {
			return result, err
		}
	} else if o.Phase == "finalize" && !result.Complete {
		targetOwner := r.Owner
		targetOwner.VersionFile = file
		targetOwner.StorePath = s.path
		if err = replaceJSON(file+".authority.json", targetOwner); err != nil {
			return result, err
		}
		h.VersionFile = file
		h.JournalPath = s.path
		h.VersionPending = false
		if err = replaceJSON(filepath.Join(s.path, "counter.json"), h); err != nil {
			return result, err
		}
		if _, err = s.ledger(ctx); err != nil {
			return result, err
		}
		result.Complete = true
	}
	result.Applied = true
	return result, nil
}
