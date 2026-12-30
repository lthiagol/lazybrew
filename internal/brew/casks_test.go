package brew

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"lazybrew/internal/brew/brewtest"
)

func TestCasksReaderList(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		return []byte(`{
			"casks": [
				{
					"name": "google-chrome",
					"full_name": "google-chrome",
					"tap": "homebrew/cask",
					"version": "132.0.6834.160",
					"desc": "Web browser",
					"homepage": "https://www.google.com/chrome/",
					"auto_updates": true,
					"pinned": false
				},
				{
					"name": "firefox",
					"full_name": "firefox",
					"tap": "homebrew/cask",
					"version": "135.0",
					"desc": "Mozilla Firefox",
					"homepage": "https://www.mozilla.org/firefox/",
					"auto_updates": false,
					"pinned": true
				}
			]
		}`), nil
	}
	cache := NewCache(time.Minute)
	reader := NewCasksReader(r, cache)

	casks, err := reader.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(casks) != 2 {
		t.Fatalf("expected 2 casks, got %d", len(casks))
	}

	chrome := casks[0]
	if chrome.Name != "google-chrome" {
		t.Errorf("Name = %q, want google-chrome", chrome.Name)
	}
	if !chrome.AutoUpdates {
		t.Error("google-chrome should have auto_updates")
	}
	if chrome.Pinned {
		t.Error("google-chrome should not be pinned")
	}

	firefox := casks[1]
	if firefox.Name != "firefox" {
		t.Errorf("Name = %q, want firefox", firefox.Name)
	}
	if !firefox.Pinned {
		t.Error("firefox should be pinned (6.0.0)")
	}
}

func TestCasksReaderListCached(t *testing.T) {
	callCount := 0
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		callCount++
		return []byte(`{"casks":[]}`), nil
	}
	cache := NewCache(time.Minute)
	reader := NewCasksReader(r, cache)

	reader.List(context.Background())
	reader.List(context.Background())

	if callCount != 1 {
		t.Errorf("expected 1 brew call, got %d", callCount)
	}
}

func TestCasksReaderOutdated(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		return []byte(`{"casks":[{"name":"firefox","installed_versions":["134.0"],"current_version":"135.0","pinned":true,"pinned_version":"134.0"}]}`), nil
	}
	cache := NewCache(time.Minute)
	reader := NewCasksReader(r, cache)

	outdated, err := reader.Outdated(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(outdated) != 1 {
		t.Fatalf("expected 1, got %d", len(outdated))
	}
	if outdated[0].Name != "firefox" || !outdated[0].Outdated || !outdated[0].Pinned || outdated[0].NewVersion != "135.0" {
		t.Errorf("got %+v", outdated[0])
	}
}

// TestCasksOutdatedNamesAreTheToken: brew writes an outdated cask's token as
// name and no full_name (cmd/outdated.rb json_info), so FullName comes from the
// token.
//
// testdata/outdated_casks_v2.json is BUILT, not captured: it follows brew's
// Cask#outdated_info (installed_versions, current_version, pinned) because
// nothing was outdated on this machine when it was written. Replace it with a
// real capture once a cask is outdated.
func TestCasksOutdatedNamesAreTheToken(t *testing.T) {
	raw, err := os.ReadFile("testdata/outdated_casks_v2.json")
	if err != nil {
		t.Fatal(err)
	}
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		return raw, nil
	}
	outdated, err := NewCasksReader(r, NewCache(time.Minute)).Outdated(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(outdated) != 1 {
		t.Fatalf("expected 1 outdated, got %d", len(outdated))
	}
	c := outdated[0]
	if c.Name != "firefox" || c.FullName != "firefox" {
		t.Errorf("Name, FullName = %q, %q; want firefox, firefox", c.Name, c.FullName)
	}
	if c.Version != "134.0" || c.NewVersion != "135.0" {
		t.Errorf("versions = %q -> %q, want 134.0 -> 135.0", c.Version, c.NewVersion)
	}
}

