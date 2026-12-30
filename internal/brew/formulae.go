package brew

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

type FormulaeReader interface {
	List(ctx context.Context) ([]Formula, error)
	Outdated(ctx context.Context) ([]Formula, error)
	Leaves(ctx context.Context) ([]string, error)
	Deps(ctx context.Context, name string) (string, error)
	Uses(ctx context.Context, name string) ([]string, error)
	SetCacheTTLs(ttls CacheTTLs)
}

type FormulaeWriter interface {
	Install(ctx context.Context, name string) (<-chan string, <-chan error)
	Uninstall(ctx context.Context, name string) (<-chan string, <-chan error)
	Reinstall(ctx context.Context, name string) (<-chan string, <-chan error)
	Upgrade(ctx context.Context, name string) (<-chan string, <-chan error)
	Pin(ctx context.Context, name string) error
	Unpin(ctx context.Context, name string) error
}

type formulaeReader struct {
	runner Runner
	cache  *Cache
}

type formulaeWriter struct {
	runner Runner
	cache  *Cache
}

func NewFormulaeReader(runner Runner, cache *Cache) FormulaeReader {
	return &formulaeReader{runner: runner, cache: cache}
}

func NewFormulaeWriter(runner Runner, cache *Cache) FormulaeWriter {
	return &formulaeWriter{runner: runner, cache: cache}
}

type formulaeJSON struct {
	Formulae []formulaJSON `json:"formulae"`
}

type formulaJSON struct {
	Name                string          `json:"name"`
	FullName            string          `json:"full_name"`
	Tap                 string          `json:"tap"`
	Versions            versionsJSON    `json:"versions"`
	Desc                string          `json:"desc"`
	Homepage            string          `json:"homepage"`
	License             string          `json:"license"`
	Installed           []installedJSON `json:"installed"`
	Dependencies        flexStrings     `json:"dependencies"`
	BuildDependencies   []string        `json:"build_dependencies"`
	Caveats             string          `json:"caveats"`
	KegOnly             bool            `json:"keg_only"`
	Bottle              bottleJSON      `json:"bottle"`
	Pinned              bool            `json:"pinned"`
	Aliases             []string        `json:"aliases,omitempty"`
	Binaries            []string        `json:"binaries,omitempty"`
	InstalledDependents []string        `json:"installed_dependents,omitempty"`
	ListVersions        []string        `json:"list_versions,omitempty"`
	Revision            int             `json:"revision,omitempty"`
	Shadowed            bool            `json:"shadowed,omitempty"`
	Outdated            bool            `json:"outdated"`
}

type versionsJSON struct {
	Stable string `json:"stable"`
	Head   string `json:"head"`
}

type installedJSON struct {
	Version             string      `json:"version"`
	InstalledOnRequest  bool        `json:"installed_on_request"`
	InstalledAsDep      bool        `json:"installed_as_dependency"`
	Time                int64       `json:"time"`
	RuntimeDependencies flexStrings `json:"runtime_dependencies"`
}

type bottleJSON struct {
	Stable stableBottleJSON `json:"stable"`
}

// stableBottleJSON's files are read only for their count: the platform names
// are the keys, and each value is left undecoded.
type stableBottleJSON struct {
	Files map[string]json.RawMessage `json:"files"`
}

// infoJSON is `brew info --json=v2 --installed`: the formulae and the casks in one payload.
type infoJSON struct {
	formulaeJSON
	casksJSON
}

type outdatedJSON struct {
	Formulae []outdatedFormulaJSON `json:"formulae"`
	Casks    []outdatedCaskJSON    `json:"casks"`
}

// outdatedFormulaJSON's name is the full name (user/tap/foo for a tap formula):
// brew writes no full_name.
type outdatedFormulaJSON struct {
	Name              string   `json:"name"`
	InstalledVersions []string `json:"installed_versions"`
	CurrentVersion    string   `json:"current_version"`
	Pinned            bool     `json:"pinned"`
}

