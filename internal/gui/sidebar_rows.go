package gui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"lazybrew/internal/brew"
	"lazybrew/internal/gui/style"
	"lazybrew/internal/gui/textutil"
)

// minSidebarName is the least room a name keeps before its right-hand text
// gives way: a version is dropped before a name is cut to a stub.
const minSidebarName = 6

// tapItemIndent is the lead of a trusted item under its tap: a tree mark drawn
// before the item's glyph.
const tapItemIndent = "   └ "

// sidebarCells is one sidebar row before it is laid out: an indent, a status
// glyph, the name, right-aligned text (a version, a status word), its short
// form for a narrow row, and a trailing glyph. Each part carries its own role,
// so a highlighted row can take the row background on every part.
type sidebarCells struct {
	indent, icon, name, right, short, tail string
	iconRole, rightRole                    lipgloss.Style
	tailRole                               lipgloss.Style
}

// sidebarRow draws row idx of the panel's list at width w. A row the typed
// data covers is drawn from it; any other row is its item text. The highlight
// is for the focused box only: an unfocused box shows the marker alone.
func (p *panelData) sidebarRow(idx, w int, batch map[batchKey]bool, ic style.Icons, focused bool) string {
	selected := idx == p.selected
	k, inBatch := p.batchKeyAt(idx)
	marked := inBatch && batch[k]

	marker, markerRole := "  ", style.NormalItem
	switch {
	case selected && marked:
		marker, markerRole = "▸●", style.AccentText
	case selected:
		marker, markerRole = "▸ ", style.AccentText
	case marked:
		marker, markerRole = "● ", style.OutdatedBadge
	}

	cells, ok := p.typedRow(idx, ic)
	if !ok {
		cells = sidebarCells{name: p.items[idx]}
	}
	hl := selected && focused
	nameRole := style.NormalItem
	if hl {
		nameRole = style.SelectedItem
	}
	return layoutSidebarRow(cells, sidebarRowRoles{marker: marker, markerRole: markerRole, nameRole: nameRole}, w, hl)
}

// sidebarRowRoles are the parts of a row that do not come from its data.
type sidebarRowRoles struct {
	marker     string
	markerRole lipgloss.Style
	nameRole   lipgloss.Style
}

// rightText is the right-hand text of a row with avail cells for the text's
// leading space and the name. The full text goes first, then the short form,
// each kept while it leaves the whole name room. Else the shortest form stays
// if it leaves the name minSidebarName cells; else no text.
func rightText(c sidebarCells, avail int) string {
	need := max(minSidebarName, lipgloss.Width(c.name))
	for _, t := range []string{c.right, c.short} {
		if t != "" && avail-lipgloss.Width(" "+t) >= need {
			return t
		}
	}
	shortest := c.short
	if shortest == "" {
		shortest = c.right
	}
	if shortest != "" && avail-lipgloss.Width(" "+shortest) >= minSidebarName {
		return shortest
	}
	return ""
}

// layoutSidebarRow lays the row out at exactly w cells: the marker, the glyph,
// the name, then the right-hand text flush right and the trailing glyph. The
// right-hand text gives way in steps (rightText) before the name is cut with an
// ellipsis. When hl is set every part is drawn on the selected background.
func layoutSidebarRow(c sidebarCells, r sidebarRowRoles, w int, hl bool) string {
	// The highlight background is read once for the row, and the plain
	// separator cell is drawn once for every gap between parts (cr3 AC-06).
	surface := style.SurfaceColor
	cell := func(s string, st lipgloss.Style) string {
		if hl {
			st = st.Background(surface)
		}
		return st.Render(s)
	}
	sep := cell(" ", lipgloss.NewStyle())

	lead := ""
	if c.icon != "" {
		lead = c.icon + " "
	}
	tail := ""
	if c.tail != "" {
		tail = " " + c.tail
	}

	fixed := lipgloss.Width(r.marker) + lipgloss.Width(c.indent) + lipgloss.Width(lead) + lipgloss.Width(tail)
	text := rightText(c, w-fixed)
	right := ""
	if text != "" {
		right = " " + text
	}
	room := max(0, w-fixed-lipgloss.Width(right))
	name := textutil.Clip(c.name, room)
	name += strings.Repeat(" ", max(0, room-lipgloss.Width(name)))

	line := cell(r.marker, r.markerRole)
	if c.indent != "" {
		line += cell(c.indent, style.SubtleText)
	}
	if lead != "" {
		line += cell(c.icon, c.iconRole) + sep
	}
	line += cell(name, r.nameRole)
	if right != "" {
		line += sep + cell(text, c.rightRole)
	}
	if tail != "" {
		line += sep + cell(c.tail, c.tailRole)
	}
	return textutil.Fit(line, w)
}

// typedRow is row idx of the panel's list, built from the panel's typed data.
// ok is false when the panel holds no typed row at idx.
func (p *panelData) typedRow(idx int, ic style.Icons) (sidebarCells, bool) {
	switch p.id {
	case PanelFormulae:
		if idx < len(p.formulae) {
			return formulaCells(p.formulae[idx], ic), true
		}
	case PanelCasks:
		if idx < len(p.casks) {
			return caskCells(p.casks[idx], ic), true
		}
	case PanelOutdated:
		// The formulae come first in the list, then the casks.
		if idx < len(p.formulae) {
			f := p.formulae[idx]
			return outdatedCells(f.Name, f.Version, f.NewVersion, ic), true
		}
		if i := idx - len(p.formulae); i >= 0 && i < len(p.casks) {
			c := p.casks[i]
			return outdatedCells(c.Name, c.Version, c.NewVersion, ic), true
		}
	case PanelTaps:
		if r, ok := p.tapRowAt(idx); ok {
			if r.tap >= 0 {
				return tapCells(p.taps[r.tap], !p.trustUnknown, ic), true
			}
			return trustedCells(p.trusted[r.item], r.under, ic), true
		}
	case PanelServices:
		if idx < len(p.services) {
			return serviceCells(p.services[idx], ic), true
		}
	case PanelSearch:
		if idx < len(p.results) {
			return searchCells(p.results[idx], ic), true
		}
	}
	return sidebarCells{}, false
}

