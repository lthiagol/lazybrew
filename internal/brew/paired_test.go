package brew

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"lazybrew/internal/brew/brewtest"
)

// installedPayload is brew's `info --json=v2 --installed`: the formulae of
// sampleFormulaeJSON and one installed cask, in brew's shape.
var installedPayload = strings.TrimSuffix(strings.TrimSpace(sampleFormulaeJSON), "}") + `,
  "casks": [
    { "token": "firefox", "full_token": "firefox", "name": ["Firefox"], "tap": "homebrew/cask",
      "version": "135.0", "outdated": false, "installed": "135.0", "artifacts": [], "depends_on": {} }
  ]
}`

// laterInstalledPayload is what brew reads after the installed lists changed: one
// formula, fish, and one cask, iterm2.
const laterInstalledPayload = `{
  "formulae": [{ "name": "fish", "full_name": "fish", "tap": "homebrew/core",
    "versions": { "stable": "3.7.1" }, "installed": [], "dependencies": [] }],
  "casks": [
    { "token": "iterm2", "full_token": "iterm2", "name": ["iTerm2"], "tap": "homebrew/cask",
      "version": "3.5", "outdated": false, "installed": "3.5", "artifacts": [], "depends_on": {} }
  ]
}`

// outdatedPayload is brew's `outdated --json`: one formula and one cask.
const outdatedPayload = `{
  "formulae": [{ "name": "ripgrep", "installed_versions": ["14.1.1"], "current_version": "14.1.2", "pinned": false }],
  "casks": [{ "name": "firefox", "installed_versions": ["134.0"], "current_version": "135.0", "pinned": false }]
}`

// laterOutdatedPayload is brew's `outdated --json` after the outdated casks changed:
// no formula, and the cask iterm2.
const laterOutdatedPayload = `{
  "formulae": [],
  "casks": [{ "name": "iterm2", "installed_versions": ["3.4"], "current_version": "3.5", "pinned": false }]
}`

// TestInstalledReadsAtOnceShareOneBrewCall: formulae and casks read at the same
// time run `brew info --json=v2 --installed` once, and both come back right.
func TestInstalledReadsAtOnceShareOneBrewCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := brewtest.NewMockRunner()
		var calls int32
		gate := make(chan struct{})
		r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
			atomic.AddInt32(&calls, 1)
			<-gate
			return []byte(installedPayload), nil
		}
		cache := NewCache(time.Minute)
		formulae := NewFormulaeReader(r, cache)
		casks := NewCasksReader(r, cache)

		var wg sync.WaitGroup
		var gotFormulae []Formula
		var gotCasks []Cask
		var errF, errC error
		wg.Add(2)
		go func() {
			defer wg.Done()
			gotFormulae, errF = formulae.List(context.Background())
		}()
		go func() {
			defer wg.Done()
			gotCasks, errC = casks.List(context.Background())
		}()
		synctest.Wait()
		close(gate)
		wg.Wait()

		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("brew ran %d times for two concurrent reads, want 1", got)
		}
		if errF != nil || errC != nil {
			t.Fatalf("errors: formulae %v, casks %v", errF, errC)
		}
		if len(gotFormulae) != 3 || gotFormulae[0].Name != "ripgrep" {
			t.Errorf("formulae = %d entries, first %q; want 3, ripgrep", len(gotFormulae), gotFormulae[0].Name)
		}
		if len(gotCasks) != 1 || gotCasks[0].Name != "firefox" || gotCasks[0].Version != "135.0" {
			t.Errorf("casks = %+v; want one firefox 135.0", gotCasks)
		}
	})
}

