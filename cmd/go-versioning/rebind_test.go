package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/marcuoli/go-versioning/buildcounter"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCounterRebindCLI(t *testing.T) {
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	oldMain := filepath.Join(root, "main-old")
	newMain := filepath.Join(root, "main-new")
	oldProject := filepath.Join(root, "project-old")
	newProject := filepath.Join(root, "project-new")
	for _, p := range []string{oldMain, oldProject} {
		if e = os.Mkdir(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	cliGit(t, oldMain, "init", "-b", "main")
	cliGit(t, oldMain, "commit", "--allow-empty", "-m", "standalone fixture")
	if e = os.WriteFile(filepath.Join(oldMain, ".git", "info", "exclude"), []byte("/VERSION\n/VERSION.authority.json\n"), 0600); e != nil {
		t.Fatal(e)
	}
	store := filepath.Join(oldProject, "counter")
	s, e := buildcounter.InitializeAt(context.Background(), store, "example", filepath.Join(oldMain, "VERSION"))
	if e != nil {
		t.Fatal(e)
	}
	st, e := s.Status(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	invoke := func(args ...string) (buildcounter.Rebinding, int) {
		t.Helper()
		var out, er bytes.Buffer
		code := run(context.Background(), args, &out, &er)
		var r buildcounter.Rebinding
		if code != 0 {
			t.Log(er.String())
		} else if e = json.Unmarshal(out.Bytes(), &r); e != nil {
			t.Fatal(e)
		}
		return r, code
	}
	args := []string{"counter-rebind", "--phase", "prepare", "--main-repo", oldMain, "--store", store, "--app", "example", "--counter-id", st.CounterID, "--old-main", oldMain, "--new-main", newMain, "--old-project", oldProject, "--new-project", newProject, "--json"}
	if _, code := invoke(args...); code == 0 {
		t.Fatal("accepted omitted high-water")
	}
	args = append(args, "--expected-last", "0")
	if r, code := invoke(args...); code != 0 || r.Applied {
		t.Fatal(r, code)
	}
	args = append(args, "--apply")
	if _, code := invoke(args...); code != 0 {
		t.Fatal(code)
	}
	for _, move := range [][2]string{{oldMain, newMain}, {oldProject, newProject}} {
		for attempt := 0; attempt < 20; attempt++ {
			e = os.Rename(move[0], move[1])
			if e == nil || !errors.Is(e, os.ErrPermission) {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	args[2] = "finalize"
	args[4] = newMain
	args[6] = filepath.Join(newProject, "counter")
	if r, code := invoke(args...); code != 0 || !r.Complete || !r.Applied {
		t.Fatal(r, code)
	}
	s, e = buildcounter.Open(args[6], "example")
	if e != nil {
		t.Fatal(e)
	}
	final, e := s.CheckLocation(context.Background(), filepath.Join(newMain, "VERSION"))
	if e != nil || final.LastNumber != 0 || final.CounterID != st.CounterID {
		t.Fatal(final, e)
	}
	cliGit(t, newMain, "switch", "-c", "feature")
	if _, code := invoke(args...); code == 0 {
		t.Fatal("accepted non-main root")
	}
}
