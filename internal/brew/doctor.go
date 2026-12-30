package brew

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type DiagnosticsReader interface {
	Doctor(ctx context.Context) ([]DoctorWarning, error)
	Missing(ctx context.Context) ([]MissingDep, error)
	VulnsReport(ctx context.Context) (VulnReport, error)
	Config(ctx context.Context) (*BrewConfig, error)
	LastUpdate(ctx context.Context) (time.Time, error)
	CleanupPreview(ctx context.Context) (CleanupPreview, error)
	AutoremovePreview(ctx context.Context) (AutoremovePreview, error)
	SetCacheTTLs(ttls CacheTTLs)
}

type DiagnosticsWriter interface {
	Update(ctx context.Context) (<-chan string, <-chan error)
	Cleanup(ctx context.Context) (<-chan string, <-chan error)
	Autoremove(ctx context.Context) (<-chan string, <-chan error)
}

type MissingDep struct {
	Formula string
	Missing string
}

type diagnosticsReader struct {
	runner    Runner
	cache     *Cache
	doctorTTL time.Duration

	repoMu sync.Mutex
	repo   string // brew --repository, read once by repository()
}

type diagnosticsWriter struct {
	runner Runner
	cache  *Cache
}

func NewDiagnosticsReader(runner Runner, cache *Cache) DiagnosticsReader {
	return &diagnosticsReader{runner: runner, cache: cache}
}

func NewDiagnosticsWriter(runner Runner, cache *Cache) DiagnosticsWriter {
	return &diagnosticsWriter{runner: runner, cache: cache}
}

func (s *diagnosticsReader) Doctor(ctx context.Context) ([]DoctorWarning, error) {
	return cached(ctx, s.cache, KeyDoctorResult, s.doctorTTL, func(ctx context.Context) ([]DoctorWarning, bool, error) {
		output, err := s.runner.Execute(ctx, "doctor")
		text := string(output)
		if strings.Contains(text, "Your system is ready to brew") {
			return []DoctorWarning{}, true, nil
		}
		if err != nil {
			// brew doctor exits 1 when warnings are found and prints them on
			// stderr. Parse stdout, then stderr. Exit 1 with no warning in
			// either is a failure, not a clean result.
			var exit *BrewExitError
			if !errors.As(err, &exit) || exit.ExitCode != 1 {
				return nil, false, err
			}
			warnings := parseDoctorWarnings(text + "\n" + exit.Stderr)
			if len(warnings) == 0 {
				return nil, false, err
			}
			return warnings, true, nil
		}
		return parseDoctorWarnings(text), true, nil
	})
}

// LastUpdate is when brew last updated its taps: the mtime of
// $(brew --repository)/.git/FETCH_HEAD. A brew with no FETCH_HEAD yet gives the
// zero time. The file is read directly; git is not run.
func (s *diagnosticsReader) LastUpdate(ctx context.Context) (time.Time, error) {
	repo, err := s.repository(ctx)
	if err != nil {
		return time.Time{}, err
	}
	info, err := os.Stat(filepath.Join(repo, ".git", "FETCH_HEAD"))
	if errors.Is(err, fs.ErrNotExist) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return info.ModTime(), nil
}

// repository is brew --repository. It is read once; a failed read is not kept,
// so the next call tries again.
func (s *diagnosticsReader) repository(ctx context.Context) (string, error) {
	s.repoMu.Lock()
	defer s.repoMu.Unlock()
	if s.repo != "" {
		return s.repo, nil
	}
	output, err := s.runner.Execute(ctx, "--repository")
	if err != nil {
		return "", err
	}
	repo := strings.TrimSpace(string(output))
	if repo == "" {
		return "", errors.New("brew --repository printed no path")
	}
	s.repo = repo
	return repo, nil
}

// SetCacheTTLs configures the cache TTL for `brew doctor` results. A zero TTL
// is the cache default.
func (s *diagnosticsReader) SetCacheTTLs(ttls CacheTTLs) {
	s.doctorTTL = ttls.Doctor
}

func parseDoctorWarnings(text string) []DoctorWarning {
	var warnings []DoctorWarning
	lines := strings.Split(text, "\n")
	var current DoctorWarning

	for _, line := range lines {
		if strings.HasPrefix(line, "Warning:") || strings.HasPrefix(line, "Error:") {
			if current.Title != "" {
				warnings = append(warnings, current)
			}
			current = DoctorWarning{
				Title:   strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "Warning:"), "Error:")),
				Details: "",
			}
		} else if current.Title != "" {
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				if current.Details != "" {
					current.Details += "\n"
				}
				current.Details += trimmed
			}
		}
	}
	if current.Title != "" {
		warnings = append(warnings, current)
	}

	return warnings
}

