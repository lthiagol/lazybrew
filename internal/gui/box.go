package gui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"lazybrew/internal/gui/style"
	"lazybrew/internal/gui/textutil"
)

// borderTitle is a box's title in two forms: full, with the panel's icon, and
// bare, without it. When a count needs the room, the title drops to bare first.
type borderTitle struct {
	full, bare string
}

// titled is a title with no icon to drop.
func titled(s string) borderTitle {
	return borderTitle{full: s, bare: s}
}

// borderLabel is a box's right-hand label, its forms already styled. A label
// with shorter forms yields to the title: the full form when it fits, else the
// short form, else the least one, else it is left out. A count is marked count:
// it is shown whole, and the title yields to it instead.
type borderLabel struct {
	full, short, least string
	count              bool
}

// panel draws one bordered box, w by h cells outer size, border included. The
// title sits inside the top border at the left, and the label at the right. A
// body line is cut to the inner width with an ellipsis, never wrapped; rows
// past the height are dropped. A focused panel has the accent border and
// title, an unfocused one the Border role and the subtext title.
func panel(title borderTitle, label borderLabel, body string, w, h int, focused bool) string {
	return panelFoot(title, label, body, "", w, h, focused)
}

// panelFoot is panel with a foot in the bottom border, at the right:
// ╰──── foot ─╯. foot is already styled. An empty foot, or one wider than the
// border leaves room for, draws the plain bottom border.
func panelFoot(title borderTitle, label borderLabel, body, foot string, w, h int, focused bool) string {
	if w < 2 || h < 2 {
		return fitBox("", max(0, w), max(0, h))
	}
	edge := lipgloss.NewStyle().Foreground(style.BorderColor)
	titleStyle := style.SubtleText
	if focused {
		edge = lipgloss.NewStyle().Foreground(style.FocusColor)
		titleStyle = style.PanelTitleActive
	}

	name, tail := borderHead(title, label, w)
	dashes := max(0, w-6-lipgloss.Width(name)-lipgloss.Width(tail))
	top := edge.Render("╭─") + titleStyle.Render(" "+name+" ") +
		edge.Render(strings.Repeat("─", dashes)) + tail + edge.Render("─╮")

	inner := w - 2
	lines := strings.Split(body, "\n")
	// The side edge is the same glyph on every row: it is drawn once (cr3 AC-06).
	side := edge.Render("│")
	rows := make([]string, 0, h)
	rows = append(rows, textutil.Fit(top, w))
	for i := 0; i < h-2; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		rows = append(rows, side+textutil.Fit(line, inner)+side)
	}
	bottom := edge.Render("╰" + strings.Repeat("─", inner) + "╯")
	if foot != "" && lipgloss.Width(foot) <= w-5 {
		bottom = edge.Render("╰"+strings.Repeat("─", w-5-lipgloss.Width(foot))) + " " + foot + " " + edge.Render("─╯")
	}
	rows = append(rows, bottom)
	return strings.Join(rows, "\n")
}

// borderHead picks the title and the label that share the top border of a
// w-cell box. The row reads ╭─ title ─── label ─╮, so the title and the label
// together take at most w-7 cells, and the dashes at least one.
//
// A count is never left out or cut: the title yields first its icon, then its
// name, which is cut with an ellipsis. Any other label keeps the title whole
// and shows the first of its full, short and least forms that fits, or nothing.
func borderHead(title borderTitle, label borderLabel, w int) (name, tail string) {
	if label.full == "" {
		return textutil.Clip(title.full, w-7), ""
	}
	if label.count {
		labelW := lipgloss.Width(label.full) + 2
		for _, n := range []string{title.full, title.bare} {
			if lipgloss.Width(n)+labelW <= w-7 {
				return n, " " + label.full + " "
			}
		}
		return textutil.Clip(title.bare, w-7-labelW), " " + label.full + " "
	}
	name = textutil.Clip(title.full, w-7)
	room := w - 9 - lipgloss.Width(name)
	switch {
	case lipgloss.Width(label.full) <= room:
		return name, " " + label.full + " "
	case label.short != "" && lipgloss.Width(label.short) <= room:
		return name, " " + label.short + " "
	case label.least != "" && lipgloss.Width(label.least) <= room:
		return name, " " + label.least + " "
	}
	return name, ""
}
