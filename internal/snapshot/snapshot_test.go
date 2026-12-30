package snapshot

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"syscall"
	"testing"
	"time"

	"lazybrew/internal/brew"
)

const testBrew = "/opt/homebrew/bin/brew"

// fillBase is a past instant without a monotonic reading or a location, so it
// survives gob unchanged.
var fillBase = time.Now().Add(-time.Hour).Round(0).UTC()

// fill sets every exported field under v to a non-zero value. A kind it does not
// handle fails the test, so a new field type gets a deliberate case here.
func fill(t *testing.T, v reflect.Value, next func() int) {
	t.Helper()
	n := next()
	switch {
	case v.Type() == reflect.TypeOf(time.Time{}):
		v.Set(reflect.ValueOf(fillBase.Add(time.Duration(n) * time.Second)))
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fill(t, v.Field(i), next)
			}
		}
	case v.Kind() == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range 2 {
			fill(t, v.Index(i), next)
		}
	case v.Kind() == reflect.String:
		v.SetString(fmt.Sprintf("x%d", n))
	case v.Kind() == reflect.Bool:
		v.SetBool(true)
	case v.Kind() >= reflect.Int && v.Kind() <= reflect.Int64:
		v.SetInt(int64(n))
	default:
		t.Fatalf("fill: no value for %s; extend fill and this round trip", v.Type())
	}
}

// sampleN is a Data whose parts all differ with k, for tests that compare whole
// values.
func sampleN(k int) Data {
	at := fillBase.Add(time.Duration(k) * time.Second)
	var fs []brew.Formula
	for j := range k {
		fs = append(fs, brew.Formula{Name: fmt.Sprintf("f%d-%d", k, j)})
	}
	return Data{
		Formulae: Part[[]brew.Formula]{At: at, Value: fs},
		Casks:    Part[[]brew.Cask]{At: at, Value: []brew.Cask{{Name: fmt.Sprintf("c%d", k)}}},
		Outdated: Part[Outdated]{At: at, Value: Outdated{Casks: []brew.Cask{{Name: fmt.Sprintf("o%d", k)}}}},
		Taps:     Part[Taps]{At: at, Value: Taps{Taps: []brew.Tap{{Name: fmt.Sprintf("t%d", k)}}, TrustUnknown: true}},
	}
}

// frame returns the file bytes for d under the given header fields.
func frame(t *testing.T, version int, brewPath string, d Data) []byte {
	t.Helper()
	b, err := encode(d, header{FormatVersion: version, Types: typesSum, BrewPath: brewPath})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRoundTripKeepsEveryField(t *testing.T) {
	s := New(t.TempDir(), testBrew)
	var want Data
	n := 0
	fill(t, reflect.ValueOf(&want).Elem(), func() int { n++; return n })
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	if got := s.Load(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Load after Save:\n got %+v\nwant %+v", got, want)
	}
}

func TestLoadNothingWhenMissing(t *testing.T) {
	t.Run("no file", func(t *testing.T) {
		if got := New(t.TempDir(), testBrew).Load(); !reflect.DeepEqual(got, Data{}) {
			t.Fatalf("Load with no file = %+v", got)
		}
	})
	t.Run("no dir", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "gone")
		if got := New(dir, testBrew).Load(); !reflect.DeepEqual(got, Data{}) {
			t.Fatalf("Load with no dir = %+v", got)
		}
	})
	t.Run("empty file", func(t *testing.T) {
		s := New(t.TempDir(), testBrew)
		writeFile(t, s.file(), nil)
		if got := s.Load(); !reflect.DeepEqual(got, Data{}) {
			t.Fatalf("Load of empty file = %+v", got)
		}
	})
}

func TestLoadNothingWhenCut(t *testing.T) {
	s := New(t.TempDir(), testBrew)
	d := sampleN(3)
	writeFile(t, s.file(), frame(t, formatVersion, testBrew, d))
	b := readFile(t, s.file())
	for n := range len(b) {
		writeFile(t, s.file(), b[:n])
		if got := s.Load(); !reflect.DeepEqual(got, Data{}) {
			t.Fatalf("file cut to %d of %d bytes loaded %+v", n, len(b), got)
		}
	}
	writeFile(t, s.file(), b)
	if got := s.Load(); !reflect.DeepEqual(got, d) {
		t.Fatal("control: the uncut file did not load")
	}
}