// TestInstalledReadsOneAfterTheOtherShareOneBrewCall: the second read of the
// other kind is served by the first one's call.
func TestInstalledReadsOneAfterTheOtherShareOneBrewCall(t *testing.T) {
	r := brewtest.NewMockRunner()
	calls := 0
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		return []byte(installedPayload), nil
	}
	cache := NewCache(time.Minute)

	formulae, err := NewFormulaeReader(r, cache).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	casks, err := NewCasksReader(r, cache).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("brew ran %d times for two reads, want 1", calls)
	}
	if len(formulae) != 3 || len(casks) != 1 || casks[0].Name != "firefox" {
		t.Errorf("formulae %d entries, casks %+v; want 3 formulae and firefox", len(formulae), casks)
	}
	// Each kind is stored under its own key, with its own type.
	if f, ok := cachedValue[[]Formula](cache, KeyFormulaeList); !ok || len(f) != 3 {
		t.Errorf("KeyFormulaeList holds %d formulae (hit %v), want 3", len(f), ok)
	}
	if c, ok := cachedValue[[]Cask](cache, KeyCasksList); !ok || len(c) != 1 {
		t.Errorf("KeyCasksList holds %d casks (hit %v), want 1", len(c), ok)
	}
}

// TestInvalidatingCasksRefreshesBothKindsInOneCall: an invalidation of casks alone
// makes the next casks read run brew once, and that call also refreshes the formulae.
func TestInvalidatingCasksRefreshesBothKindsInOneCall(t *testing.T) {
	r := brewtest.NewMockRunner()
	calls := 0
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte(installedPayload), nil
		}
		return []byte(`{"formulae":[{ "name": "fish", "full_name": "fish", "tap": "homebrew/core",
			"versions": { "stable": "3.7.1" }, "installed": [], "dependencies": [] }],"casks":[]}`), nil
	}
	cache := NewCache(time.Minute)
	formulae := NewFormulaeReader(r, cache)
	casks := NewCasksReader(r, cache)
	ctx := context.Background()

	if _, err := formulae.List(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := casks.List(ctx); err != nil {
		t.Fatal(err)
	}
	cache.InvalidateFor("casks")

	gotCasks, err := casks.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(gotCasks) != 0 {
		t.Errorf("after the casks invalidation: brew ran %d times, casks %d; want 2 and 0", calls, len(gotCasks))
	}
	gotFormulae, err := formulae.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(gotFormulae) != 1 || gotFormulae[0].Name != "fish" {
		t.Errorf("formulae after the casks read: brew ran %d times, formulae %+v; want 2 and fish", calls, gotFormulae)
	}
}

// TestCaskInvalidatedDuringReadIsNotStoredButFormulaeAre: a write that drops the
// casks while the read is in flight keeps the read's casks out of the cache, and
// the formulae half is stored.
func TestCaskInvalidatedDuringReadIsNotStoredButFormulaeAre(t *testing.T) {
	r := brewtest.NewMockRunner()
	var calls atomic.Int32
	entered := make(chan struct{})
	gate := make(chan struct{})
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) == 1 {
			entered <- struct{}{}
			<-gate
			return []byte(installedPayload), nil
		}
		return []byte(laterInstalledPayload), nil
	}
	cache := NewCache(time.Minute)
	formulae := NewFormulaeReader(r, cache)
	casks := NewCasksReader(r, cache)
	ctx := context.Background()

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = casks.List(ctx)
	}()
	<-entered
	cache.Invalidate(KeyCasksList)
	close(gate)
	<-done

	gotFormulae, err := formulae.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || len(gotFormulae) != 3 || gotFormulae[0].Name != "ripgrep" {
		t.Errorf("formulae: brew ran %d times, %d entries; want 1 call and the first read's three", calls.Load(), len(gotFormulae))
	}
	gotCasks, err := casks.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || len(gotCasks) != 1 || gotCasks[0].Name != "iterm2" {
		t.Errorf("casks: brew ran %d times, casks %+v; want a second call and iterm2", calls.Load(), gotCasks)
	}
}