// versionCell is the version text of a row: the installed version, or
// `installed → latest` while an upgrade is waiting. Its short form is `→ latest`,
// and is empty when there is no upgrade.
func versionCell(version, newVersion string, outdated bool) (right, short string, role lipgloss.Style) {
	if outdated && newVersion != "" {
		return version + " → " + newVersion, "→ " + newVersion, style.OutdatedBadge
	}
	return version, "", style.SubtleText
}

func formulaCells(f brew.Formula, ic style.Icons) sidebarCells {
	c := installedCells(f.Name, f.Version, f.NewVersion, f.Outdated, ic)
	if f.Pinned {
		c.tail, c.tailRole = ic.Pinned, style.PinnedBadge
	}
	return c
}

func caskCells(cask brew.Cask, ic style.Icons) sidebarCells {
	return installedCells(cask.Name, cask.Version, cask.NewVersion, cask.Outdated, ic)
}

// installedCells is a formula or cask on the Formulae or Casks list: an
// installed glyph, or an outdated one with the version it would change to.
func installedCells(name, version, newVersion string, outdated bool, ic style.Icons) sidebarCells {
	c := sidebarCells{name: name, icon: ic.Installed, iconRole: style.InstalledBadge}
	if outdated {
		c.icon, c.iconRole = ic.Upgradable, style.OutdatedBadge
	}
	c.right, c.short, c.rightRole = versionCell(version, newVersion, outdated)
	return c
}

// outdatedCells is a row on the Outdated list: every row is waiting for an
// upgrade, so it always shows `installed → latest`.
func outdatedCells(name, version, newVersion string, ic style.Icons) sidebarCells {
	c := sidebarCells{name: name, icon: ic.Upgradable, iconRole: style.OutdatedBadge}
	c.right, c.short, c.rightRole = versionCell(version, newVersion, true)
	return c
}

// tapCells is a row on the Taps list. A trusted or official tap shows the locked
// mark, an untrusted one the unlocked mark in the warning colour. When the trust
// state was not read (trustKnown false) it keeps the subtle mark and shows no
// trusted or untrusted word, only the name.
func tapCells(t brew.Tap, trustKnown bool, ic style.Icons) sidebarCells {
	c := sidebarCells{name: t.Name, icon: ic.Locked, iconRole: style.InstalledBadge, right: "trusted", rightRole: style.SubtleText}
	switch {
	case t.IsOfficial:
		c.right = "official"
	case !trustKnown:
		c.icon, c.iconRole, c.right = ic.OK, style.SubtleText, ""
	case !t.Trusted:
		c.icon, c.iconRole, c.right = ic.Unlocked, style.OutdatedBadge, "untrusted"
	}
	return c
}

// trustedCells is a trusted formula, cask or command on the Taps list: the
// trusted mark, then the name, then its kind flush right, as a Search row shows
// its type. Under its tap the name is the short one, after the tap's prefix.
func trustedCells(e brew.TrustEntry, under bool, ic style.Icons) sidebarCells {
	c := sidebarCells{name: e.Name, icon: ic.OK, iconRole: style.InstalledBadge, right: string(e.Type), rightRole: style.SubtleText}
	if under {
		c.indent = tapItemIndent
		c.name = strings.TrimPrefix(e.Name, e.Tap+"/")
	}
	return c
}

// searchCells is a Search row: the installed mark, or a blank cell as wide as
// the mark for a row that is not installed, so names line up; then the name;
// then the type, flush right. A row that brew gave no type says unknown.
func searchCells(r brew.SearchResult, ic style.Icons) sidebarCells {
	c := sidebarCells{name: r.Name, icon: strings.Repeat(" ", lipgloss.Width(ic.Installed)), iconRole: style.SubtleText}
	if r.Installed {
		c.icon, c.iconRole = ic.Installed, style.InstalledBadge
	}
	c.right, c.rightRole = "unknown", style.SubtleText
	switch {
	case r.IsFormula:
		c.right = "formula"
	case r.IsCask:
		c.right = "cask"
	}
	return c
}

func serviceCells(s brew.Service, ic style.Icons) sidebarCells {
	c := sidebarCells{name: s.Name, right: string(s.Status), rightRole: style.SubtleText}
	switch s.Status {
	case brew.ServiceStarted:
		c.icon, c.iconRole = ic.Running, style.InstalledBadge
	case brew.ServiceStopped:
		c.icon, c.iconRole = ic.Stopped, style.SubtleText
	case brew.ServiceError:
		c.icon, c.iconRole = ic.Error, style.ErrorBadge
	default:
		// brew's own word stays (scheduled, unknown, ...); none only when brew
		// gave no status.
		if s.Status == "" {
			c.right = string(brew.ServiceNone)
		}
	}
	return c
}