func (s *diagnosticsReader) Missing(ctx context.Context) ([]MissingDep, error) {
	output, err := s.runner.Execute(ctx, "missing")
	if err != nil {
		// `brew missing` exits 1 when dependencies are missing and prints
		// them on stdout. Exit 1 with no rows is a failure. Classify strictly
		// by exit code: the old substring match on the error text treated ANY
		// failure of the missing command (the command name contains
		// "missing") as success (r1 finding 18).
		if IsExitCode(err, 1) {
			if missing := s.parseMissingOutput(string(output)); len(missing) > 0 {
				return missing, nil
			}
			// With a single package installed brew prints its missing
			// dependencies without the "name: " prefix.
			var exit *BrewExitError
			names := strings.TrimSpace(string(output))
			if names != "" && errors.As(err, &exit) && !hasErrorLine(exit.Stderr) {
				return []MissingDep{{Formula: "installed package", Missing: names}}, nil
			}
		}
		return nil, err
	}

	return s.parseMissingOutput(string(output)), nil
}

func (s *diagnosticsReader) parseMissingOutput(text string) []MissingDep {
	var missing []MissingDep
	for _, line := range nonEmptyLines([]byte(text)) {
		parts := strings.SplitN(line, ": ", 2)
		if len(parts) == 2 {
			missing = append(missing, MissingDep{
				Formula: strings.TrimSpace(parts[0]),
				Missing: strings.TrimSpace(parts[1]),
			})
		}
	}
	return missing
}

// VulnsReport is brew vulns' report, read from its JSON. brew vulns exits 1 when
// it finds vulnerabilities and prints the JSON report on stdout, so exit 1 with a
// JSON report is a result. Exit 1 with no JSON, or with an Error: line on stderr,
// is a failure: brew did not run the check (an unknown command, a network error).
// Exit 0 with output that is not JSON falls back to its text.
func (s *diagnosticsReader) VulnsReport(ctx context.Context) (VulnReport, error) {
	output, err := s.runner.Execute(ctx, "vulns", "--json", "--max-summary", "0")
	if err == nil {
		return parseVulnReport(output), nil
	}
	var exit *BrewExitError
	if !errors.As(err, &exit) || exit.ExitCode != 1 {
		return VulnReport{}, err
	}
	report := parseVulnReport(output)
	if !report.Parsed || hasErrorLine(exit.Stderr) {
		return VulnReport{}, err
	}
	return report, nil
}

// hasErrorLine reports whether a line of stderr starts with Error:.
func hasErrorLine(stderr string) bool {
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Error:") {
			return true
		}
	}
	return false
}

func (s *diagnosticsReader) Config(ctx context.Context) (*BrewConfig, error) {
	return cached(ctx, s.cache, KeyConfig, 0, func(ctx context.Context) (*BrewConfig, bool, error) {
		output, err := s.runner.Execute(ctx, "config")
		if err != nil {
			return nil, false, err
		}

		cfg := &BrewConfig{}
		lines := strings.Split(string(output), "\n")
		for _, line := range lines {
			parts := strings.SplitN(line, ": ", 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			// The core tap's line is the time of its JSON cache, or its HEAD for
			// a git clone: brew prints no tap name. OS is macOS: on a Mac.
			switch {
			case key == "HOMEBREW_VERSION":
				cfg.HomebrewVersion = value
			case key == "HOMEBREW_PREFIX":
				cfg.Prefix = value
			case key == "Core tap JSON" || key == "Core tap HEAD":
				cfg.CoreTap = value
				cfg.CoreTapLabel = key
			case key == "OS" || key == "macOS":
				cfg.OS = value
			}
		}
		return cfg, true, nil
	})
}

func (s *diagnosticsWriter) Update(ctx context.Context) (<-chan string, <-chan error) {
	return streamWrite(ctx, s.runner, s.cache, "update", "update")
}

// Cleanup runs brew cleanup. The dry run is CleanupPreview, a read.
func (s *diagnosticsWriter) Cleanup(ctx context.Context) (<-chan string, <-chan error) {
	return streamWrite(ctx, s.runner, s.cache, "cleanup", "cleanup")
}

// Autoremove runs brew autoremove. The dry run is AutoremovePreview, a read.
func (s *diagnosticsWriter) Autoremove(ctx context.Context) (<-chan string, <-chan error) {
	return streamWrite(ctx, s.runner, s.cache, "autoremove", "autoremove")
}