func TestLoadNothingWhenFlipped(t *testing.T) {
	s := New(t.TempDir(), testBrew)
	d := sampleN(3)
	writeFile(t, s.file(), frame(t, formatVersion, testBrew, d))
	b := readFile(t, s.file())
	for i := range len(b) {
		c := bytes.Clone(b)
		c[i] ^= 0xff
		writeFile(t, s.file(), c)
		if got := s.Load(); !reflect.DeepEqual(got, Data{}) {
			t.Fatalf("byte %d of %d flipped loaded %+v", i, len(b), got)
		}
	}
}

func TestLoadNothingForOtherFormat(t *testing.T) {
	s := New(t.TempDir(), testBrew)
	d := sampleN(2)
	writeFile(t, s.file(), frame(t, formatVersion+1, testBrew, d))
	if got := s.Load(); !reflect.DeepEqual(got, Data{}) {
		t.Fatalf("file of format %d loaded %+v", formatVersion+1, got)
	}
	writeFile(t, s.file(), frame(t, formatVersion, testBrew, d))
	if got := s.Load(); !reflect.DeepEqual(got, d) {
		t.Fatal("control: a file of the current format did not load")
	}
}

func TestLoadNothingForOtherBrewPath(t *testing.T) {
	dir := t.TempDir()
	a := New(dir, "/opt/homebrew/bin/brew")
	b := New(dir, "/usr/local/bin/brew")
	if err := a.Save(sampleN(2)); err != nil {
		t.Fatal(err)
	}
	if err := b.Save(sampleN(3)); err != nil {
		t.Fatal(err)
	}
	if a.file() == b.file() {
		t.Fatal("two Homebrews share one snapshot file")
	}
	if got := a.Load(); !reflect.DeepEqual(got, sampleN(2)) {
		t.Fatal("saving the second Homebrew changed the first one's snapshot")
	}
	writeFile(t, b.file(), readFile(t, a.file()))
	if got := b.Load(); !reflect.DeepEqual(got, Data{}) {
		t.Fatalf("a snapshot of another brew path loaded %+v", got)
	}
}

func TestLoadNothingOverSizeLimit(t *testing.T) {
	s := New(t.TempDir(), testBrew)
	if s.maxSize != 64<<20 {
		t.Fatalf("size limit = %d, want 64 MiB", s.maxSize)
	}
	d := sampleN(3)
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(s.file())
	if err != nil {
		t.Fatal(err)
	}
	s.maxSize = fi.Size() - 1
	if got := s.Load(); !reflect.DeepEqual(got, Data{}) {
		t.Fatal("a file one byte over the limit loaded")
	}
	s.maxSize = fi.Size()
	if got := s.Load(); !reflect.DeepEqual(got, d) {
		t.Fatal("a file exactly at the limit did not load")
	}
}

func TestLoadDropsPartWithFutureTime(t *testing.T) {
	s := New(t.TempDir(), testBrew)
	d := sampleN(2)
	d.Formulae.At = time.Now().Add(time.Hour)
	if err := s.Save(d); err != nil {
		t.Fatal(err)
	}
	want := sampleN(2)
	want.Formulae = Part[[]brew.Formula]{}
	if got := s.Load(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Load with a future part:\n got %+v\nwant %+v", got, want)
	}
}

func TestSaveMakesPrivateDirAndFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cache")
	s := New(dir, testBrew)
	if err := s.Save(sampleN(1)); err != nil {
		t.Fatal(err)
	}
	di, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := di.Mode().Perm(); got != 0o700 {
		t.Fatalf("dir mode = %o, want 700", got)
	}
	fi, err := os.Stat(s.file())
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("file mode = %o, want 600", got)
	}
}

func TestSaveFailureKeepsOldFile(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, testBrew)
	old := sampleN(1)
	if err := s.Save(old); err != nil {
		t.Fatal(err)
	}
	s.rename = func(string, string) error { return errors.New("rename refused") }
	if err := s.Save(sampleN(2)); err == nil {
		t.Fatal("Save with a refused rename returned nil")
	}
	if got := s.Load(); !reflect.DeepEqual(got, old) {
		t.Fatal("a failed save changed the old snapshot")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(s.file()) {
		t.Fatalf("files after a failed save = %v, want only the snapshot", entries)
	}
}

