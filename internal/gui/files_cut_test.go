package gui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
)

// TestCutDirKeepsTheFileName: a path too wide loses directory cells, never the
// file name's while the name fits.
func TestCutDirKeepsTheFileName(t *testing.T) {
	const zip = "libexec/src/archive/zip/testdata/"
	for _, c := range []struct {
		path string
		w    int
		want string
	}{
		{"bin/go", 48, "bin/go"},
		{"abc/def/file", 9, "a…ef/file"},
		{"abc/file", 6, "…/file"},
		{"abc/file", 5, "file"},
		{"abc/longname", 5, "lo…me"},
		{"longname", 5, "lo…me"},
	} {
		if got := cutDir(c.path, c.w); got != c.want {
			t.Errorf("cutDir(%q, %d) = %q, want %q", c.path, c.w, got, c.want)
		}
	}
	a := cutDir(zip+"go126-libarchive-deflate-zeros-5g.zsparse", 48)
	b := cutDir(zip+"infozip-libarchive-deflate-zeros-5g.zsparse", 48)
	if a == b || !strings.HasSuffix(a, "go126-libarchive-deflate-zeros-5g.zsparse") {
		t.Errorf("two files of one directory draw as %q and %q", a, b)
	}
}

// TestFilesTabKeepsTheFileName: the tab's rows are cut that way.
func TestFilesTabKeepsTheFileName(t *testing.T) {
	const dir = "/k/libexec/src/archive/zip/testdata/"
	got := ansi.Strip(renderFiles(dir+"go126-libarchive-deflate-zeros-5g.zsparse\n/k/bin/go", 48, false))
	if !strings.Contains(got, "/go126-libarchive-deflate-zeros-5g.zsparse") {
		t.Errorf("the file name is cut:\n%s", got)
	}
}

// TestFilesRowStylesDirectoryAndName: the directory is muted, the name is not.
func TestFilesRowStylesDirectoryAndName(t *testing.T) {
	got := renderFiles("/k/a/bin/x\n/k/b/y", 48, false)
	if want := style.MutedText.Render("a/bin/") + style.TextStyle.Render("x"); !strings.Contains(got, want) {
		t.Errorf("no row %q in %q", want, got)
	}
}

// TestOutdatedFooterBeforeTheRead: with no rows yet there is nothing to act on.
func TestOutdatedFooterBeforeTheRead(t *testing.T) {
	p := &panelData{id: PanelOutdated}
	if h := outdatedHints(p); len(h) != 1 || h[0] != keyCopy {
		t.Errorf("hints = %v, want the copy key alone", h)
	}
	p.items, p.formulae = []string{"a"}, []brew.Formula{{Name: "a"}}
	if h := outdatedHints(p); len(h) < 2 {
		t.Errorf("hints = %v, want the upgrade keys", h)
	}
}
