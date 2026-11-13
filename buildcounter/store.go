// Package buildcounter allocates build-attempt reservations in an explicitly
// initialized external store. Applications never allocate through runtime metadata.
package buildcounter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"syscall"
	"time"

	versioning "github.com/marcuoli/go-versioning"
)

// Store is one application authority/epoch. All cooperating builders must use
// the same live filesystem store; copies and cloud-sync replicas are independent.
type Store struct {
	path        string
	application string
	id          string
}

// Request identifies one logical build invocation. Reusing ID only retries the
// allocation operation; recompiling after a failure requires a new ID.
type Request struct {
	ID      string
	Version string
	Commit  string
}

// Reservation is immutable provenance for an allocated build attempt, including
// its original allocation timestamp. It does not claim compilation succeeded.
type Reservation struct {
	Application string          `json:"application"`
	RequestID   string          `json:"request_id"`
	Info        versioning.Info `json:"info"`
}

// Status reports the baseline plus tracked attempts. Baseline is continuity
// evidence, not a reconstructed lifetime count of historical builds.
type Status struct {
	Application       string `json:"application"`
	CounterID         string `json:"counter_id"`
	LastNumber        uint64 `json:"last_number"`
	TrackedAttempts   uint64 `json:"tracked_attempts"`
	Baseline          *Seed  `json:"baseline,omitempty"`
	VersionFile       string `json:"version_file,omitempty"`
	LocationCompliant bool   `json:"location_compliant"`
}
type header struct {
	RebindSHA256   string `json:"rebind_sha256,omitempty"`
	Schema         int    `json:"schema"`
	Application    string `json:"application"`
	CounterID      string `json:"counter_id"`
	CreatedTime    string `json:"created_time"`
	BaselineSHA256 string `json:"baseline_sha256,omitempty"`
	VersionFile    string `json:"version_file,omitempty"`
	JournalPath    string `json:"journal_path,omitempty"`
	VersionPending bool   `json:"version_pending,omitempty"`
	LocatedNumber  uint64 `json:"located_number,omitempty"`
	HadVersion     bool   `json:"had_version,omitempty"`
}

var identityPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
var authorityPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

func inputs(path, app string) (string, error) {
	if !filepath.IsAbs(path) || !identityPattern.MatchString(app) {
		return "", errors.New("an absolute store path and stable application ID are required")
	}
	return filepath.Clean(path), nil
}
func contextError(ctx context.Context) error {
	if ctx == nil {
		return errors.New("context is required")
	}
	return ctx.Err()
}

// Initialize creates a new authority with VERSION 0 and first reservation 1.
// The parent directory must
// exist. Existing or partially initialized paths are never reset or adopted.
func Initialize(ctx context.Context, path, application string) (*Store, error) {
	return initialize(ctx, path, application, nil, "")
}