func TestSaveReturnsErrorWhenDirUnusable(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	writeFile(t, blocker, nil)
	s := New(filepath.Join(blocker, "cache"), testBrew)
	if err := s.Save(sampleN(1)); err == nil {
		t.Fatal("Save into a dir under a file returned nil")
	}
}

func TestConcurrentSavesLoadWholeData(t *testing.T) {
	dir := t.TempDir()
	const writers, rounds = 4, 25
	cands := make([]Data, writers)
	for k := range cands {
		cands[k] = sampleN(k + 1)
	}
	stop := make(chan struct{})
	var readers sync.WaitGroup
	readers.Add(1)
	go func() {
		defer readers.Done()
		s := New(dir, testBrew)
		for {
			select {
			case <-stop:
				return
			default:
			}
			got := s.Load()
			if reflect.DeepEqual(got, Data{}) {
				continue
			}
			ok := false
			for _, c := range cands {
				ok = ok || reflect.DeepEqual(got, c)
			}
			if !ok {
				t.Errorf("Load returned a mix of saves: %+v", got)
				return
			}
		}
	}()
	var writing sync.WaitGroup
	for k := range writers {
		writing.Add(1)
		go func() {
			defer writing.Done()
			s := New(dir, testBrew)
			for range rounds {
				if err := s.Save(cands[k]); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	writing.Wait()
	close(stop)
	readers.Wait()
	if got := New(dir, testBrew).Load(); reflect.DeepEqual(got, Data{}) {
		t.Fatal("no snapshot after the saves")
	}
}

// TestLoadNothingForOtherTypes: a file of a lazybrew whose saved types differ
// loads nothing, since gob would leave the fields it lacks at zero.
func TestLoadNothingForOtherTypes(t *testing.T) {
	s := New(t.TempDir(), "/opt/homebrew/bin/brew")
	d := Data{Taps: Part[Taps]{At: time.Now().Add(-time.Hour), Value: Taps{Taps: []brew.Tap{{Name: "user/repo"}}}}}
	b, err := encode(d, header{FormatVersion: formatVersion, Types: "older", BrewPath: s.brewPath})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.file(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.Load(); !got.Taps.At.IsZero() {
		t.Error("a file with other types loaded")
	}
}

// TestFingerprintSeesEveryLevel: a field added or retyped deep inside changes the
// fingerprint. The inner types share one name, as a type does across versions.
func TestFingerprintSeesEveryLevel(t *testing.T) {
	base := func() string {
		type inner struct{ A string }
		return fingerprint(reflect.TypeFor[[]inner]())
	}()
	added := func() string {
		type inner struct {
			A string
			B bool
		}
		return fingerprint(reflect.TypeFor[[]inner]())
	}()
	retyped := func() string {
		type inner struct{ A int }
		return fingerprint(reflect.TypeFor[[]inner]())
	}()
	if added == base {
		t.Error("an added field did not change it")
	}
	if retyped == base {
		t.Error("a retyped field did not change it")
	}
}

// TestLoadDoesNotBlockOnAFIFO: something odd at the snapshot's path must not hold
// the launch.
func TestLoadDoesNotBlockOnAFIFO(t *testing.T) {
	s := New(t.TempDir(), "/opt/homebrew/bin/brew")
	if err := syscall.Mkfifo(s.file(), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan Data, 1)
	go func() { done <- s.Load() }()
	select {
	case got := <-done:
		if !reflect.DeepEqual(got, Data{}) {
			t.Errorf("a FIFO loaded %+v", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Load blocks on a FIFO")
	}
}

// TestSaveDropsTempFilesOfDeadSaves: a quit during a save leaves its temp file; a
// later save removes it, and leaves the one of a save that may still run.
func TestSaveDropsTempFilesOfDeadSaves(t *testing.T) {
	s := New(t.TempDir(), "/opt/homebrew/bin/brew")
	dead := filepath.Join(s.dir, "snapshot-1.tmp")
	running := filepath.Join(s.dir, "snapshot-2.tmp")
	for _, name := range []string{dead, running} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(dead, old, old); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(Data{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dead); !os.IsNotExist(err) {
		t.Errorf("the dead save's temp file is still there: %v", err)
	}
	if _, err := os.Stat(running); err != nil {
		t.Errorf("a running save's temp file is gone: %v", err)
	}
}