func TestCasksWriterInstall(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
		ch := make(chan string, 1)
		errCh := make(chan error, 1)
		ch <- "installed"
		close(ch)
		close(errCh)
		return ch, errCh
	}
	cache := NewCache(time.Minute)
	writer := NewCasksWriter(r, cache)

	ch, errCh := writer.Install(context.Background(), "firefox")
	if line := <-ch; line != "installed" {
		t.Errorf("got %q, want installed", line)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestCasksWriterZap(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
		ch := make(chan string, 1)
		errCh := make(chan error, 1)
		ch <- "zapped"
		close(ch)
		close(errCh)
		return ch, errCh
	}
	cache := NewCache(time.Minute)
	writer := NewCasksWriter(r, cache)

	ch, errCh := writer.Zap(context.Background(), "firefox")
	if line := <-ch; line != "zapped" {
		t.Errorf("got %q, want zapped", line)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestCasksWriterUninstall(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
		if len(args) < 2 || args[0] != "uninstall" || args[1] != "--cask" {
			t.Errorf("args = %v, want [uninstall --cask <name>]", args)
		}
		ch := make(chan string, 1)
		errCh := make(chan error, 1)
		ch <- "uninstalled"
		close(ch)
		close(errCh)
		return ch, errCh
	}
	cache := NewCache(time.Minute)
	writer := NewCasksWriter(r, cache)

	ch, errCh := writer.Uninstall(context.Background(), "firefox")
	if line := <-ch; line != "uninstalled" {
		t.Errorf("got %q, want uninstalled", line)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestCasksWriterReinstall(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
		if len(args) < 2 || args[0] != "reinstall" || args[1] != "--cask" {
			t.Errorf("args = %v, want [reinstall --cask <name>]", args)
		}
		ch := make(chan string, 1)
		errCh := make(chan error, 1)
		ch <- "reinstalled"
		close(ch)
		close(errCh)
		return ch, errCh
	}
	cache := NewCache(time.Minute)
	writer := NewCasksWriter(r, cache)

	ch, errCh := writer.Reinstall(context.Background(), "firefox")
	if line := <-ch; line != "reinstalled" {
		t.Errorf("got %q, want reinstalled", line)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestCasksWriterUpgrade(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
		if len(args) < 2 || args[0] != "upgrade" || args[1] != "--cask" {
			t.Errorf("args = %v, want [upgrade --cask <name>]", args)
		}
		ch := make(chan string, 1)
		errCh := make(chan error, 1)
		ch <- "upgraded"
		close(ch)
		close(errCh)
		return ch, errCh
	}
	cache := NewCache(time.Minute)
	writer := NewCasksWriter(r, cache)

	ch, errCh := writer.Upgrade(context.Background(), "firefox")
	if line := <-ch; line != "upgraded" {
		t.Errorf("got %q, want upgraded", line)
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestCasksWriterUpgradeAll(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteStreamFn = func(ctx context.Context, args ...string) (<-chan string, <-chan error) {
		if len(args) != 2 || args[0] != "upgrade" || args[1] != "--cask" {
			t.Errorf("args = %v, want [upgrade --cask] (no name)", args)
		}
		ch := make(chan string, 1)
		errCh := make(chan error, 1)
		close(ch)
		close(errCh)
		return ch, errCh
	}
	cache := NewCache(time.Minute)
	writer := NewCasksWriter(r, cache)

	ch, errCh := writer.Upgrade(context.Background(), "")
	if _, ok := <-ch; ok {
		t.Error("expected closed output channel")
	}
	if err := <-errCh; err != nil {
		t.Fatal(err)
	}
}

func TestCasksOutdatedCoalescesConcurrentCalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := brewtest.NewMockRunner()
		var calls int32
		gate := make(chan struct{})
		r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
			atomic.AddInt32(&calls, 1)
			<-gate
			return []byte(`{"casks":[{"name":"firefox","installed_versions":["134.0"],"current_version":"135.0"}]}`), nil
		}
		cache := NewCache(time.Minute)
		reader := NewCasksReader(r, cache)

		const goroutines = 8
		results := make([][]Cask, goroutines)
		errs := make([]error, goroutines)
		var wg sync.WaitGroup
		for i := 0; i < goroutines; i++ {
			i := i
			wg.Add(1)
			go func() {
				defer wg.Done()
				o, err := reader.Outdated(context.Background())
				results[i] = o
				errs[i] = err
			}()
		}

		synctest.Wait()
		close(gate)
		wg.Wait()

		if got := atomic.LoadInt32(&calls); got != 1 {
			t.Fatalf("expected 1 brew invocation for %d concurrent callers, got %d", goroutines, got)
		}
		for i, r := range results {
			if r == nil {
				t.Errorf("result[%d] = nil", i)
			}
			if errs[i] != nil {
				t.Errorf("errs[%d] = %v", i, errs[i])
			}
		}
	})
}

func TestCasksOutdatedCachesWithinTTL(t *testing.T) {
	r := brewtest.NewMockRunner()
	var calls int32
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		atomic.AddInt32(&calls, 1)
		return []byte(`{"casks":[{"name":"firefox","installed_versions":["134.0"],"current_version":"135.0"}]}`), nil
	}
	cache := NewCache(time.Minute)
	reader := NewCasksReader(r, cache)
	reader.SetCacheTTLs(CacheTTLs{Outdated: time.Hour})

	for i := 0; i < 5; i++ {
		_, err := reader.Outdated(context.Background())
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Errorf("expected 1 shell invocation within TTL across 5 calls, got %d", got)
	}
}