// TestReadAfterInvalidationDoesNotJoinOlderFlight: a formulae read that starts
// after the formulae were invalidated does not wait for the flight that began
// before it.
func TestReadAfterInvalidationDoesNotJoinOlderFlight(t *testing.T) {
	r := brewtest.NewMockRunner()
	var calls atomic.Int32
	entered := make(chan struct{})
	gate := make(chan struct{})
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if calls.Add(1) == 1 {
			entered <- struct{}{}
			<-gate
			return []byte(installedPayload), nil
		}
		return []byte(laterInstalledPayload), nil
	}
	cache := NewCache(time.Minute)
	formulae := NewFormulaeReader(r, cache)
	casks := NewCasksReader(r, cache)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = casks.List(context.Background())
	}()
	<-entered
	cache.Invalidate(KeyFormulaeList)

	got := make(chan []Formula, 1)
	go func() {
		f, _ := formulae.List(context.Background())
		got <- f
	}()
	select {
	case f := <-got:
		if len(f) != 1 || f[0].Name != "fish" {
			t.Errorf("formulae after the invalidation = %+v, want fish from a new call", f)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the formulae read joined the flight that began before the invalidation")
	}
	close(gate)
	<-done
	if calls.Load() != 2 {
		t.Errorf("brew ran %d times, want 2: one for the old flight and one for the new read", calls.Load())
	}
}

// TestPairedHalvesExpireOnTheirOwnTTLs: a fetch stores each kind under that kind's
// TTL, whichever reader asked for it. The formulae half, stored by a casks read,
// keeps the formulae TTL, and the casks half keeps the casks TTL.
func TestPairedHalvesExpireOnTheirOwnTTLs(t *testing.T) {
	r := brewtest.NewMockRunner()
	calls := 0
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		return []byte(installedPayload), nil
	}
	cache, advance := newCacheWithClock(time.Minute)
	formulae := NewFormulaeReader(r, cache)
	formulae.SetCacheTTLs(CacheTTLs{Formulae: time.Hour})
	casks := NewCasksReader(r, cache)
	casks.SetCacheTTLs(CacheTTLs{Casks: 50 * time.Millisecond})
	ctx := context.Background()

	if _, err := casks.List(ctx); err != nil {
		t.Fatal(err)
	}
	advance(100 * time.Millisecond)
	if _, err := formulae.List(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("formulae after 100ms: brew ran %d times, want 1 (formulae TTL is 1h)", calls)
	}
	if _, err := casks.List(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("casks after 100ms: brew ran %d times, want 2 (casks TTL is 50ms)", calls)
	}

	advance(2 * time.Minute)
	if _, err := formulae.List(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Errorf("formulae after 2m more: brew ran %d times, want 2 (still inside its 1h TTL)", calls)
	}
}

// TestPairedReadFailureReachesBothAndCachesNeither: a failed read fails the
// callers of both kinds at once, and neither kind is cached.
func TestPairedReadFailureReachesBothAndCachesNeither(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := brewtest.NewMockRunner()
		var calls int32
		gate := make(chan struct{})
		r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
			atomic.AddInt32(&calls, 1)
			<-gate
			return nil, &BrewExitError{Command: "info", ExitCode: 1}
		}
		cache := NewCache(time.Minute)
		formulae := NewFormulaeReader(r, cache)
		casks := NewCasksReader(r, cache)

		var wg sync.WaitGroup
		var errF, errC error
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, errF = formulae.List(context.Background())
		}()
		go func() {
			defer wg.Done()
			_, errC = casks.List(context.Background())
		}()
		synctest.Wait()
		close(gate)
		wg.Wait()

		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("brew ran %d times for two concurrent reads, want 1", got)
		}
		if !IsExitCode(errF, 1) || !IsExitCode(errC, 1) {
			t.Errorf("errors: formulae %v, casks %v; want the exit 1 error for both", errF, errC)
		}
		if _, ok := cache.Get(KeyFormulaeList); ok {
			t.Error("the failed read cached the formulae")
		}
		if _, ok := cache.Get(KeyCasksList); ok {
			t.Error("the failed read cached the casks")
		}
	})
}