// outdatedCaskJSON's name is the cask's token. brew writes no full_name.
type outdatedCaskJSON struct {
	Name              string   `json:"name"`
	InstalledVersions []string `json:"installed_versions"`
	CurrentVersion    string   `json:"current_version"`
	Pinned            bool     `json:"pinned"`
}

func (s *formulaeReader) List(ctx context.Context) ([]Formula, error) {
	if formulae, ok := cachedValue[[]Formula](s.cache, KeyFormulaeList); ok {
		return formulae, nil
	}
	formulae, _, err := readInstalled(ctx, s.runner, s.cache)
	return formulae, err
}

func (s *formulaeReader) Outdated(ctx context.Context) ([]Formula, error) {
	if outdated, ok := cachedValue[[]Formula](s.cache, KeyOutdatedFormulae); ok {
		return outdated, nil
	}
	outdated, _, err := readOutdated(ctx, s.runner, s.cache)
	return outdated, err
}

// readInstalled is the installed formulae and casks, from one
// `brew info --json=v2 --installed`. Each kind is cached under its own key.
func readInstalled(ctx context.Context, runner Runner, cache *Cache) ([]Formula, []Cask, error) {
	return cachedPair(ctx, cache, KeyFormulaeList, KeyCasksList, func(ctx context.Context) ([]Formula, []Cask, error) {
		var data infoJSON
		if err := runner.ExecuteJSON(ctx, &data, "info", "--json=v2", "--installed"); err != nil {
			return nil, nil, err
		}

		formulae := make([]Formula, 0, len(data.Formulae))
		for _, f := range data.Formulae {
			formulae = append(formulae, parseFormula(f))
		}
		casks := make([]Cask, 0, len(data.Casks))
		for _, c := range data.Casks {
			casks = append(casks, parseCask(c))
		}
		return formulae, casks, nil
	})
}

// readOutdated is the outdated formulae and casks, from one `brew outdated --json`.
// Each kind is cached under its own key.
func readOutdated(ctx context.Context, runner Runner, cache *Cache) ([]Formula, []Cask, error) {
	return cachedPair(ctx, cache, KeyOutdatedFormulae, KeyOutdatedCasks, func(ctx context.Context) ([]Formula, []Cask, error) {
		output, err := runner.Execute(ctx, "outdated", "--json")
		if err != nil {
			return nil, nil, err
		}

		var data outdatedJSON
		if err := json.Unmarshal(output, &data); err != nil {
			return nil, nil, err
		}
		return outdatedFormulae(data.Formulae), outdatedCasks(data.Casks), nil
	})
}

func outdatedFormulae(items []outdatedFormulaJSON) []Formula {
	outdated := make([]Formula, 0, len(items))
	for _, of := range items {
		formula := Formula{
			Name:       lastPart(of.Name),
			FullName:   of.Name,
			Pinned:     of.Pinned,
			Outdated:   true,
			NewVersion: of.CurrentVersion,
		}
		// Oldest keg first, as in parseFormula: the last is the newest.
		if n := len(of.InstalledVersions); n > 0 {
			formula.Version = of.InstalledVersions[n-1]
		}
		outdated = append(outdated, formula)
	}
	return outdated
}

// SetCacheTTLs configures how long `brew list` and `brew outdated` results
// are reused. A zero TTL is the cache default (30s).
func (s *formulaeReader) SetCacheTTLs(ttls CacheTTLs) {
	s.cache.setTTL(KeyFormulaeList, ttls.Formulae)
	s.cache.setTTL(KeyOutdatedFormulae, ttls.Outdated)
}

// lastPart is the name after its last slash: the short name of a tap-qualified
// name such as user/tap/foo.
func lastPart(name string) string {
	return name[strings.LastIndex(name, "/")+1:]
}

