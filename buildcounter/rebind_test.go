package buildcounter

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func rebindFixture(t *testing.T) (*Store, RebindOptions) {
	t.Helper()
	base, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	o := RebindOptions{Phase: "prepare", OldMain: filepath.Join(base, "main-old"), NewMain: filepath.Join(base, "main-new"), OldProject: filepath.Join(base, "project-old"), NewProject: filepath.Join(base, "project-new")}
	for _, p := range []string{o.OldMain, filepath.Join(o.OldProject, "artifacts")} {
		if e = os.MkdirAll(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	cmd := exec.Command("git", "init", "-b", "main", o.OldMain)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("standalone git fixture: %s: %v", out, e)
	}
	s, e := InitializeSeedAt(context.Background(), filepath.Join(o.OldProject, "artifacts", "counter"), "example", filepath.Join(o.OldMain, "VERSION"), legacySeed())
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"one", "two"} {
		if _, e = s.Reserve(context.Background(), request(id)); e != nil {
			t.Fatal(e)
		}
	}
	st, e := s.Status(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	o.CounterID = st.CounterID
	o.LastNumber = st.LastNumber
	return s, o
}

// Windows can keep a closed counter file or removed lock delete-pending briefly.
// Only disposable fixture directory moves retry permission errors; migration
// production code never moves directories or changes filesystem permissions.
func renameRebindFixture(t *testing.T, old, new string) {
	t.Helper()
	var err error
	for attempt := 0; attempt < 20; attempt++ {
		err = os.Rename(old, new)
		if err == nil || !errors.Is(err, os.ErrPermission) {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
}
func moveRebind(t *testing.T, s *Store, o RebindOptions) *Store {
	t.Helper()
	renameRebindFixture(t, o.OldMain, o.NewMain)
	renameRebindFixture(t, o.OldProject, o.NewProject)
	rel, e := filepath.Rel(o.OldProject, s.path)
	if e != nil {
		t.Fatal(e)
	}
	s, e = Open(filepath.Join(o.NewProject, rel), "example")
	if e != nil {
		t.Fatal(e)
	}
	return s
}
func TestRebindPreservesAndResumes(t *testing.T) {
	ctx := context.Background()
	s, o := rebindFixture(t)
	original, e := s.Reserve(ctx, request("one"))
	if e != nil {
		t.Fatal(e)
	}
	before, e := journalDigest(s.path)
	if e != nil {
		t.Fatal(e)
	}
	h, e := readHeader(s.path)
	if e != nil {
		t.Fatal(e)
	}
	preview, e := s.Rebind(ctx, o)
	if e != nil || preview.Applied || preview.Complete {
		t.Fatal(preview, e)
	}
	after, e := readHeader(s.path)
	if e != nil || after != h {
		t.Fatal("preview mutated header", e)
	}
	o.Apply = true
	if _, e = s.Rebind(ctx, o); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Status(ctx); e == nil {
		t.Fatal("pending status accepted")
	}
	if _, e = s.Reserve(ctx, request("three")); e == nil {
		t.Fatal("pending allocation accepted")
	}
	if _, e = s.RelocateVersion(ctx, filepath.Join(o.OldMain, "VERSION")); e == nil {
		t.Fatal("pending rebind bypass via legacy relocate")
	}
	if _, e = s.Rebind(ctx, o); e != nil {
		t.Fatal("prepare retry", e)
	}
	// Restore only the old header to model a receipt persisted before header failure.
	if e = replaceJSON(filepath.Join(s.path, "counter.json"), h); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Status(ctx); e == nil {
		t.Fatal("receipt-only status accepted")
	}
	if _, e = s.Rebind(ctx, o); e != nil {
		t.Fatal("receipt-only prepare retry", e)
	}
	s = moveRebind(t, s, o)
	o.Phase = "finalize"
	o.Apply = false
	if _, e = s.Rebind(ctx, o); e != nil {
		t.Fatal("finalize preview", e)
	}
	if _, e = s.Reserve(ctx, request("three")); e == nil {
		t.Fatal("moved pending allocation accepted")
	}
	// Model interruption after owner publication but before header completion.
	pending, e := readHeader(s.path)
	if e != nil {
		t.Fatal(e)
	}
	r, e := readRebind(s.path, pending)
	if e != nil {
		t.Fatal(e)
	}
	owner := r.Owner
	owner.StorePath = s.path
	owner.VersionFile = filepath.Join(o.NewMain, "VERSION")
	if e = replaceJSON(owner.VersionFile+".authority.json", owner); e != nil {
		t.Fatal(e)
	}
	o.Apply = true
	result, e := s.Rebind(ctx, o)
	if e != nil || !result.Complete || !result.Applied {
		t.Fatal(result, e)
	}
	if _, e = s.Rebind(ctx, o); e != nil {
		t.Fatal("finalize retry", e)
	}
	finalDigest, e := journalDigest(s.path)
	if e != nil || before != finalDigest {
		t.Fatal("changed journal bytes", e)
	}
	retry, e := s.Reserve(ctx, request("one"))
	if e != nil || !reflect.DeepEqual(retry, original) {
		t.Fatal("changed historic reservation", retry, e)
	}
	st, e := s.CheckLocation(ctx, filepath.Join(o.NewMain, "VERSION"))
	if e != nil || st.LastNumber != o.LastNumber || st.CounterID != o.CounterID {
		t.Fatal(st, e)
	}
	next, e := s.Reserve(ctx, request("three"))
	if e != nil || next.Info.OverallBuildNumber != o.LastNumber+1 {
		t.Fatal(next, e)
	}
	// A post-migration publication failure must retain the supported recovery path.
	if e = os.WriteFile(filepath.Join(o.NewMain, "VERSION"), []byte(fmt.Sprintf("%d\n", o.LastNumber)), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Status(ctx); e == nil {
		t.Fatal("accepted lagging migrated VERSION")
	}
	recovery, e := s.RecoverVersion(ctx, RecoveryOptions{CounterID: o.CounterID, VersionFile: filepath.Join(o.NewMain, "VERSION"), CurrentNumber: o.LastNumber, LastNumber: o.LastNumber + 1, Apply: true})
	if e != nil || !recovery.Applied {
		t.Fatal(recovery, e)
	}
}
func TestRebindRejectsConflicts(t *testing.T) {
	for _, kind := range []string{"wrong-id", "wrong-highwater", "target-exists", "changed-target", "old-copy", "journal-extra", "version-tamper", "owner-tamper", "history-gap", "receipt-tamper"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			s, o := rebindFixture(t)
			switch kind {
			case "wrong-id":
				o.CounterID = "00000000000000000000000000000000"
			case "wrong-highwater":
				o.LastNumber++
			case "target-exists":
				if e := os.Mkdir(o.NewProject, 0700); e != nil {
					t.Fatal(e)
				}
			}
			if kind == "wrong-id" || kind == "wrong-highwater" || kind == "target-exists" {
				if _, e := s.Rebind(ctx, o); e == nil {
					t.Fatal("accepted conflict")
				}
				return
			}
			o.Apply = true
			if _, e := s.Rebind(ctx, o); e != nil {
				t.Fatal(e)
			}
			if kind == "changed-target" {
				o.NewMain += "-other"
				if _, e := s.Rebind(ctx, o); e == nil {
					t.Fatal("accepted different retry")
				}
				return
			}
			s = moveRebind(t, s, o)
			o.Phase = "finalize"
			switch kind {
			case "old-copy":
				if e := os.Mkdir(o.OldProject, 0700); e != nil {
					t.Fatal(e)
				}
			case "journal-extra":
				if e := os.WriteFile(filepath.Join(s.path, "unexpected"), []byte("copy"), 0600); e != nil {
					t.Fatal(e)
				}
			case "version-tamper":
				if e := os.WriteFile(filepath.Join(o.NewMain, "VERSION"), []byte("999\n"), 0600); e != nil {
					t.Fatal(e)
				}
			case "owner-tamper":
				if e := os.WriteFile(filepath.Join(o.NewMain, "VERSION.authority.json"), []byte("{}\n"), 0600); e != nil {
					t.Fatal(e)
				}
			case "history-gap":
				entries, e := os.ReadDir(filepath.Join(s.path, "reservations"))
				if e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(filepath.Join(s.path, "reservations", entries[0].Name())); e != nil {
					t.Fatal(e)
				}
			case "receipt-tamper":
				if e := os.WriteFile(filepath.Join(s.path, "rebind.json"), []byte("{}\n"), 0600); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := s.Rebind(ctx, o); e == nil {
				t.Fatal("accepted moved conflict")
			}
			if _, e := s.Reserve(ctx, request("three")); e == nil {
				t.Fatal("normal allocation accepted partial state")
			}
		})
	}
}
