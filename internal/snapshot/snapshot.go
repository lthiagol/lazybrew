// Package snapshot saves the last good read of each panel, so a launch can show
// it while the live reads run. Each Homebrew keeps one file. A missing,
// damaged, other-format or other-brew file loads as nothing.
package snapshot

import (
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"lazybrew/internal/brew"
)

// formatVersion goes up when a saved value changes meaning under the same types.
// A change of the types themselves shows in typesSum. An older file then loads
// as nothing.
const formatVersion = 1

// maxFileSize bounds what Load reads. A real snapshot is a few hundred KiB.
const maxFileSize = 64 << 20

// Data is what one launch shows from the last session.
//
// Gob drops the difference between nil and empty slices, so a loaded slice may
// be nil where it was empty. Nothing may rely on it.
type Data struct {
	Formulae Part[[]brew.Formula]
	Casks    Part[[]brew.Cask]
	Outdated Part[Outdated]
	Taps     Part[Taps]
}

// Part is one panel's last good read. A zero At means the panel was never read.
type Part[T any] struct {
	At    time.Time
	Value T
}

// Outdated is the Outdated panel: the outdated formulae and casks.
type Outdated struct {
	Formulae []brew.Formula
	Casks    []brew.Cask
}

// Taps is the Taps panel, with the trust state brew reported for it.
type Taps struct {
	Taps         []brew.Tap
	TrustUnknown bool
	Trusted      []brew.TrustEntry
}

// header is the first gob value of a file, then the Data. The file ends with
// the SHA-256 of everything before it, so a flipped or cut byte loads as nothing.
type header struct {
	FormatVersion int
	Types         string // typesSum of the lazybrew that wrote the file
	BrewPath      string
}

// typesSum is a fingerprint of Data's fields, names and types all the way down.
// Gob leaves a field the file does not have at zero, without an error, so a file
// written before a field was added would load with a wrong value.
var typesSum = fingerprint(reflect.TypeFor[Data]())

func fingerprint(t reflect.Type) string {
	h := sha256.New()
	seen := map[reflect.Type]bool{}
	var walk func(t reflect.Type)
	walk = func(t reflect.Type) {
		fmt.Fprintf(h, "%s %s;", t.Kind(), t)
		if seen[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case reflect.Slice, reflect.Array, reflect.Pointer:
			walk(t.Elem())
		case reflect.Map:
			walk(t.Key())
			walk(t.Elem())
		case reflect.Struct:
			for i := range t.NumField() {
				if f := t.Field(i); f.IsExported() {
					fmt.Fprintf(h, "%s:", f.Name)
					walk(f.Type)
				}
			}
		}
	}
	walk(t)
	return hex.EncodeToString(h.Sum(nil))
}

// Store reads and writes the snapshot of one Homebrew.
type Store struct {
	dir      string
	brewPath string
	maxSize  int64
	rename   func(oldpath, newpath string) error // os.Rename; tests swap it
}

// New returns the store for the brew at brewPath, kept in dir.
func New(dir, brewPath string) *Store {
	return &Store{dir: dir, brewPath: brewPath, maxSize: maxFileSize, rename: os.Rename}
}

// file is the snapshot's path. A short hash of the brew path keeps two
// Homebrews on one machine apart.
func (s *Store) file() string {
	sum := sha256.Sum256([]byte(s.brewPath))
	return filepath.Join(s.dir, "snapshot-"+hex.EncodeToString(sum[:8])+".gob")
}

// Load returns the saved data, or the zero Data when there is nothing usable.
// It is silent and never fails.
func (s *Store) Load() Data {
	b, ok := s.read()
	if !ok {
		return Data{}
	}
	if len(b) < sha256.Size {
		return Data{}
	}
	body := b[:len(b)-sha256.Size]
	if sum := sha256.Sum256(body); !bytes.Equal(sum[:], b[len(body):]) {
		return Data{}
	}
	dec := gob.NewDecoder(bytes.NewReader(body))
	var h header
	if dec.Decode(&h) != nil || h.FormatVersion != formatVersion || h.Types != typesSum || h.BrewPath != s.brewPath {
		return Data{}
	}
	var got Data
	if dec.Decode(&got) != nil {
		return Data{}
	}
	now := time.Now()
	got.Formulae = fresh(got.Formulae, now)
	got.Casks = fresh(got.Casks, now)
	got.Outdated = fresh(got.Outdated, now)
	got.Taps = fresh(got.Taps, now)
	return got
}

// read returns the file's bytes, or false when it is missing, not a regular file
// (opening a FIFO would block the launch) or over the size limit.
func (s *Store) read() ([]byte, bool) {
	if fi, err := os.Stat(s.file()); err != nil || !fi.Mode().IsRegular() {
		return nil, false
	}
	f, err := os.Open(s.file())
	if err != nil {
		return nil, false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() > s.maxSize {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, s.maxSize))
	return b, err == nil
}

// fresh drops a part whose read time is after now: the clock went back, so the
// part cannot be trusted and its panel shows as never read.
func fresh[T any](p Part[T], now time.Time) Part[T] {
	if p.At.After(now) {
		return Part[T]{}
	}
	return p
}

// Save replaces the snapshot with d.
func (s *Store) Save(d Data) error {
	b, err := encode(d, header{FormatVersion: formatVersion, Types: typesSum, BrewPath: s.brewPath})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return s.replace(b)
}

// replace writes b to a temp file beside the snapshot, then renames it over the
// snapshot, so a reader sees the old file or the new one, never a mix. A failed
// write removes its temp file. There is no fsync: a lost snapshot costs nothing.
func (s *Store) replace(b []byte) error {
	s.dropOldTemps()
	tmp, err := os.CreateTemp(s.dir, "snapshot-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = s.rename(tmp.Name(), s.file())
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// dropOldTemps removes the temp files of saves that a quit cut short. A save takes
// far less than an hour, so an older one is nobody's.
func (s *Store) dropOldTemps() {
	names, _ := filepath.Glob(filepath.Join(s.dir, "snapshot-*.tmp"))
	for _, name := range names {
		if fi, err := os.Lstat(name); err == nil && time.Since(fi.ModTime()) > time.Hour {
			os.Remove(name)
		}
	}
}

// encode returns the file bytes: the header, the Data, then the SHA-256 of both.
func encode(d Data, h header) ([]byte, error) {
	var out bytes.Buffer
	enc := gob.NewEncoder(&out)
	if err := enc.Encode(h); err != nil {
		return nil, err
	}
	if err := enc.Encode(d); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(out.Bytes())
	out.Write(sum[:])
	return out.Bytes(), nil
}
