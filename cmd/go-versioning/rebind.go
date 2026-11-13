package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/marcuoli/go-versioning/buildcounter"
	"github.com/marcuoli/go-versioning/gitversion"
	"io"
	"time"
)

func runRebind(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("counter-rebind", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var o buildcounter.RebindOptions
	var main, store, app, branch string
	var machine bool
	var timeout time.Duration
	fs.StringVar(&o.Phase, "phase", "", "prepare, finalize or status")
	fs.StringVar(&main, "main-repo", "", "explicit active primary permanent main")
	fs.StringVar(&store, "store", "", "active external store")
	fs.StringVar(&app, "app", "", "stable application identity")
	fs.StringVar(&branch, "main-branch", "main", "integration branch")
	fs.StringVar(&o.CounterID, "counter-id", "", "verified counter identity")
	fs.Uint64Var(&o.LastNumber, "expected-last", 0, "verified high-water")
	fs.StringVar(&o.OldMain, "old-main", "", "original canonical main root")
	fs.StringVar(&o.NewMain, "new-main", "", "target canonical main root")
	fs.StringVar(&o.OldProject, "old-project", "", "original external project root")
	fs.StringVar(&o.NewProject, "new-project", "", "target external project root")
	fs.BoolVar(&o.Apply, "apply", false, "explicitly publish prepared/finalized migration")
	fs.BoolVar(&machine, "json", false, "JSON result")
	fs.DurationVar(&timeout, "timeout", 30*time.Second, "operation deadline")
	fail := func(e error) int {
		if machine {
			_ = json.NewEncoder(stderr).Encode(map[string]string{"error": e.Error()})
		} else {
			_, _ = fmt.Fprintln(stderr, "go-versioning:", e)
		}
		return 1
	}
	if e := fs.Parse(args); e != nil {
		return fail(e)
	}
	present := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "expected-last" {
			present = true
		}
	})
	if fs.NArg() != 0 || !present || main == "" || app == "" || store == "" || o.CounterID == "" || timeout <= 0 || ctx == nil {
		return fail(errors.New("explicit main/store/app/counter-id/expected-last and positive timeout are required"))
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	repository, e := gitversion.NewContext(ctx, main)
	if e != nil {
		return fail(e)
	}
	root, e := counterMain(ctx, repository, main, branch)
	if e != nil {
		return fail(e)
	}
	active := o.OldMain
	if o.Phase == "finalize" || root == o.NewMain {
		active = o.NewMain
	}
	if root != active {
		return fail(errors.New("primary main differs from exact planned active root"))
	}
	if e = externalStore(root, store); e != nil {
		return fail(e)
	}
	s, e := buildcounter.Open(store, app)
	if e != nil {
		return fail(e)
	}
	result, e := s.Rebind(ctx, o)
	if e != nil {
		return fail(e)
	}
	if e = json.NewEncoder(stdout).Encode(result); e != nil {
		return fail(e)
	}
	return 0
}