// TestOutdatedReadsAtOnceShareOneBrewCall: the outdated formulae and casks read
// at the same time run `brew outdated --json` once, and both come back right.
func TestOutdatedReadsAtOnceShareOneBrewCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := brewtest.NewMockRunner()
		var calls int32
		gate := make(chan struct{})
		r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
			atomic.AddInt32(&calls, 1)
			<-gate
			return []byte(outdatedPayload), nil
		}
		cache := NewCache(time.Minute)
		formulae := NewFormulaeReader(r, cache)
		casks := NewCasksReader(r, cache)

		var wg sync.WaitGroup
		var gotFormulae []Formula
		var gotCasks []Cask
		wg.Add(2)
		go func() {
			defer wg.Done()
			gotFormulae, _ = formulae.Outdated(context.Background())
		}()
		go func() {
			defer wg.Done()
			gotCasks, _ = casks.Outdated(context.Background())
		}()
		synctest.Wait()
		close(gate)
		wg.Wait()

		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("brew ran %d times for two concurrent reads, want 1", got)
		}
		if len(gotFormulae) != 1 || gotFormulae[0].Name != "ripgrep" || gotFormulae[0].NewVersion != "14.1.2" {
			t.Errorf("outdated formulae = %+v; want ripgrep to 14.1.2", gotFormulae)
		}
		if len(gotCasks) != 1 || gotCasks[0].Name != "firefox" || gotCasks[0].NewVersion != "135.0" {
			t.Errorf("outdated casks = %+v; want firefox to 135.0", gotCasks)
		}
	})
}

// TestOutdatedReadsOneAfterTheOtherShareOneBrewCall: the second outdated read of
// the other kind is served by the first one's call.
func TestOutdatedReadsOneAfterTheOtherShareOneBrewCall(t *testing.T) {
	r := brewtest.NewMockRunner()
	calls := 0
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		return []byte(outdatedPayload), nil
	}
	cache := NewCache(time.Minute)

	if _, err := NewFormulaeReader(r, cache).Outdated(context.Background()); err != nil {
		t.Fatal(err)
	}
	casks, err := NewCasksReader(r, cache).Outdated(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(casks) != 1 {
		t.Errorf("brew ran %d times, casks %d; want 1 call and 1 cask", calls, len(casks))
	}
	if f, ok := cachedValue[[]Formula](cache, KeyOutdatedFormulae); !ok || len(f) != 1 || f[0].Name != "ripgrep" {
		t.Errorf("KeyOutdatedFormulae holds %+v (hit %v), want ripgrep", f, ok)
	}
	if c, ok := cachedValue[[]Cask](cache, KeyOutdatedCasks); !ok || len(c) != 1 || c[0].Name != "firefox" {
		t.Errorf("KeyOutdatedCasks holds %+v (hit %v), want firefox", c, ok)
	}
}

// TestInvalidatingOutdatedCasksRefreshesBothKindsInOneCall: dropping the outdated
// casks alone makes the next casks read run brew once, and that call also
// refreshes the outdated formulae.
func TestInvalidatingOutdatedCasksRefreshesBothKindsInOneCall(t *testing.T) {
	r := brewtest.NewMockRunner()
	calls := 0
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte(outdatedPayload), nil
		}
		return []byte(laterOutdatedPayload), nil
	}
	cache := NewCache(time.Minute)
	formulae := NewFormulaeReader(r, cache)
	casks := NewCasksReader(r, cache)
	ctx := context.Background()

	if _, err := formulae.Outdated(ctx); err != nil {
		t.Fatal(err)
	}
	cache.Invalidate(KeyOutdatedCasks)

	gotCasks, err := casks.Outdated(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(gotCasks) != 1 || gotCasks[0].Name != "iterm2" {
		t.Errorf("casks after the invalidation: brew ran %d times, casks %+v; want 2 and iterm2", calls, gotCasks)
	}
	gotFormulae, err := formulae.Outdated(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(gotFormulae) != 0 {
		t.Errorf("outdated formulae after the casks read: brew ran %d times, formulae %+v; want 2 and none", calls, gotFormulae)
	}
}