// nonEmptyLines splits output into lines, trims each, and drops the empty ones.
func nonEmptyLines(output []byte) []string {
	lines := make([]string, 0)
	for _, line := range strings.Split(string(output), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func (s *formulaeReader) Leaves(ctx context.Context) ([]string, error) {
	output, err := s.runner.Execute(ctx, "leaves")
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(output), nil
}

func (s *formulaeReader) Deps(ctx context.Context, name string) (string, error) {
	output, err := s.runner.Execute(ctx, "deps", "--tree", name)
	if err != nil {
		return "", err
	}
	return string(output), nil
}

func (s *formulaeReader) Uses(ctx context.Context, name string) ([]string, error) {
	output, err := s.runner.Execute(ctx, "uses", "--installed", name)
	if err != nil {
		return nil, err
	}
	return nonEmptyLines(output), nil
}

func (s *formulaeWriter) Install(ctx context.Context, name string) (<-chan string, <-chan error) {
	return streamWrite(ctx, s.runner, s.cache, "install", "install", name)
}

func (s *formulaeWriter) Uninstall(ctx context.Context, name string) (<-chan string, <-chan error) {
	return streamWrite(ctx, s.runner, s.cache, "uninstall", "uninstall", name)
}

func (s *formulaeWriter) Reinstall(ctx context.Context, name string) (<-chan string, <-chan error) {
	return streamWrite(ctx, s.runner, s.cache, "reinstall", "reinstall", name)
}

func (s *formulaeWriter) Upgrade(ctx context.Context, name string) (<-chan string, <-chan error) {
	args := []string{"upgrade"}
	if name != "" {
		args = append(args, name)
	}
	return streamWrite(ctx, s.runner, s.cache, "upgrade", args...)
}

func (s *formulaeWriter) Pin(ctx context.Context, name string) error {
	defer s.cache.InvalidateFor("pin")
	err := executeWrite(ctx, s.runner, "pin", name)
	return err
}

func (s *formulaeWriter) Unpin(ctx context.Context, name string) error {
	defer s.cache.InvalidateFor("unpin")
	err := executeWrite(ctx, s.runner, "unpin", name)
	return err
}

func parseFormula(f formulaJSON) Formula {
	var installedOn time.Time
	var version string
	var installedOnReq, installedAsDep bool
	var deps []string

	if len(f.Installed) > 0 {
		// brew lists the kegs oldest first, so the last is the newest.
		inst := f.Installed[len(f.Installed)-1]
		version = inst.Version
		installedOn = time.Unix(inst.Time, 0)
		installedOnReq = inst.InstalledOnRequest
		installedAsDep = inst.InstalledAsDep
		deps = []string(inst.RuntimeDependencies)
	} else {
		if f.Versions.Stable != "" {
			version = f.Versions.Stable
		}
		// Brew records runtime dependencies only for installed kegs, so an
		// uninstalled formula shows its declared dependencies instead.
		deps = []string(f.Dependencies)
	}

	buildDeps := append([]string(nil), f.BuildDependencies...)

	bottled := len(f.Bottle.Stable.Files) > 0

	// brew's own flag: an installed formula with a newer stable version, or a
	// newer revision of the same version, is outdated. The new version carries
	// the revision as brew writes it, 2_1.
	var newVersion string
	outdated := len(f.Installed) > 0 && f.Outdated
	if outdated {
		newVersion = f.Versions.Stable
		if f.Revision > 0 {
			newVersion += "_" + strconv.Itoa(f.Revision)
		}
		// A HEAD keg is upgraded to a newer HEAD, never to the stable version.
		if strings.HasPrefix(version, "HEAD") {
			newVersion = "HEAD"
		}
	}

	return Formula{
		Name:                f.Name,
		FullName:            f.FullName,
		Tap:                 f.Tap,
		Version:             version,
		Outdated:            outdated,
		NewVersion:          newVersion,
		Description:         f.Desc,
		Homepage:            f.Homepage,
		License:             f.License,
		Pinned:              f.Pinned,
		Dependencies:        deps,
		BuildDeps:           buildDeps,
		Caveats:             f.Caveats,
		KegOnly:             f.KegOnly,
		Bottled:             bottled,
		InstalledOnReq:      installedOnReq,
		InstalledAsDep:      installedAsDep,
		InstalledOn:         installedOn,
		Aliases:             f.Aliases,
		Binaries:            f.Binaries,
		InstalledDependents: f.InstalledDependents,
		ListVersions:        f.ListVersions,
		Revision:            f.Revision,
		Shadowed:            f.Shadowed,
	}
}
