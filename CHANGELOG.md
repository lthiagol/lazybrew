# Changelog

What was built, newest first. Finished work goes under
Unreleased; a release renames that section to its tag and date.

## Unreleased

## v1.4.3 (2026-12-29)

### Changed
- The README's screenshots show the current interface. `make screenshots` records
  them with vhs over a fake brew.

## v1.4.2 (2026-12-29)

### Added
- Install with Homebrew: `brew install lthiagol/tap/lazybrew`.

## v1.4.1 (2026-12-26)

### Fixed
- Taps › Formulae scrolls without delay in a tap of thousands of formulae: its
  table is drawn once, not on every key.
- `R` runs `brew doctor` once, after the update it starts, not also before it.
- Quitting stops a brew read that is still running, such as the launch's
  `brew doctor`, and none starts after it. A running write is still interrupted,
  not killed.

## v1.4.0 (2026-12-26)

### Added
- The dashboard is clickable: a row of Outdated, Services or Taps opens its panel
  on that row, and the other cards open what they count. Enter does the same for
  the selected Status row.
- The Health card shows what the Missing, Vulns, Cleanup and Unused checks found,
  once they have run; a click on a line opens its tab.
- `/` filters Outdated, Taps & Trust and Services in place, as on Formulae and
  Casks. A tap stays above its matching items.
- A batch upgrade says how many of its packages the filter hides.

### Fixed
- The Files tab names the directory the files share once, and shows each path from
  there with its file name whole. A copy keeps the full paths.
- Taps › Formulae shows each name without repeating the tap.
- Outdated says "Everything is up to date" when nothing is outdated, and offers no
  upgrade keys then.
- The header says "1 cask" and "1 formula".
- A batch upgrade runs in list order.
- The untrust dialog says whether it is about a formula, a cask or a command.

## v1.3.1 (2026-12-23)

### Added
- The Caveats tab of a cask shows brew's caveats.

### Fixed
- The vulnerability scan counts each severity of a package, not all under the worst.
- Brewfile dump says where it saved the file.
- A failed run shows its whole error, under the status row when it is long.
- A list shows its hidden rows again when its box grows or the list gets shorter.
- Opening a filter with `/` keeps the selected row on screen.
- A panel that is read again keeps its content on screen.
- A long version shows only the new one, or none, before the package's name is cut.
- The uninstall dialog says that brew may refuse while other packages depend on it.
- Cleanup, Unused and Search name the key to press as it works now.

### Changed
- The keys in the main box's border suit the selected row: upgrade leads on an
  outdated package, and install shows only on Search. Info tabs no longer repeat them.
- `brew update` no longer covers the main pane: the header shows it and how to
  cancel it.

## v1.3.0 (2026-12-23)

### Added
- A launch shows the last session's Formulae, Casks, Outdated, Taps and dashboard
  counts at once, marked "Updating" until brew has answered.
  A failed read keeps them and says so, with their age. Keys that write wait for the live list.
  Services are not saved. The file is in the user's cache directory
  (`lazybrew/snapshot-*.gob`).

### Fixed
- Homebrew 7: reads use the `--json` form each brew command accepts now.
- A failed `brew outdated`, `missing`, `doctor` or `search` shows its error, never
  "up to date" or an empty list.
- Formulae and Casks mark outdated packages.
- An incomplete vulnerability scan says so instead of giving an all-clear.
- Untap, repair, trust and untrust act on the row their dialog named, even when
  the list changes while it is open.
- The uninstall dialog opens at once and takes no "yes" until brew has said what
  depends on the package; a failed check says so.
- Upgrading a cask from Outdated, and fetching, pass the package's kind to brew.
- Packages from third-party taps are recognised as installed in Leaves, Used By,
  dependency lists and Search, and are not mixed up with a core package of the
  same name. Used By marks installed casks too.
- A panel that failed to load shows the error and how to retry, not an empty text.
- The bottom bar shows in terminals 32 to 34 rows tall, where the left boxes
  pushed it off the screen.
- Services show brew's own status; the dashboard counts failed ones apart.
- Outdated Info shows only what is known, and whether a cask is pinned.
- An older read that lands late never replaces a newer one, in panels, tabs and
  Search; a read that a write overlapped runs again.
- `R` reads a panel again whose first load failed.
- Quitting while brew writes asks first. Quitting, `Esc` and a closed terminal
  interrupt brew so it can clean up, and kill it only after 10 s.
- Pins, Brewfile installs and cleanups, and a failed sudo retry reload the lists;
  the Search info pane is read again after a write.
- The Doctor tab and the Health card show the same run, which has 60 s to answer.
- A vulnerability report older than the last package change says so.

### Changed
- Fewer brew calls: one read serves Formulae and Casks, one both kinds of
  Outdated, and one the services list and details.
- Used By and Files read once, for the row the cursor rests on, and cancel a read
  left behind.
- Launch runs `brew doctor` once, after the launch update when there is one.
- A finished task reloads only the panels it can change.
- The dashboard fills the main pane and lists the doctor warnings, the outdated
  packages, the services (failed ones first) and the taps behind its counts.
- A panel's keys are in the bottom border of the main box; the bottom bar holds
  the global keys, centred. More of a panel's keys fit.
- One loading style: a word and three moving dots, such as "Updating ∙●∙". A box
  being read shows it from the first frame.
- Ages have no seconds: under a minute is "<1m ago", and the header redraws once
  a minute, when its age changes.
- An idle lazybrew draws nothing: the spinner ticks only while something loads
  or runs.
- Charm stack and modules updated (bubbletea 2.4.1, bubbles 2.2.2, x/ansi
  0.12.2); building needs Go 1.27.
- One Makefile for local and CI use (`make ci`, `make gate`, `make install`);
  CI runs on Gitea.
- `make doctor` checks the build and runtime dependencies, read-only.

## v1.2.1 (2026-11-26)

### Added
- The Status dashboard loads while the launch `brew update` runs, and no longer
  waits for `brew doctor`.

### Fixed
- Confirmed actions act on the package the dialog named.
- Tap formulae are written, pinned and unpinned by their full name.
- Writes run off the UI loop; reads shared by several callers keep their own
  timeouts.
- Stale preview and search-info reads are dropped.
- Menus scroll with the cursor.
- Config: TTLs under a second are rejected, and a bad TTL names its key.

## v1.2.0 (2026-11-23)

### Added
- Live stderr lines in write operations.
- The Cleanup and Unused tabs say how to run cleanup and autoremove.
- Readable contrast in the Latte theme.

### Fixed
- A refresh ends only when its own reads have landed.
- A dry-run cleanup or autoremove that exits 1 is logged as a warning.

## v1.1.0 (2026-11-22)

### Added
- New look on the Charm v2 stack: themes, icon sets, one-row header, dashboard
  cards, full-width tables, dialogs, stacked toasts, animations, mouse support.
- Background preload of every panel after the Status dashboard.
- Services: Info view, state-aware start, stop and restart, and a Logs tab that
  follows the log.
- Taps & Trust: trusted items under their tap, trust toggle and item menu, untap.
- Operation view with steps, elapsed time and batch progress.
- A step that needs sudo can run again in the terminal.

### Changed
- Fewer brew calls: per-class cache TTLs, lazy panels, shared reads, one
  `tap-info` call for all taps.
- Brew reads have timeouts.

### Fixed
- Cancel stops brew's whole process group.
- `brew doctor` warnings are read from stderr.

## v1.0.0-rc1 (2026-07-26)

First tagged version.
