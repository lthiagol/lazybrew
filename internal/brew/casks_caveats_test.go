package brew

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestCaskCaveats: brew's caveats reach the cask; null is none.
func TestCaskCaveats(t *testing.T) {
	raw, err := os.ReadFile("testdata/casks_installed.json")
	if err != nil {
		t.Fatal(err)
	}
	var data casksJSON
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	with, without := 0, 0
	for _, cj := range data.Casks {
		c := parseCask(cj)
		if strings.HasPrefix(c.Caveats, "To use additional binary components") {
			with++
		} else if c.Caveats == "" {
			without++
		}
	}
	if with != 1 || with+without != len(data.Casks) {
		t.Errorf("%d of %d casks have the fixture's caveats, %d have none", with, len(data.Casks), without)
	}
}