func initialize(ctx context.Context, path, application string, seed *Seed, versionFile string) (*Store, error) {
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	path, err := inputs(path, application)
	if err != nil {
		return nil, err
	}
	if versionFile != "" {
		versionFile, err = canonicalVersionFile(versionFile)
		if err != nil {
			return nil, err
		}
		if err = separateLocation(path, versionFile); err != nil {
			return nil, err
		}
		var number uint64
		if seed != nil {
			number = seed.Number
		}
		if err = checkNumberFile(versionFile, number, true); err != nil {
			return nil, err
		}
		if _, e := os.Lstat(versionFile + ".authority.json"); !errors.Is(e, os.ErrNotExist) {
			return nil, errors.New("main VERSION already has ownership; no new authority may replace it")
		}
	}
	if err = os.Mkdir(path, 0700); err != nil {
		return nil, fmt.Errorf("initialize new counter directory: %w", err)
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	// On initialization failure retain the incomplete directory for inspection;
	// silently deleting it could conceal an uncertain first publication.
	if err = os.Mkdir(filepath.Join(path, "reservations"), 0700); err != nil {
		return nil, err
	}
	if err = writeBytesNew(filepath.Join(path, "issued.log"), nil); err != nil {
		return nil, err
	}

	var entropy [16]byte
	if _, err = rand.Read(entropy[:]); err != nil {
		return nil, err
	}
	h := header{Schema: 2, Application: application, CounterID: hex.EncodeToString(entropy[:]), CreatedTime: time.Now().UTC().Format(time.RFC3339Nano)}
	var initial uint64
	if seed != nil {
		initial = seed.Number
		receipt := baseline{Seed: *seed, CounterID: h.CounterID, AppliedTime: h.CreatedTime}
		data, e := recordBytes(receipt)
		if e != nil {
			return nil, e
		}
		digest := sha256.Sum256(data)
		h.BaselineSHA256 = hex.EncodeToString(digest[:])
		if err = writeBytesNew(filepath.Join(path, "baseline.json"), data); err != nil {
			return nil, err
		}
	}
	if versionFile == "" {
		if err = writeBytesNew(filepath.Join(path, "VERSION"), []byte(fmt.Sprintf("%d\n", initial))); err != nil {
			return nil, err
		}
	} else {
		h.Schema = 3
		h.VersionFile = versionFile
		h.JournalPath = path
		h.LocatedNumber = initial
		bound := &Store{path: path, application: application, id: h.CounterID}
		if err = bound.claimOwner(h, false); err != nil {
			return nil, err
		}
		if err = createNumber(versionFile, initial); err != nil {
			return nil, err
		}
	}

	// Publish the header last: no allocator can open a valid zero-based authority
	// while seeded initialization is incomplete, canceled or interrupted.
	if err = writeNew(filepath.Join(path, "counter.json"), h); err != nil {
		return nil, err
	}

	return Open(path, application)
}

// Open reads an existing authority without creating state. It cannot silently
// infer a baseline from Git, PRs or previously produced artifacts.
func Open(path, application string) (*Store, error) {
	path, err := inputs(path, application)
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	h, err := readHeader(root)
	if err != nil {
		return nil, err
	}
	if h.Application != application {
		return nil, errors.New("counter application identity does not match")
	}
	return &Store{path: root, application: application, id: h.CounterID}, nil
}

func (s *Store) check() error {
	if s == nil || s.path == "" {
		return errors.New("counter store is not open")
	}
	h, err := readHeader(s.path)
	if err != nil {
		return err
	}
	if h.CounterID != s.id || h.Application != s.application {
		return errors.New("counter authority changed; refusing to reset sequence")
	}
	return nil
}

func (s *Store) lock(ctx context.Context) (func() error, error) {
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	if err := s.check(); err != nil {
		return nil, err
	}
	lock := filepath.Join(s.path, ".lock")
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	permissionRetries := 0
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := os.Mkdir(lock, 0700)
		if err == nil {
			return func() error { return os.Remove(lock) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			// Windows may return ERROR_ACCESS_DENIED while a removed lock directory
			// remains delete-pending (issue #11 reproducer). Retry only that mkdir result
			// at most three times. Persistent denial is still reported; no ACL/lock is changed.
			if runtime.GOOS != "windows" || !errors.Is(err, syscall.Errno(5)) || permissionRetries >= 3 {
				return nil, fmt.Errorf("acquire counter lock: %w", err)
			}
			permissionRetries++
		}
		// A PID, timeout or wall clock cannot prove another machine stopped writing.
		// Never steal a lock; crashed writers require deliberate operator recovery.
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

// Reserve persists the next number before returning it. Failed compilation
// consumes the reservation. A repeated ID with matching source metadata returns
// the same original reservation; changing its source metadata is an error.
// Any error must stop the build. Partial write evidence is retained, not reused.
func (s *Store) Reserve(ctx context.Context, req Request) (result Reservation, err error) {
	if !identityPattern.MatchString(req.ID) {
		return result, errors.New("a bounded nonempty build request ID is required")
	}
	meta, err := versioning.Resolve(versioning.Info{Version: req.Version, Commit: req.Commit}, versioning.Info{})
	if err != nil {
		return result, err
	}
	if meta.Commit == "" {
		return result, errors.New("a full source commit is required")
	}
	unlock, err := s.lock(ctx)
	if err != nil {
		return result, err
	}
	defer func() {
		if e := unlock(); e != nil {
			err = errors.Join(err, fmt.Errorf("release counter lock: %w", e))
		}
	}()
	if err = s.check(); err != nil {
		return result, err
	}
	records, err := s.ledger(ctx)
	if err != nil {
		return result, err
	}
	for _, r := range records {
		if r.RequestID == req.ID {
			if r.Info.Version != meta.Version || r.Info.Commit != meta.Commit {
				return result, errors.New("build request ID already belongs to different source metadata")
			}
			return r, nil
		}
	}
	h, err := readHeader(s.path)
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
	number, err := nextNumber(last)
	if err != nil {
		return result, err
	}
	if err = ctx.Err(); err != nil {
		return result, err
	}
	meta.OverallBuildNumber = number
	meta.BuildCounterID = s.id
	meta.BuildTime = time.Now().UTC().Format(time.RFC3339Nano)
	result = Reservation{Application: s.application, RequestID: req.ID, Info: meta}
	if err = s.issue(number); err != nil {
		return result, err
	}
	if err = writeNew(filepath.Join(s.path, "reservations", fmt.Sprintf("%020d.json", number)), result); err != nil {
		return result, err
	}
	if h.Schema >= 2 {
		if err = s.replaceVersion(number); err != nil {
			return result, err
		}
	}
	return result, nil
}

// Status takes the same exclusive lock as allocation to read a consistent ledger.
// Only this explicit build-time package accesses counter storage; runtime Current
// never calls it. Missing/corrupt entries are errors, not an incomplete prefix.
func (s *Store) Status(ctx context.Context) (result Status, err error) {
	unlock, err := s.lock(ctx)
	if err != nil {
		return result, err
	}
	defer func() { err = errors.Join(err, unlock()) }()
	if err = s.check(); err != nil {
		return result, err
	}
	records, err := s.ledger(ctx)
	if err != nil {
		return result, err
	}
	h, err := readHeader(s.path)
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
	return s.status(last, b, uint64(len(records)), h.VersionFile), nil
}
func nextNumber(last uint64) (uint64, error) {
	if last == math.MaxUint64 {
		return 0, errors.New("build counter exhausted uint64")
	}
	return last + 1, nil
}