// TestCasksReaderOutdatedFailureIsNotCached: a failed `brew outdated --cask` is an
// error, not an empty list, and it is not cached: the next call runs brew again.
func TestCasksReaderOutdatedFailureIsNotCached(t *testing.T) {
	r := brewtest.NewMockRunner()
	calls := 0
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		calls++
		return nil, &BrewExitError{Command: "outdated", ExitCode: 1}
	}
	reader := NewCasksReader(r, NewCache(time.Minute))

	for i := range 2 {
		outdated, err := reader.Outdated(context.Background())
		if !IsExitCode(err, 1) {
			t.Fatalf("call %d: err = %v, want the exit 1 error", i+1, err)
		}
		if outdated != nil {
			t.Errorf("call %d: outdated = %+v, want none", i+1, outdated)
		}
	}
	if calls != 2 {
		t.Errorf("brew outdated ran %d times, want 2: a failed read must not be cached", calls)
	}
}

// TestCasksListOutdatedFlag: brew's outdated flag on an installed cask sets
// Outdated, and the new version is the cask's version, which is the latest one.
// The installed version stays in Version.
func TestCasksListOutdatedFlag(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		return []byte(`{"casks":[
  { "token": "firefox", "full_token": "firefox", "name": ["Firefox"], "tap": "homebrew/cask",
    "version": "135.0", "outdated": true, "installed": "134.0", "artifacts": [], "depends_on": {} },
  { "token": "iterm2", "full_token": "iterm2", "name": ["iTerm2"], "tap": "homebrew/cask",
    "version": "3.5", "outdated": false, "installed": "3.5", "artifacts": [], "depends_on": {} }
]}`), nil
	}
	reader := NewCasksReader(r, NewCache(time.Minute))

	casks, err := reader.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Cask{}
	for _, c := range casks {
		byName[c.Name] = c
	}
	firefox := byName["firefox"]
	if !firefox.Outdated || firefox.Version != "134.0" || firefox.NewVersion != "135.0" {
		t.Errorf("firefox = Outdated %v, Version %q, NewVersion %q; want true, 134.0, 135.0",
			firefox.Outdated, firefox.Version, firefox.NewVersion)
	}
	iterm := byName["iterm2"]
	if iterm.Outdated || iterm.NewVersion != "" {
		t.Errorf("iterm2 = Outdated %v, NewVersion %q; want false and no new version", iterm.Outdated, iterm.NewVersion)
	}
}
