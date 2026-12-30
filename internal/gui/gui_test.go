package gui

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"lazybrew/internal/brew"
	"lazybrew/internal/brew/brewtest"
	"lazybrew/internal/config"
	"lazybrew/internal/gui/modal"
	"lazybrew/internal/gui/style"
)

func newTestModel() *Model {
	cfg := testConfig()
	client := brew.NewClient(brewtest.NewMockRunner())
	return New(client, cfg)
}

func updateModel(m *Model, msg tea.Msg) *Model {
	nm, _ := m.Update(msg)
	switch v := nm.(type) {
	case Model:
		return &v
	case *Model:
		return v
	}
	return m
}

func sendKey(m *Model, key string) *Model {
	return updateModel(m, tea.KeyPressMsg{Code: []rune(key)[0], Text: key})
}

func sendSpecial(m *Model, key rune) *Model {
	return updateModel(m, tea.KeyPressMsg{Code: key})
}

func TestNewModel(t *testing.T) {
	m := newTestModel()
	if m == nil {
		t.Fatal("New() returned nil")
	}
	if m.activePanel != PanelStatus {
		t.Errorf("activePanel = %v, want PanelStatus", m.activePanel)
	}
	if len(m.panels) != 7 {
		t.Errorf("panels count = %d, want 7", len(m.panels))
	}
	if m.panels[PanelStatus] == nil {
		t.Fatal("Status panel is nil")
	}
	if m.activePanel != PanelStatus {
		t.Error("Status panel should be active by default")
	}
}

func TestSpinnerDotsAndAccent(t *testing.T) {
	m := newTestModel()
	if len(m.spinner.Spinner.Frames) != len(spinner.Points.Frames) {
		t.Fatalf("spinner frames = %d, want Points (%d)", len(m.spinner.Spinner.Frames), len(spinner.Points.Frames))
	}
	for i, f := range spinner.Points.Frames {
		if m.spinner.Spinner.Frames[i] != f {
			t.Fatalf("frame[%d] = %q, want Points' %q", i, m.spinner.Spinner.Frames[i], f)
		}
	}
	if got := ansi.Strip(m.spinner.View()); got != "∙∙∙" {
		t.Errorf("a new spinner's first frame = %q, want %q", got, "∙∙∙")
	}
	if m.spinner.Style.GetForeground() != style.AccentColor {
		t.Errorf("spinner style fg = %v, want AccentColor %v", m.spinner.Style.GetForeground(), style.AccentColor)
	}
	view := m.spinner.View()
	if view == "" {
		t.Fatal("spinner.View() should be non-empty")
	}
}

func TestSpinnerLoadingLabelPreserved(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.panels[m.activePanel].loading = true
	content := m.renderContent(40, 10)
	if !strings.Contains(ansi.Strip(content), "Updating ∙∙∙") {
		t.Fatalf("expected Updating and the spinner, got %q", content)
	}
	spin := m.spinner.View()
	if spin == "" {
		t.Fatal("spinner glyph should be non-empty while loading")
	}
	if !strings.Contains(content, spin) {
		t.Fatalf("content should include spinner glyph, got %q", content)
	}

	// Search path: empty results + loading → "Searching" and the spinner
	m.activePanel = PanelSearch
	m.searchResults = nil
	m.searchInfo, m.searchInfoErr = nil, nil
	m.panels[PanelSearch].loading = true
	search := m.renderContent(40, 10)
	if !strings.Contains(ansi.Strip(search), "Searching ∙∙∙") {
		t.Fatalf("expected Searching and the spinner, got %q", search)
	}
	if !strings.Contains(search, spin) {
		t.Fatalf("search loading should include spinner glyph, got %q", search)
	}

	// Sidebar: spinner appended after title style (not re-wrapped in SubtleText)
	m.panels[PanelStatus].loading = true
	side := m.renderSidebar()
	if !strings.Contains(side, "Status") {
		t.Fatal("sidebar should still render panel titles while loading")
	}
	if !strings.Contains(side, spin) {
		t.Fatalf("sidebar loading title should include spinner glyph, got snippet %q", side[:min(len(side), 200)])
	}
	// Active panel loading: spinner must still appear after Surface0 pad.
	m.activePanel = PanelStatus
	side = m.renderSidebar()
	if !strings.Contains(side, spin) {
		t.Fatalf("active loading sidebar must keep spinner glyph after bg pad, got %q", side[:min(len(side), 200)])
	}
}

func TestNoSubtleTextWrapAroundSpinnerView(t *testing.T) {
	// Static guard for AC-01: spinner.View() must not be an argument to SubtleText.Render.
	// (Labels may still use SubtleText next to the spinner.)
	src, err := os.ReadFile("render.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), "SubtleText.Render(\"  \"+m.spinner.View())") ||
		strings.Contains(string(src), "SubtleText.Render(\"  \" + m.spinner.View())") ||
		strings.Contains(string(src), "SubtleText.Render(m.spinner.View()") {
		t.Fatal("render.go must not wrap spinner.View() in SubtleText.Render")
	}
}

func TestPanelNavigation(t *testing.T) {
	m := newTestModel()

	m = sendSpecial(m, tea.KeyTab)
	if m.activePanel != PanelFormulae {
		t.Errorf("after Tab: activePanel = %v, want PanelFormulae", m.activePanel)
	}

	m = updateModel(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.activePanel != PanelStatus {
		t.Errorf("after Shift+Tab: activePanel = %v, want PanelStatus", m.activePanel)
	}
}

func TestPanelJump(t *testing.T) {
	m := newTestModel()

	jumps := []struct {
		key  string
		want PanelID
	}{
		{"1", PanelStatus},
		{"2", PanelFormulae},
		{"3", PanelCasks},
		{"4", PanelOutdated},
		{"5", PanelTaps},
		{"6", PanelServices},
		{"7", PanelSearch},
	}
	for _, tc := range jumps {
		m = sendKey(m, tc.key)
		if m.activePanel != tc.want {
			t.Errorf("after %s: activePanel = %v, want %v", tc.key, m.activePanel, tc.want)
		}
	}
}

func TestTabSwitching(t *testing.T) {
	m := newTestModel()

	m = sendKey(m, "l")
	if m.activeTab != 1 {
		t.Errorf("after l: activeTab = %d, want 1", m.activeTab)
	}

	m = sendKey(m, "h")
	if m.activeTab != 0 {
		t.Errorf("after h: activeTab = %d, want 0", m.activeTab)
	}
}

func TestHelpToggle(t *testing.T) {
	m := newTestModel()

	m = sendKey(m, "?")
	if !m.showHelp {
		t.Error("showHelp should be true after ?")
	}

	m = sendKey(m, "?")
	if m.showHelp {
		t.Error("showHelp should be false after second ?")
	}
}

func TestHelpEscClose(t *testing.T) {
	m := newTestModel()

	m = sendKey(m, "?")
	if !m.showHelp {
		t.Fatal("help should be shown")
	}

	m = sendSpecial(m, tea.KeyEsc)
	if m.showHelp {
		t.Error("help should be closed after Esc")
	}
}

func TestQuitKey(t *testing.T) {
	m := newTestModel()

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd == nil {
		t.Fatal("q should return a quit command")
	}
	msg := cmd()
	if msg != tea.Quit() {
		t.Error("q should return tea.Quit")
	}
}

func TestRefreshKey(t *testing.T) {
	m := newTestModel()

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
	if cmd == nil {
		t.Fatal("R should return a refresh command")
	}
	// Under auto, R also runs brew update, so the refresh is in a batch.
	for _, msg := range drainCmds(cmd) {
		if _, ok := msg.(RefreshMsg); ok {
			return
		}
	}
	t.Error("R should return RefreshMsg")
}

func TestWindowSizeMsg(t *testing.T) {
	m := newTestModel()

	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if m.width != 120 {
		t.Errorf("width = %d, want 120", m.width)
	}
	if m.height != 40 {
		t.Errorf("height = %d, want 40", m.height)
	}
	if !m.ready {
		t.Error("model should be ready after WindowSizeMsg")
	}
}

func TestSmallTerminalWarning(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 79, Height: 24})
	if !m.terminalTooSmall {
		t.Error("79x24 should trigger terminalTooSmall")
	}

	m2 := newTestModel()
	m2 = updateModel(m2, tea.WindowSizeMsg{Width: 80, Height: 24})
	if m2.terminalTooSmall {
		t.Error("80x24 should NOT trigger terminalTooSmall")
	}

	m3 := newTestModel()
	m3 = updateModel(m3, tea.WindowSizeMsg{Width: 80, Height: 23})
	if !m3.terminalTooSmall {
		t.Error("80x23 should trigger terminalTooSmall")
	}
}

func TestDataLoadedMsg(t *testing.T) {
	m := newTestModel()

	msg := DataLoadedMsg{
		PanelID: PanelFormulae,
		Items:   []string{"item1", "item2"},
		Formulae: []brew.Formula{
			{Name: "test", Version: "1.0"},
		},
	}
	m = updateModel(m, msg)

	p := m.panels[PanelFormulae]
	if p.loading {
		t.Error("loading should be false after DataLoadedMsg")
	}
	if len(p.items) != 2 {
		t.Errorf("items count = %d, want 2", len(p.items))
	}
	if len(p.formulae) != 1 {
		t.Errorf("formulae count = %d, want 1", len(p.formulae))
	}
}

func TestSearchFlow(t *testing.T) {
	m := newTestModel()

	m = sendKey(m, "/")
	if m.activePanel != PanelSearch {
		t.Fatalf("expected PanelSearch after /, got %v", m.activePanel)
	}
	if !m.searchInput.Focused() {
		t.Fatal("search input should be focused after /")
	}
}

func TestSearchEnterShowsInfo(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelSearch)
	m.searchInput.SetValue("lolcat")
	m.searchInput.Blur()
	m.searchResults = []brew.SearchResult{
		{Name: "lolcat", IsFormula: true},
	}
	m.panels[PanelSearch].items = []string{"lolcat"}
	m.panels[PanelSearch].selected = 0

	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected command from Enter on search result")
	}
}

func TestSearchInstallKeybind(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelSearch)
	m.searchResults = []brew.SearchResult{
		{Name: "lolcat", IsFormula: true},
	}
	m.panels[PanelSearch].items = []string{"lolcat"}
	m.panels[PanelSearch].selected = 0

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if cmd == nil {
		t.Fatal("expected command from i on search result")
	}
}

func TestServiceKeybindings(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelServices)

	sendKey(m, "s")
	sendKey(m, "S")
	sendKey(m, "f")
}

func TestStatusKeybindings(t *testing.T) {
	m := newTestModel()

	sendKey(m, "c")
	sendKey(m, "d")
	sendKey(m, "A")
	sendKey(m, "B")
	sendKey(m, "v")
	sendKey(m, "m")
}

func TestPanelHints(t *testing.T) {
	for _, id := range []PanelID{
		PanelStatus, PanelFormulae, PanelCasks, PanelOutdated,
		PanelTaps, PanelServices, PanelSearch,
	} {
		hints := panelHints(id)
		if len(hints) == 0 {
			t.Errorf("panelHints(%v) returned empty hints", id)
		}
	}
}

func TestEmptyStateMessages(t *testing.T) {
	tests := []struct {
		panel PanelID
		want  string
	}{
		{PanelFormulae, "No formulae installed"},
		{PanelCasks, "No casks installed"},
		{PanelOutdated, "Everything up to date!"},
		{PanelTaps, "No custom taps"},
		{PanelServices, "No services configured"},
		{PanelSearch, "No results"},
		{PanelStatus, "No data"},
	}
	for _, tt := range tests {
		got := emptyMessage(tt.panel)
		if got != tt.want {
			t.Errorf("emptyMessage(%v) = %q, want %q", tt.panel, got, tt.want)
		}
	}
}

func TestDoMutationRejectedWhenRunning(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.panels[PanelFormulae].items = []string{"test  1.0  bottled"}
	m.panels[PanelFormulae].formulae = []brew.Formula{{Name: "test"}}
	m.panels[PanelFormulae].selected = 0

	_, cmd := m.doMutation(selTarget(t, m, mutInstall, "Install"))
	if cmd == nil {
		t.Fatal("expected cmd from first doMutation")
	}
	_ = cmd()

	// A second enqueue while a task runs is QUEUED, not refused: the
	// caller gets an honest toast and the op still runs later (r1
	// finding 6).
	nm, cmd2 := m.doMutation(selTarget(t, m, mutInstall, "Install"))
	if cmd2 == nil {
		t.Fatal("expected queued toast cmd from second doMutation")
	}
	updated := nm.(Model)
	if updated.newestToast() == nil {
		t.Fatal("expected 'queued' toast when a task is already running")
	}
}

func TestMutationTypeValues(t *testing.T) {
	if mutInstall == mutUninstall {
		t.Error("mutInstall and mutUninstall should have different values")
	}
	if mutFetch <= mutZap {
		t.Error("mutFetch should come after mutZap")
	}
}

func TestTabKey(t *testing.T) {
	key := tabKey(PanelFormulae, formulaDepsTab, "test")
	if key == "" {
		t.Error("tabKey should not be empty")
	}
	key2 := tabKey(PanelCasks, 2, "test")
	if key == key2 {
		t.Error("different panel/tab combos should produce different keys")
	}
	if tabKey(PanelFormulae, formulaDepsTab, "a") == tabKey(PanelFormulae, formulaDepsTab, "b") {
		t.Error("different item names should produce different keys")
	}
}

func TestToggleLeaves(t *testing.T) {
	m := newTestModel()
	p := m.panels[PanelFormulae]
	p.items = []string{"formula1  1.0  bottled", "formula2  2.0  bottled"}
	p.formulae = []brew.Formula{{Name: "formula1"}, {Name: "formula2"}}
	p.unfilteredItems = nil
	p.leavesActive = false

	msg := MutationResultMsg{
		Name:   "leaves",
		Leaves: []string{"formula1"},
	}
	m.activePanel = PanelFormulae
	m = updateModel(m, msg)
	p = m.panels[PanelFormulae]

	if !p.leavesActive {
		t.Error("leavesActive should be true after toggle")
	}
	if len(p.items) != 1 {
		t.Errorf("items should be filtered to 1, got %d", len(p.items))
	}

	m = updateModel(m, msg)
	p = m.panels[PanelFormulae]
	if p.leavesActive {
		t.Error("leavesActive should be false after second toggle")
	}
}

func TestConfirmUninstall(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{{Name: "ripgrep"}}
	p.selected = 0

	_, cmd := m.confirmUninstall(mutUninstall)
	if cmd == nil {
		t.Fatal("confirmUninstall should return a command")
	}
	msg := cmd()
	if _, ok := msg.(DepCheckMsg); !ok {
		t.Errorf("confirmUninstall should return DepCheckMsg, got %T", msg)
	}
}

func TestConfirmZap(t *testing.T) {
	m := newTestModel()
	p := m.panels[PanelCasks]
	p.items = []string{"google-chrome  132.0  auto-update"}
	p.casks = []brew.Cask{{Name: "google-chrome"}}
	p.selected = 0
	m.activePanel = PanelCasks

	nm, cmd := m.confirmUninstall(mutZap)
	if cmd != nil {
		t.Fatal("a cask's zap confirm should queue no dependency check")
	}
	if confirmOf(t, asModel(nm)).Pending() {
		t.Error("a cask's zap confirm should open ready, not pending")
	}
}

func TestBrewfileMenu(t *testing.T) {
	m := newTestModel()
	tm, _ := m.brewfileMenu()
	if tm.(Model).activeModal == nil {
		t.Fatal("activeModal should be set")
	}
}

func TestViewNoSmoke(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	view := m.View().Content
	if view == "" {
		t.Error("View should not return empty string")
	}
}

// TestViewDeclaresTerminalSetup pins the program's terminal setup, which
// lives in View() now that v1 program options are gone: alt screen and
// window title always, cell-motion mouse only when the GUI mouse option is on.
func TestViewDeclaresTerminalSetup(t *testing.T) {
	for _, mouse := range []bool{true, false} {
		m := newTestModel()
		m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
		m.cfg.GUI.Mouse = mouse
		v := m.View()
		if !v.AltScreen {
			t.Errorf("mouse=%v: AltScreen = false, want true", mouse)
		}
		if v.WindowTitle != "lazybrew" {
			t.Errorf("mouse=%v: WindowTitle = %q, want %q", mouse, v.WindowTitle, "lazybrew")
		}
		want := tea.MouseModeNone
		if mouse {
			want = tea.MouseModeCellMotion
		}
		if v.MouseMode != want {
			t.Errorf("mouse=%v: MouseMode = %v, want %v", mouse, v.MouseMode, want)
		}
	}
}

func TestConfirmRepair(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelTaps)
	p := m.panels[PanelTaps]
	p.items = []string{"nicknisi/tap"}
	p.taps = []brew.Tap{{Name: "nicknisi/tap"}}
	p.setTapRows()
	p.selected = 0

	tm, _ := m.confirmRepair()
	if tm.(Model).activeModal == nil {
		t.Fatal("activeModal should be set")
	}
}

func TestConfirmUntap(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelTaps)
	p := m.panels[PanelTaps]
	p.items = []string{"nicknisi/tap"}
	p.taps = []brew.Tap{{Name: "nicknisi/tap"}}
	p.setTapRows()
	p.selected = 0

	tm, _ := m.confirmUntap()
	if tm.(Model).activeModal == nil {
		t.Fatal("activeModal should be set")
	}
}

func TestConfirmUntapOfficial(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelTaps)
	p := m.panels[PanelTaps]
	p.items = []string{"homebrew/core"}
	p.taps = []brew.Tap{{Name: "homebrew/core"}}
	p.setTapRows()
	p.selected = 0

	tm, _ := m.confirmUntap()
	mm := tm.(Model)
	if mm.newestToast() == nil {
		t.Error("should show warning toast for official tap")
	}
}

func TestIsOfficialTap(t *testing.T) {
	if !isOfficialTap("homebrew/core") {
		t.Error("homebrew/core should be official")
	}
	if !isOfficialTap("homebrew/cask") {
		t.Error("homebrew/cask should be official")
	}
	if isOfficialTap("nicknisi/tap") {
		t.Error("nicknisi/tap should not be official")
	}
}

func TestPendingActionClear(t *testing.T) {
	m := newTestModel()
	result := &modal.ConfirmResult{Confirmed: false}
	m.pendingAction = "any"
	m.handleModalResult(result, nil)
	if m.pendingAction != "" {
		t.Error("pendingAction should be cleared on cancel")
	}
}

func TestNoCrashOnEmptyPanel(t *testing.T) {
	m := newTestModel()
	p := m.panels[PanelFormulae]
	p.items = nil
	p.selected = 0

	f := p.selectedFormula()
	if f != nil {
		t.Error("selectedFormula should be nil for empty items")
	}
	c := p.selectedCask()
	if c != nil {
		t.Error("selectedCask should be nil for empty items")
	}
}

func TestServiceCleanupFlow(t *testing.T) {
	m := newTestModel()
	tm, _ := m.serviceCleanup()
	mm := tm.(Model)
	if mm.activeModal == nil {
		t.Fatal("confirm modal should be set")
	}
	if mm.pendingAction != "services-cleanup" {
		t.Fatalf("expected pendingAction 'services-cleanup', got %q", mm.pendingAction)
	}
	// Confirming routes through the task manager (r1 finding 5): the
	// enqueued task must start via RunNext, not run inline in the
	// confirm callback. (Update clears the modal before dispatching the
	// result; mirror that here.)
	mm.activeModal = nil
	res, cmd := mm.handleModalResult(&modal.ConfirmResult{Confirmed: true}, nil)
	nm := res.(Model)
	if nm.activeModal != nil {
		t.Error("confirm modal should be cleared after confirmation")
	}
	if cmd == nil {
		t.Fatal("expected a RunNext cmd after confirmation")
	}
	if _, ok := cmd().(TaskStartedMsg); !ok {
		t.Fatal("expected TaskStartedMsg from the enqueued services cleanup task")
	}
	msg := nm.tasks.RunNext()()
	comp, ok := msg.(TaskCompletedMsg)
	if !ok {
		t.Fatalf("expected TaskCompletedMsg, got %T", msg)
	}
	if comp.ID != "services-cleanup" {
		t.Fatalf("expected task ID 'services-cleanup', got %q", comp.ID)
	}
}

func TestInitDispatchesFetch(t *testing.T) {
	m := newTestModel()
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init should return a fetch command")
	}
}

// TestPreviewKeysOpenTabThenConfirm: c and A open their tab and read it; the
// next press on that tab opens the confirm for the real run, and nothing runs.
func TestPreviewKeysOpenTabThenConfirm(t *testing.T) {
	cases := []struct {
		key     rune
		tab     int
		pending string
		title   string
	}{
		{'c', statusCleanupTab, "cleanup", "Cleanup"},
		{'A', statusUnusedTab, "autoremove", "Autoremove"},
	}
	for _, tc := range cases {
		m := newTestModel()
		m = updateModel(m, tea.KeyPressMsg{Code: tc.key, Text: string(tc.key)})
		if m.activeTab != tc.tab {
			t.Fatalf("%q should open tab %d, got tab %d", tc.key, tc.tab, m.activeTab)
		}
		if m.activeModal != nil {
			t.Fatalf("%q on another tab should not open a confirm", tc.key)
		}
		nm, cmd := m.Update(tea.KeyPressMsg{Code: tc.key, Text: string(tc.key)})
		m = modelOf(nm)
		if cmd != nil {
			t.Errorf("%q on its tab should open the confirm, not run a command", tc.key)
		}
		if m.pendingAction != tc.pending || m.activeModal == nil {
			t.Fatalf("%q on its tab: pendingAction %q, modal %v; want %q and a confirm",
				tc.key, m.pendingAction, m.activeModal, tc.pending)
		}
	}
}

func TestStartTrustMenu(t *testing.T) {
	m := newTestModel()
	m.switchPanel(PanelTaps)
	p := m.panels[PanelTaps]
	p.items = []string{"nicknisi/tap"}
	p.taps = []brew.Tap{{Name: "nicknisi/tap", FormulaNames: []string{"formula1"}, CaskNames: []string{"cask1"}}}
	p.setTapRows()
	p.selected = 0

	tm, _ := m.startTrustMenu()
	if tm.(*Model).activeModal == nil {
		t.Fatal("activeModal should be set")
	}
}

func TestFetchFlow(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{{Name: "ripgrep"}}
	p.selected = 0

	_, cmd := m.doMutation(selTarget(t, m, mutFetch, "Fetch"))
	if cmd != nil {
		t.Log("fetch mutation dispatched")
	}
}

func TestModelTaskStartedOpensModal(t *testing.T) {
	m := newTestModel()
	msg := TaskStartedMsg{ID: "t1", Title: "Test Task"}
	m = updateModel(m, msg)
	if m.opState == nil {
		t.Fatal("expected opState to be set")
	}
	if m.opState.Title != "Test Task" {
		t.Fatalf("expected Title 'Test Task', got %q", m.opState.Title)
	}
	if !m.opState.Running() {
		t.Fatal("expected opState to be running")
	}
}

func TestModelTaskOutputAppendsLine(t *testing.T) {
	m := newTestModel()
	m.opState = &Operation{Title: "Test", Status: opRunning, Lines: []string{}}

	msg := TaskOutputMsg{ID: "t1", Lines: []string{"hello"}}
	m = updateModel(m, msg)

	if len(m.opState.Lines) != 1 || m.opState.Lines[0] != "hello" {
		t.Fatalf("expected line 'hello', got %v", m.opState.Lines)
	}
}

func TestModelTaskCompletedToast(t *testing.T) {
	m := newTestModel()
	msg := TaskCompletedMsg{ID: "t1", Title: "Test", Err: nil}
	m = updateModel(m, msg)
	if m.newestToast() == nil {
		t.Fatal("expected toast for successful completion")
	}
}

func TestModelTaskCompletedErrorToast(t *testing.T) {
	m := newTestModel()
	err := brewtest.ErrTest
	msg := TaskCompletedMsg{ID: "t1", Title: "Test", Err: err}
	m = updateModel(m, msg)
	if m.newestToast() == nil {
		t.Fatal("expected toast for error completion")
	}
}

func TestOutdatedFetchSurfacesError(t *testing.T) {
	client := brew.NewClient(brewtest.NewMockRunner())
	cmd := fetchPanelData(client, PanelOutdated)
	if cmd == nil {
		t.Fatal("fetchPanelData returned nil cmd")
	}
	msg := cmd()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if dMsg.Err == nil {
		t.Log("Outdated fetch succeeded with mock")
	}
}

func TestOutdatedPanelTypedData(t *testing.T) {
	m := newTestModel()
	msg := DataLoadedMsg{
		PanelID: PanelOutdated,
		Items:   []string{"formula-a  2.0  outdated"},
		Formulae: []brew.Formula{
			{Name: "formula-a", Version: "1.0", NewVersion: "2.0"},
		},
	}
	m = updateModel(m, msg)

	p := m.panels[PanelOutdated]
	if p.loading {
		t.Error("loading should be false after DataLoadedMsg")
	}
	if len(p.formulae) != 1 {
		t.Errorf("formulae count = %d, want 1", len(p.formulae))
	}

	f := p.selectedFormula()
	if f == nil {
		t.Fatal("selectedFormula() returned nil")
	}
	if f.Name != "formula-a" {
		t.Errorf("formula name = %q, want %q", f.Name, "formula-a")
	}
	if f.NewVersion != "2.0" {
		t.Errorf("NewVersion = %q, want %q", f.NewVersion, "2.0")
	}
}

func TestOperationOutputRendersInline(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, TaskStartedMsg{ID: "t1", Title: "Install foo"})
	m = updateModel(m, TaskOutputMsg{ID: "t1", Lines: []string{"==> Downloading foo"}})
	m = updateModel(m, TaskOutputMsg{ID: "t1", Lines: []string{"==> Installing foo"}})

	content := m.renderContent(60, 20)
	if !strings.Contains(content, "Install foo") {
		t.Fatal("expected operation title in content")
	}
	if !strings.Contains(content, "Downloading foo") {
		t.Fatal("expected output line in content")
	}
	if !strings.Contains(content, "Installing foo") {
		t.Fatal("expected output line in content")
	}
}

func TestOperationCancelShowsCancelled(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, TaskStartedMsg{ID: "t1", Title: "Install foo"})
	m = updateModel(m, TaskCompletedMsg{ID: "t1", Title: "Install foo", Err: context.Canceled})

	if m.opState == nil {
		t.Fatal("expected opState to be set")
	}
	if m.opState.Status != opCancelled {
		t.Fatalf("expected opCancelled, got %v", m.opState.Status)
	}
	if m.newestToast() != nil {
		t.Fatal("expected no error toast on cancel")
	}

	content := m.renderContent(60, 20)
	if !strings.Contains(content, "Cancelled") {
		t.Fatal("expected Cancelled message, got:", content)
	}
}

func TestOperationCompletedNotCancelledOnRealError(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, TaskStartedMsg{ID: "t1", Title: "Install foo"})
	m = updateModel(m, TaskCompletedMsg{ID: "t1", Title: "Install foo", Err: brewtest.ErrTest})

	if m.opState == nil {
		t.Fatal("expected opState to be set")
	}
	if m.opState.Status != opError {
		t.Fatalf("expected opError, got %v", m.opState.Status)
	}
	if m.newestToast() == nil {
		t.Fatal("expected error toast for real error")
	}
	content := m.renderContent(60, 20)
	// v2-05 AC-05.1: a failed run reads ✗ Failed: <err> (was "Error: <err>").
	if !strings.Contains(content, "Failed: test error") {
		t.Fatal("expected Failed message, got:", content)
	}
}

func TestOperationSuccessDismissOnEsc(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, TaskStartedMsg{ID: "t1", Title: "Install foo"})
	m = updateModel(m, TaskCompletedMsg{ID: "t1", Title: "Install foo", Err: nil})

	if m.opState == nil || !m.opState.Done() {
		t.Fatal("expected completed opState")
	}

	m = sendSpecial(m, tea.KeyEsc)
	if m.opState != nil {
		t.Fatal("expected opState to be nil after Esc dismiss")
	}
}

func TestCommandLogShowsExecutedCommands(t *testing.T) {
	cl := NewCommandLog(20)
	cl.Append("install lolcat")
	cl.Append("list --formula")

	view := cl.View(40, 10)
	if !strings.Contains(view, "install lolcat") {
		t.Fatal("expected 'install lolcat' in command log view")
	}
	if !strings.Contains(view, "list --formula") {
		t.Fatal("expected 'list --formula' in command log view")
	}
	if !strings.Contains(view, "⟳") {
		t.Fatal("expected running indicator in command log view")
	}

	// Status updates are keyed by the id returned from Append (r1
	// finding 26), so the FIRST entry is updated even though the newest
	// entry has the same "running" state.
	cl.SetStatus(0, CommandSuccess)
	view = cl.View(40, 10)
	if !strings.Contains(view, "✔") || strings.Contains(view, "✓") {
		t.Fatal("expected the ✔ success indicator in command log view, and no ✓")
	}
}

// TestCommandLogConcurrentSameCommand locks r1 finding 26: two identical
// commands must not cross-link their status updates.
func TestCommandLogConcurrentSameCommand(t *testing.T) {
	cl := NewCommandLog(20)
	id1 := cl.Append("list")
	id2 := cl.Append("list")

	cl.SetStatus(id1, CommandError)
	entries := cl.Entries()
	if entries[0].Status != CommandError {
		t.Fatalf("expected first entry errored, got %v", entries[0].Status)
	}
	if entries[1].Status != CommandRunning {
		t.Fatalf("expected second entry still running, got %v", entries[1].Status)
	}

	cl.SetStatus(id2, CommandSuccess)
	entries = cl.Entries()
	if entries[1].Status != CommandSuccess {
		t.Fatalf("expected second entry success, got %v", entries[1].Status)
	}
}

func TestCommandLogRendersInMainPanel(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.commandLog.Append("test command")

	panel := m.renderMainPanelIn(m.screenLayout())
	if !strings.Contains(panel, "test command") {
		t.Fatal("expected command log entry in main panel render")
	}
	if !strings.Contains(panel, "brew") {
		t.Fatal("expected 'brew' prefix in command log render")
	}
	if !strings.Contains(panel, "Log") {
		t.Fatal("expected Log box title in main panel render")
	}
}

func TestLogCollapsedToggle(t *testing.T) {
	m := newTestModel()
	if m.logCollapsed {
		t.Fatal("logCollapsed default should be false")
	}
	m = sendKey(m, "C")
	if !m.logCollapsed {
		t.Fatal("Shift+C should set logCollapsed true")
	}
	m = sendKey(m, "C")
	if m.logCollapsed {
		t.Fatal("second Shift+C should set logCollapsed false")
	}
}

func TestLogCollapsedFreesMainHeight(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.commandLog.Append("visible-cmd")

	expanded := m.screenLayout()
	if expanded.logH < 3 {
		t.Fatalf("fixture height too small for expanded log (logH=%d)", expanded.logH)
	}
	if expanded.mainH+expanded.logH != expanded.bodyH {
		t.Fatalf("expanded main %d + log %d should fill body %d", expanded.mainH, expanded.logH, expanded.bodyH)
	}

	expandedView := m.renderMainPanelIn(m.screenLayout())
	if !strings.Contains(expandedView, "Log") {
		t.Fatal("expanded log should show Log title")
	}
	if !strings.Contains(expandedView, "visible-cmd") {
		t.Fatal("expanded log should show command entry")
	}

	m = sendKey(m, "C")
	if !m.logCollapsed {
		t.Fatal("expected collapsed")
	}
	collapsed := m.screenLayout()
	if collapsed.logH != 0 {
		t.Fatalf("collapsed logH = %d, want 0 (AC-05)", collapsed.logH)
	}
	if collapsed.mainH != collapsed.bodyH {
		t.Fatalf("collapsed mainH = %d, want full body %d (AC-05)", collapsed.mainH, collapsed.bodyH)
	}
	if collapsed.contentH <= expanded.contentH {
		t.Fatalf("collapsed content %d should exceed expanded content %d (gained log rows)", collapsed.contentH, expanded.contentH)
	}

	collapsedView := m.renderMainPanelIn(m.screenLayout())
	if strings.Contains(collapsedView, "visible-cmd") {
		t.Fatal("collapsed log should not render command entries")
	}
}

func TestLogBorderBusyVsIdle(t *testing.T) {
	style.ApplyTheme(style.DarkTheme())
	m := newTestModel()
	idle := m.renderCommandLogBox(40, 6)
	m.opState = &Operation{Title: "install foo", Status: opRunning}
	busy := m.renderCommandLogBox(40, 6)
	if idle == busy {
		t.Fatal("busy log border should differ from idle")
	}
	m = newTestModel()
	if m.logBusy() {
		t.Fatal("idle model should not be logBusy")
	}
	m.opState = &Operation{Title: "install foo", Status: opRunning}
	if !m.logBusy() {
		t.Fatal("opState != nil should make logBusy")
	}
}

func TestActiveSidebarTitleStyles(t *testing.T) {
	style.ApplyTheme(style.DarkTheme())
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	side := m.renderSidebar()
	// Active panel is Status (index 0); title text still present.
	if !strings.Contains(side, "Status") {
		t.Fatal("sidebar should contain Status title")
	}
	if !strings.Contains(side, "Formulae") {
		t.Fatal("sidebar should contain inactive Formulae title")
	}
	// The focused box's title is PanelTitleActive; an unfocused one is
	// SubtleText (box.go).
	activeFrag := style.PanelTitleActive.Render("1 Status")
	inactiveFrag := style.SubtleText.Render("2 Formulae")
	if activeFrag == inactiveFrag {
		t.Fatal("active and inactive title styles should render differently")
	}
	if !strings.Contains(side, "1 Status") && !strings.Contains(side, "Status") {
		t.Fatal("expected active status title in sidebar")
	}
}

// TestBottomBarHasLogHint: the bar lists the global keys, the log hint among
// them. At 120 columns the bar is whole and ends with "q quit"; at 80 the log
// hint is the first key to leave, and ? help stays.
func TestBottomBarHasLogHint(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 200, Height: 40})
	bar := m.renderBottomBar()
	if !strings.Contains(plainLine(bar), "C log") {
		t.Fatalf("bottom bar should include log hint at 200 columns, got:\n%s", bar)
	}
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	if plain := strings.TrimRight(plainLine(m.renderBottomBar()), " "); !strings.HasSuffix(plain, "C log · ? help · q quit") {
		t.Fatalf("bottom bar at 120 columns should end with the globals, got %q", plain)
	}
	m = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 40})
	if plain := plainLine(m.renderBottomBar()); strings.Contains(plain, "C log") || !strings.Contains(plain, "? help") {
		t.Fatalf("bottom bar at 80 columns should drop C log and keep ? help, got %q", plain)
	}
}

func TestBatchSelectionShowsIndicator(t *testing.T) {
	p := &panelData{
		id:       PanelOutdated,
		items:    []string{"a  1.0", "b  2.0", "c  3.0"},
		formulae: []brew.Formula{{Name: "a"}, {Name: "b"}, {Name: "c"}},
	}
	batch := map[batchKey]bool{{name: "a"}: true, {name: "c"}: true}

	// Check sidebar content shows batch indicator
	sidebar := p.renderSidebarContent(20, 5, batch, style.Icons{}, true)
	if !strings.Contains(sidebar, "●") {
		t.Fatal("expected batch indicator in sidebar for selected items")
	}

	// Item at cursor that's also selected shows combined indicator
	p.selected = 0
	sidebar = p.renderSidebarContent(20, 5, batch, style.Icons{}, true)
	if !strings.Contains(sidebar, "▸●") {
		t.Fatal("expected combined cursor+batch indicator, got:", sidebar)
	}
}

func TestSpaceTogglesOutdatedBatchSelection(t *testing.T) {
	m := newTestModel()
	m = sendKey(m, "4")
	p := m.panels[PanelOutdated]
	p.items = []string{"foo  1.0 → 2.0", "bar  3.0 → 4.0"}
	p.formulae = []brew.Formula{{Name: "foo"}, {Name: "bar"}}
	p.selected = 1
	m.batch.selected = make(map[batchKey]bool)

	m = sendKey(m, " ")
	if !m.batch.selected[batchKey{name: "bar"}] {
		t.Fatal("Space should select outdated item at cursor")
	}
	m = sendKey(m, " ")
	if m.batch.selected[batchKey{name: "bar"}] {
		t.Fatal("second Space should deselect outdated item at cursor")
	}
}

func TestSmallTerminalWarningInView(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 79, Height: 24})
	view := m.View().Content
	if !strings.Contains(view, "Terminal too small") {
		t.Fatalf("79x24 View should show warning, got:\n%s", view[:min(len(view), 300)])
	}
	m = updateModel(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	view = m.View().Content
	if strings.Contains(view, "Terminal too small") {
		t.Fatal("80x24 View should not show terminal-too-small warning")
	}
}

func TestDepsTabContentSavedOnSuccess(t *testing.T) {
	m := newTestModel()
	msg := TabContentMsg{
		PanelID:  PanelFormulae,
		TabIndex: formulaDepsTab,
		ItemName: "formula-a",
		Content:  "formula-a depends on: openssl",
	}
	m = updateModel(m, msg)

	key := tabKey(PanelFormulae, formulaDepsTab, "formula-a")
	if m.tabContent[key] != "formula-a depends on: openssl" {
		t.Fatalf("expected tab content, got %q", m.tabContent[key])
	}
}

func TestDepsTabErrorShowsErrorMessage(t *testing.T) {
	m := newTestModel()
	msg := TabContentMsg{
		PanelID:  PanelFormulae,
		TabIndex: formulaDepsTab,
		ItemName: "formula-a",
		Err:      errors.New("brew deps failed"),
	}
	m = updateModel(m, msg)

	key := tabKey(PanelFormulae, formulaDepsTab, "formula-a")
	if !strings.Contains(m.tabContent[key], "Error") {
		t.Fatalf("expected error message, got %q", m.tabContent[key])
	}
}

func TestDepsTabShowsNoDataOnEmptyResult(t *testing.T) {
	m := newTestModel()
	msg := TabContentMsg{
		PanelID:  PanelFormulae,
		TabIndex: formulaDepsTab,
		ItemName: "formula-a",
		Content:  "",
	}
	m = updateModel(m, msg)

	key := tabKey(PanelFormulae, formulaDepsTab, "formula-a")
	if m.tabContent[key] != "No data" {
		t.Fatalf("expected 'No data', got %q", m.tabContent[key])
	}
}

func TestDepsTabPopulatedAfterDataLoaded(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.activeTab = formulaDepsTab
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}},
	}
	p.selected = 0

	_, cmd := m.Update(landed(m, DataLoadedMsg{
		PanelID:  PanelFormulae,
		Items:    []string{"ripgrep  14.1.1  bottled"},
		Formulae: []brew.Formula{{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}}},
	}))

	if cmd == nil {
		// The Deps tab is drawn from the loaded formula, so it is ready at once.
		if content := ansi.Strip(m.renderContent(100, 20)); !strings.Contains(content, "pcre2") {
			t.Fatalf("expected Deps shown after DataLoadedMsg, got %q", content)
		}
		return
	}
	msg := cmd()
	tMsg, ok := msg.(TabContentMsg)
	if !ok {
		t.Fatalf("expected TabContentMsg from re-issued fetch, got %T", msg)
	}
	if tMsg.PanelID != PanelFormulae || tMsg.TabIndex != formulaDepsTab || tMsg.ItemName != "ripgrep" {
		t.Errorf("re-fetch meta = (%v, %d, %q), want (PanelFormulae, 2, ripgrep)",
			tMsg.PanelID, tMsg.TabIndex, tMsg.ItemName)
	}
}

// The Deps tab is drawn from the loaded formula at render time, so opening it
// shows the dependencies and schedules no fetch.
func TestDepsTabShowsWithoutFetch(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.activeTab = formulaDepsTab
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}}}
	p.selected = 0

	if cmd := m.loadTabContent(); cmd != nil {
		t.Fatal("the Deps tab scheduled a fetch, want none")
	}
	if content := ansi.Strip(m.renderContent(100, 20)); !strings.Contains(content, "pcre2") {
		t.Fatalf("the Deps tab does not show pcre2:\n%s", content)
	}
}

func TestUsesTabReissuesFetchOnDataLoaded(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.activeTab = formulaUsesTab
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1"},
	}
	p.selected = 0

	_, cmd := m.Update(landed(m, DataLoadedMsg{
		PanelID:  PanelFormulae,
		Items:    []string{"ripgrep  14.1.1  bottled"},
		Formulae: []brew.Formula{{Name: "ripgrep", Version: "14.1.1"}},
	}))

	if cmd == nil {
		t.Fatal("expected loadTabContent cmd re-issued for Used By after DataLoadedMsg: its content is not on the model")
	}
	msg := cmd()
	tMsg, ok := msg.(TabContentMsg)
	if !ok {
		t.Fatalf("expected TabContentMsg, got %T", msg)
	}
	if tMsg.TabIndex != formulaUsesTab {
		t.Errorf("expected Used By tab %d, got %d", formulaUsesTab, tMsg.TabIndex)
	}
}

// TestRefreshReadsActiveTabOnItsPanelsLanding: on R with the Formulae Uses tab
// open, brew uses runs when the Formulae read lands, before the doctor read,
// and once per refresh: the refresh's end skips the tab in flight (LB-45 D1).
func TestRefreshReadsActiveTabOnItsPanelsLanding(t *testing.T) {
	calls := 0
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "uses" {
			calls++
		}
		return []byte{}, nil
	}
	m := newTestModel()
	m.client = brew.NewClient(r)
	m.activePanel = PanelFormulae
	m.activeTab = formulaUsesTab
	m.cfg.GUI.AutoRefreshSeconds = 0
	for _, p := range m.panels {
		p.loading = false
	}
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{{Name: "ripgrep", Version: "14.1.1"}}
	p.loaded = true

	for round := 1; round <= 2; round++ {
		m = updateModel(m, RefreshMsg{})
		nm, cmd := m.Update(landed(m, DataLoadedMsg{
			PanelID:  PanelFormulae,
			Items:    []string{"ripgrep  14.1.1  bottled"},
			Formulae: []brew.Formula{{Name: "ripgrep", Version: "14.1.1"}},
			refresh:  true,
		}))
		m = modelOf(nm)
		var tabMsgs []tea.Msg
		for _, msg := range drainCmds(cmd) {
			if _, ok := msg.(TabContentMsg); ok {
				tabMsgs = append(tabMsgs, msg)
			}
		}
		if len(tabMsgs) != 1 || calls != round {
			t.Fatalf("round %d: the Formulae landing issued %d tab reads (brew uses calls %d), want one before doctor lands", round, len(tabMsgs), calls)
		}
		m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, refresh: true}))
		nm, cmd = m.Update(doctorLoadedMsg{gen: m.doctorGen, refresh: true})
		m = modelOf(nm)
		drainCmds(cmd)
		if m.refreshing != 0 {
			t.Fatalf("round %d: refreshing = %d after all reads landed, want 0", round, m.refreshing)
		}
		if calls != round {
			t.Fatalf("round %d: the refresh's end read the tab again (brew uses calls %d), want %d", round, calls, round)
		}
		for _, msg := range tabMsgs {
			m = updateModel(m, msg)
		}
	}
}

func TestDataLoadedForDifferentPanelDoesNotReissueActivePanelFetch(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelCasks
	m.activeTab = 0
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}},
	}
	p.selected = 0

	_, cmd := m.Update(landed(m, DataLoadedMsg{
		PanelID:  PanelFormulae,
		Items:    []string{"ripgrep  14.1.1  bottled"},
		Formulae: []brew.Formula{{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}}},
	}))

	if cmd != nil {
		t.Errorf("did not expect re-fetch cmd (active panel Casks != msg panel Formulae), got %T", cmd())
	}
}

func TestDataLoadedOnNonFetchTabDoesNotReissueFetch(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.activeTab = 0
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}},
	}
	p.selected = 0

	_, cmd := m.Update(landed(m, DataLoadedMsg{
		PanelID:  PanelFormulae,
		Items:    []string{"ripgrep  14.1.1  bottled"},
		Formulae: []brew.Formula{{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}}},
	}))

	if cmd != nil {
		t.Errorf("did not expect re-fetch cmd on Info tab (tab 0 is not a fetch tab), got %T", cmd())
	}
}

func TestFetchTabContentCmdTimesOut(t *testing.T) {
	origTimeout := fetchTabContentTimeout
	fetchTabContentTimeout = 50 * time.Millisecond
	defer func() { fetchTabContentTimeout = origTimeout }()

	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	client := brew.NewClient(r)

	cmd := fetchTabContentCmd(context.Background(), client, PanelFormulae, formulaUsesTab, "ripgrep", style.Icons{})
	if cmd == nil {
		t.Fatal("fetchTabContentCmd returned nil cmd")
	}

	done := make(chan tea.Msg, 1)
	go func() {
		done <- cmd()
	}()
	select {
	case msg := <-done:
		tMsg, ok := msg.(TabContentMsg)
		if !ok {
			t.Fatalf("expected TabContentMsg, got %T", msg)
		}
		if tMsg.Err == nil {
			t.Fatal("expected timeout error from fetchTabContentCmd")
		}
		// Deadline overruns surface as *brew.TimeoutError like every
		// other bounded read (r1 finding 17), not as a raw
		// context.DeadlineExceeded / "signal: killed".
		var timeoutErr *brew.TimeoutError
		if !errors.As(tMsg.Err, &timeoutErr) {
			t.Fatalf("expected *brew.TimeoutError, got %v", tMsg.Err)
		}
		if timeoutErr.Command != "uses" {
			t.Errorf("expected command 'uses' in timeout error, got %q", timeoutErr.Command)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fetchTabContentCmd hung past fetchTabContentTimeout (infinite-Loading reproducer)")
	}
}

func TestDepsRendersDependenciesWithoutFetch(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.activeTab = formulaDepsTab
	p := m.panels[PanelFormulae]
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1",
			Dependencies: []string{"pcre2", "rust"},
			BuildDeps:    []string{"cmake"}},
	}
	p.selected = 0

	cmd := m.loadTabContent()
	if cmd != nil {
		t.Fatal("expected nil cmd: the Dependencies are already on the model, so no fetch")
	}

	content := ansi.Strip(m.renderContent(100, 20))
	for _, want := range []string{"pcre2", "rust", "cmake"} {
		if !strings.Contains(content, want) {
			t.Errorf("deps content missing %q, got %q", want, content)
		}
	}
}

func TestDepsNoDependenciesShowsEmptyState(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.activeTab = formulaDepsTab
	p := m.panels[PanelFormulae]
	p.items = []string{"zlib  1.3.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "zlib", Version: "1.3.1"},
	}
	p.selected = 0

	cmd := m.loadTabContent()
	if cmd != nil {
		t.Fatal("expected nil cmd: a formula with no dependencies needs no shell call")
	}

	content := ansi.Strip(m.renderContent(100, 20))
	if !strings.Contains(strings.ToLower(content), "no dependencies") {
		t.Errorf("expected explicit empty-state text, got %q", content)
	}
}

func TestDepsSelectionChangeUpdatesContent(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.activePanel = PanelFormulae
	m.activeTab = formulaDepsTab
	m.tabs = panelTabs[PanelFormulae]
	p := m.panels[PanelFormulae]
	p.loading = false
	p.items = []string{
		"ripgrep  14.1.1  bottled",
		"zlib  1.3.1  bottled",
	}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}},
		{Name: "zlib", Version: "1.3.1", Dependencies: []string{"none-dep-marker"}},
	}
	p.selected = 0

	if cmd := m.loadTabContent(); cmd != nil {
		t.Fatal("expected nil cmd for ripgrep: its deps are already on the model")
	}
	if c := ansi.Strip(m.renderContent(100, 20)); !strings.Contains(c, "pcre2") {
		t.Fatalf("expected ripgrep deps pcre2, got %q", c)
	}

	m = sendKey(m, "j")
	if p.selected != 1 {
		t.Fatalf("expected selected=1 after j, got %d", p.selected)
	}
	contentB := ansi.Strip(m.renderContent(100, 20))
	if !strings.Contains(contentB, "none-dep-marker") {
		t.Fatalf("expected zlib deps after j, got %q", contentB)
	}
	if strings.Contains(contentB, "pcre2") {
		t.Errorf("zlib deps content should not contain ripgrep dep pcre2, got %q", contentB)
	}

	view := m.View().Content
	if !strings.Contains(view, "none-dep-marker") {
		t.Errorf("View after j should show zlib deps, got snippet:\n%s", view[:min(len(view), 400)])
	}
	if strings.Contains(ansi.Strip(view), "Loading ∙") {
		t.Error("View after selection change must not show Loading")
	}
}

func TestDepsTabViewLeavesLoadingWithoutFetch(t *testing.T) {
	m := newTestModel()
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m.activePanel = PanelFormulae
	m.activeTab = formulaDepsTab
	m.tabs = panelTabs[PanelFormulae]
	p := m.panels[PanelFormulae]
	p.loading = false
	p.items = []string{"ripgrep  14.1.1  bottled"}
	p.formulae = []brew.Formula{
		{Name: "ripgrep", Version: "14.1.1", Dependencies: []string{"pcre2"}},
	}
	p.selected = 0

	if cmd := m.loadTabContent(); cmd != nil {
		t.Fatal("expected nil cmd: the deps are already on the model")
	}
	view := m.View().Content
	if !strings.Contains(view, "pcre2") {
		t.Fatalf("View should contain deps content pcre2, got:\n%s", view[:min(len(view), 500)])
	}
	if strings.Contains(ansi.Strip(view), "Loading ∙") {
		t.Error("View must leave Loading state after the deps populate")
	}
}

// TestDepsTabLoads is the AC-03 gui-flow regression: Formulae → Deps for a
// fixture formula must leave Loading and show deps content (no sleep/teatest).
func TestDepsTabLoads(t *testing.T) {
	const ripgrepJSON = `{"formulae":[{` +
		`"name":"ripgrep","full_name":"ripgrep","tap":"homebrew/core",` +
		`"versions":{"stable":"14.1.1"},"desc":"","homepage":"","license":"",` +
		`"installed":[{"version":"14.1.1","installed_on_request":true,` +
		`"installed_as_dependency":false,"time":1700000000,` +
		`"runtime_dependencies":["pcre2"]}],` +
		`"dependencies":[{"name":"pcre2"}],"build_dependencies":[],` +
		`"caveats":"","keg_only":false,` +
		`"bottle":{"stable":{"files":{"arm64_sonoma":{"url":"x"}}}},` +
		`"pinned":false,"binaries":["rg"]}]}`

	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 3 && args[0] == "info" && args[1] == "--json=v2" && args[2] == "--installed" {
			return []byte(ripgrepJSON), nil
		}
		if len(args) >= 1 && args[0] == "deps" {
			return []byte("pcre2\n"), nil
		}
		return []byte(`{"formulae":[],"casks":[],"taps":[],"services":[]}`), nil
	}
	m := New(brew.NewClient(r), testConfig())
	m = updateModel(m, tea.WindowSizeMsg{Width: 120, Height: 40})

	formulae, err := m.client.Formulae.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	items := make([]string, len(formulae))
	for i, f := range formulae {
		items[i] = f.Name + "  " + f.Version
	}
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, Items: items, Formulae: formulae}))
	m = sendKey(m, "2")
	m = sendKey(m, "l")

	if m.activePanel != PanelFormulae || m.activeTab != formulaDepsTab {
		t.Fatalf("expected Formulae/Deps, got panel=%v tab=%d", m.activePanel, m.activeTab)
	}
	view := m.View().Content
	if !strings.Contains(view, "pcre2") {
		t.Fatalf("Deps body missing pcre2:\n%s", view[:min(len(view), 600)])
	}
	if strings.Contains(ansi.Strip(view), "Loading ∙") {
		t.Fatal("Deps tab stuck on Loading")
	}
	if !strings.Contains(view, "Deps") {
		t.Fatal("expected Deps tab label in view")
	}
}

func TestRefreshSetsPanelsLoading(t *testing.T) {
	// M12 tiered refresh: with all panels unloaded (newly-initialized
	// model), Refresh only fires Status + active-panel cmds. The
	// unloaded data panels stay at loading=false (lazy policy).
	m := newTestModel()
	for _, p := range m.panels {
		p.loading = false
	}
	// Pre-populate Status (active) and one other panel so the test
	// exercises the "loaded → refresh" branch.
	m.panels[PanelFormulae].items = []string{"ripgrep  1.0"}
	m.panels[PanelFormulae].loaded = true
	m.panels[PanelFormulae].loading = false
	m = updateModel(m, RefreshMsg{})

	if !m.panels[PanelStatus].loading {
		t.Errorf("Status should be loading (always refreshed, M12)")
	}
	if !m.panels[PanelFormulae].loading {
		t.Errorf("loaded Formulae should be loading after refresh")
	}
	for _, p := range m.panels {
		switch p.id {
		case PanelSearch:
			if p.loading {
				t.Errorf("PanelSearch should not be loading")
			}
		case PanelStatus, PanelFormulae:
			// expected loading
		default:
			if p.loading {
				t.Errorf("unloaded panel %v should NOT be loading (M12 tiered refresh)", p.id)
			}
		}
	}
}

// TestRefreshTieredRespectsLoadedSet locks M12 AC-04: R fires active +
// Status, plus any panel the user has already loaded. Unloaded panels
// stay unloaded.
func TestRefreshTieredRespectsLoadedSet(t *testing.T) {
	m := newTestModel()
	// Pre-load: Formulae + Casks + Taps. Outdated, Services stay unloaded.
	for id, name := range map[PanelID]string{PanelFormulae: "f1", PanelCasks: "c1", PanelTaps: "t1"} {
		m.panels[id].items = []string{name}
		m.panels[id].loaded = true
	}
	m.activePanel = PanelFormulae
	for _, p := range m.panels {
		p.loading = false
	}

	m = updateModel(m, RefreshMsg{})

	// Status + doctor + Formulae (active) + Casks + Taps = 5. Outdated/Services unloaded.
	wantCmds := 5
	if m.refreshing != wantCmds {
		t.Errorf("refreshing = %d, want %d (Status + doctor + Formulae + Casks + Taps)", m.refreshing, wantCmds)
	}
	if m.panels[PanelOutdated].loading {
		t.Error("unloaded PanelOutdated should NOT enter loading on refresh")
	}
	if m.panels[PanelServices].loading {
		t.Error("unloaded PanelServices should NOT enter loading on refresh")
	}
}

func TestRefreshLoadsOutdatedWhenActive(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelOutdated
	m.panels[PanelOutdated].loading = false
	for _, p := range m.panels {
		p.loading = false
	}

	m = updateModel(m, RefreshMsg{})

	if !m.panels[PanelOutdated].loading {
		t.Error("PanelOutdated should load on Refresh when active (AC-04)")
	}
	// Status + doctor + active = 3 cmds; unloaded panels stay skipped.
	if m.refreshing != 3 {
		t.Errorf("refreshing = %d, want 3 (Status + doctor + active)", m.refreshing)
	}
}

func TestRefreshToastWhenOutdatedInactive(t *testing.T) {
	// M12: active=Status → only fetchStatusData (no empty fetchPanelData stub).
	m := newTestModel()
	m.activePanel = PanelStatus
	m.cfg.GUI.AutoRefreshSeconds = 0
	for _, p := range m.panels {
		p.loading = false
	}

	m = updateModel(m, RefreshMsg{})
	if m.refreshing != 2 {
		t.Fatalf("refreshing = %d, want 2 (Status and its doctor read when active=Status)", m.refreshing)
	}

	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, refresh: true}))
	if m.refreshing != 1 {
		t.Errorf("after the Status landing, refreshing = %d, want 1 (doctor out)", m.refreshing)
	}
	if lastToast(m) == "Data refreshed" {
		t.Error("\"Data refreshed\" toasted before the doctor read landed")
	}
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, refresh: true})
	if m.refreshing != 0 {
		t.Errorf("after the doctor landing, refreshing = %d, want 0", m.refreshing)
	}
	if m.newestToast() == nil {
		t.Fatal("expected 'Data refreshed' toast after last panel load")
	}
}

// TestOverlappingRefreshesToastOnceAllLanded: a refresh that starts while an
// earlier one still has reads out adds its reads to the count. The earlier
// refresh's landing must not end the count early and toast "Data refreshed"
// while the later refresh's read is still pending.
func TestOverlappingRefreshesToastOnceAllLanded(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelStatus
	m.cfg.GUI.AutoRefreshSeconds = 0
	for _, p := range m.panels {
		p.loading = false
	}

	m = updateModel(m, RefreshMsg{})
	m = updateModel(m, RefreshMsg{})
	if m.refreshing != 4 {
		t.Fatalf("refreshing = %d after two refreshes, want 4 (Status and doctor reads each)", m.refreshing)
	}

	// The first refresh's doctor read is stale by now: it still counts down.
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, refresh: true}))
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen - 1, refresh: true})
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, refresh: true}))
	if m.refreshing != 1 {
		t.Errorf("refreshing = %d with one read still out, want 1", m.refreshing)
	}
	if got := lastToast(m); got == "Data refreshed" {
		t.Error("\"Data refreshed\" toasted while a read of the second refresh is still pending")
	}

	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, refresh: true})
	if m.refreshing != 0 {
		t.Errorf("refreshing = %d after all reads landed, want 0", m.refreshing)
	}
	if got := lastToast(m); got != "Data refreshed" {
		t.Errorf("last toast = %q after both reads landed, want \"Data refreshed\"", got)
	}
}

// TestRefreshEndsOnlyOnItsOwnReads: a read that is not the refresh's own (a lazy
// load, a services reload) landing mid-refresh must not end it: no "Data
// refreshed" toast, and the header keeps "Refreshing". The refresh's own
// landings end it, and a failed one counts too (LB-36).
func TestRefreshEndsOnlyOnItsOwnReads(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.cfg.GUI.AutoRefreshSeconds = 0
	for _, p := range m.panels {
		p.loading = false
	}

	m = updateModel(m, RefreshMsg{})
	if m.refreshing != 3 {
		t.Fatalf("refreshing = %d, want 3 (Status + doctor + active Formulae)", m.refreshing)
	}

	// Untagged landings: a lazy load and a services reload, as the app issues
	// them outside a refresh.
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Items: []string{}}))
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelServices, Items: []string{}}))
	if m.refreshing != 3 {
		t.Errorf("refreshing = %d after non-refresh landings, want 3", m.refreshing)
	}
	if got := lastToast(m); got == "Data refreshed" {
		t.Error("\"Data refreshed\" toasted by a read the refresh did not start")
	}
	if !strings.Contains(ansi.Strip(m.headerOperation()), "Refreshing ∙") {
		t.Errorf("header = %q while the refresh's reads are pending, want \"Refreshing ∙\"", ansi.Strip(m.headerOperation()))
	}

	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelStatus, refresh: true}))
	m = updateModel(m, doctorLoadedMsg{gen: m.doctorGen, refresh: true})
	if m.refreshing != 1 {
		t.Errorf("refreshing = %d after two refresh reads landed, want 1", m.refreshing)
	}
	if got := lastToast(m); got == "Data refreshed" {
		t.Error("\"Data refreshed\" toasted while the second refresh read is pending")
	}

	// A refresh read that fails still counts as landed.
	m = updateModel(m, landed(m, DataLoadedMsg{PanelID: PanelFormulae, refresh: true, Err: errors.New("brew failed")}))
	if m.refreshing != 0 {
		t.Errorf("refreshing = %d after both refresh reads landed, want 0", m.refreshing)
	}
	if got := lastToast(m); got != "Data refreshed" {
		t.Errorf("last toast = %q after both refresh reads landed, want \"Data refreshed\"", got)
	}
	if strings.Contains(m.headerOperation(), "refreshing") {
		t.Errorf("header = %q after the refresh ended, still says refreshing", m.headerOperation())
	}
}

// TestRefreshReadsCarryTheRefreshTag: the reads a RefreshMsg starts land tagged,
// so each one counts down the refresh (LB-36). Counted against m.refreshing.
func TestRefreshReadsCarryTheRefreshTag(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.cfg.GUI.AutoRefreshSeconds = 0
	for _, p := range m.panels {
		p.loading = false
	}

	nm, cmd := m.Update(RefreshMsg{})
	refreshing := nm.(Model).refreshing
	landed := 0
	for _, msg := range drainCmds(cmd) {
		switch data := msg.(type) {
		case DataLoadedMsg:
			landed++
			if !data.refresh {
				t.Errorf("refresh read for panel %v landed untagged", data.PanelID)
			}
		case doctorLoadedMsg:
			landed++
			if !data.refresh {
				t.Error("the refresh's doctor read landed untagged")
			}
		}
	}
	if landed != refreshing || landed != 3 {
		t.Errorf("%d refresh reads landed, refreshing = %d, want both 3", landed, refreshing)
	}
}

func TestRefreshDoesNotEnqueueEmptyStatusStub(t *testing.T) {
	// F-03: when active is Status, must not also enqueue fetchPanelData(Status)
	// which returns Items:[] and can wipe the dashboard.
	m := newTestModel()
	m.activePanel = PanelStatus
	m.cfg.GUI.AutoRefreshSeconds = 0
	m = updateModel(m, RefreshMsg{})
	if m.refreshing != 2 {
		t.Fatalf("want 2 cmds (fetchStatusData and fetchDoctor only), got refreshing=%d", m.refreshing)
	}
}

func TestRefreshForcesCacheBypass(t *testing.T) {
	// AC-04: R must re-shell even when per-class TTL has not expired.
	var formulaeCalls int32
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 2 && args[0] == "info" && args[1] == "--json=v2" {
			atomic.AddInt32(&formulaeCalls, 1)
			return []byte(`{"formulae":[],"casks":[]}`), nil
		}
		if len(args) >= 1 && args[0] == "services" {
			return []byte(`[]`), nil
		}
		if len(args) >= 1 && args[0] == "tap-info" {
			return []byte(`{"taps":[]}`), nil
		}
		if len(args) >= 1 && args[0] == "tap" {
			return []byte(""), nil
		}
		if len(args) >= 1 && args[0] == "doctor" {
			return []byte("Your system is ready to brew."), nil
		}
		if len(args) >= 1 && args[0] == "config" {
			return []byte(""), nil
		}
		return []byte(`{"formulae":[],"casks":[]}`), nil
	}
	client := brew.NewClient(r)
	client.SetCacheTTLs(brew.CacheTTLs{Formulae: time.Hour})
	m := New(client, testConfig())
	m.activePanel = PanelFormulae
	m.panels[PanelFormulae].items = []string{"seed"}
	m.cfg.GUI.AutoRefreshSeconds = 0

	// Prime formulae cache.
	_, _ = client.Formulae.List(context.Background())
	if atomic.LoadInt32(&formulaeCalls) != 1 {
		t.Fatalf("setup: want 1 formulae call, got %d", formulaeCalls)
	}
	atomic.StoreInt32(&formulaeCalls, 0)

	// Without invalidate, List would cache-hit. Refresh must force a shell.
	_, cmd := m.Update(RefreshMsg{})
	if cmd == nil {
		t.Fatal("RefreshMsg returned nil cmd batch")
	}
	// Refresh already invalidated — next List must shell.
	_, _ = client.Formulae.List(context.Background())
	if atomic.LoadInt32(&formulaeCalls) < 1 {
		t.Errorf("R must invalidate formulae cache so next List shells; calls=%d", formulaeCalls)
	}
}

func TestAutoRefreshTickUsesLiveLastKeyAt(t *testing.T) {
	// F-02: tick msg must be evaluated in Update against current lastKeyAt.
	m := newTestModel()
	m.cfg.GUI.AutoRefreshSeconds = 60
	m.cfg.GUI.AutoRefreshPause = 500 * time.Millisecond
	m.lastKeyAt = time.Now()

	// Deliver tick as if it fired while still inside the pause window.
	nm, cmd := m.Update(autoRefreshTickMsg{at: time.Now()})
	if cmd == nil {
		t.Fatal("expected follow-up cmd from autoRefreshTickMsg")
	}
	if !hasMsg[autoRefreshPausedMsg](finishedMsgs(cmd)) {
		t.Fatalf("expected autoRefreshPausedMsg when lastKeyAt is recent, got %v", finishedMsgs(cmd))
	}
	if updated, ok := nm.(Model); ok {
		if !updated.autoRefreshPaused {
			t.Error("autoRefreshPaused should be true after pause decision")
		}
	}

	// Past the pause window → RefreshMsg.
	m2 := newTestModel()
	m2.cfg.GUI.AutoRefreshSeconds = 60
	m2.cfg.GUI.AutoRefreshPause = 50 * time.Millisecond
	m2.lastKeyAt = time.Now().Add(-200 * time.Millisecond)
	_, cmd2 := m2.Update(autoRefreshTickMsg{at: time.Now()})
	if !hasMsg[RefreshMsg](finishedMsgs(cmd2)) {
		t.Fatalf("expected RefreshMsg after pause elapsed, got %v", finishedMsgs(cmd2))
	}
}

func TestInitDoesNotFetchOutdated(t *testing.T) {
	// M9 AC-02: Init must NOT shell-call `brew outdated` (lazy policy).
	// We assert on the Init cmd batch: no fetchPanelData(PanelOutdated)
	// fires because Init() does not include it.
	var calls int32
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "outdated" {
			atomic.AddInt32(&calls, 1)
		}
		return []byte(`{"formulae":[],"casks":[]}`), nil
	}
	cfg := testConfig()
	cfg.Brew.UpdateOnStart = config.UpdateNever
	m := New(brew.NewClient(r), cfg)

	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init returned nil cmd")
	}

	// Process all messages from the Init batch.
	pending := []tea.Cmd{cmd}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if next == nil {
			continue
		}
		got := next()
		if got == nil {
			continue
		}
		// Process msg and collect follow-up cmds via Update.
		nm, followUp := m.Update(got)
		if newM, ok := nm.(*Model); ok {
			m = newM
		}
		if followUp != nil {
			pending = append(pending, followUp)
		}
	}

	if got := atomic.LoadInt32(&calls); got != 0 {
		t.Errorf("Init should not invoke `brew outdated` (lazy policy), got %d shell calls", got)
	}
	if m.panels[PanelOutdated].loading {
		t.Error("PanelOutdated should not enter loading state from Init (M9 lazy)")
	}
}

func TestSwitchToOutdatedLazyFetchesOnFirstVisit(t *testing.T) {
	// M9 AC-02: first switchPanel(Outdated) triggers the fetch.
	m := newTestModel()
	m.activePanel = PanelStatus
	m.panels[PanelOutdated].items = nil
	m.panels[PanelOutdated].loading = false
	m.panels[PanelOutdated].err = nil

	cmd := m.switchPanel(PanelOutdated)
	if cmd == nil {
		t.Fatal("expected switchPanel(Outdated) to return a fetch cmd on first visit")
	}
	if !m.panels[PanelOutdated].loading {
		t.Error("expected PanelOutdated.loading=true after switchPanel(Outdated)")
	}
	if m.activePanel != PanelOutdated {
		t.Errorf("activePanel = %d, want PanelOutdated", m.activePanel)
	}

	// Second visit (panel already has items) should NOT re-issue fetch.
	m.panels[PanelOutdated].items = []string{"ripgrep  1.0 -> 2.0"}
	m.panels[PanelOutdated].loading = false
	cmd2 := m.switchPanel(PanelOutdated)
	if cmd2 != nil {
		t.Error("expected nil cmd on second switchPanel(Outdated) (items present)")
	}
}

func TestSwitchToOutdatedRetriesAfterError(t *testing.T) {
	// After a failed fetch, switching to Outdated again must retry
	// rather than leave the user on a stale error.
	m := newTestModel()
	m.activePanel = PanelStatus
	m.panels[PanelOutdated].items = nil
	m.panels[PanelOutdated].loading = false
	m.panels[PanelOutdated].err = brewtest.ErrTest

	cmd := m.switchPanel(PanelOutdated)
	if cmd == nil {
		t.Fatal("expected switchPanel(Outdated) to retry fetch after error")
	}
	if !m.panels[PanelOutdated].loading {
		t.Error("expected PanelOutdated.loading=true after error retry")
	}
	if m.panels[PanelOutdated].err != nil {
		t.Errorf("expected stale err cleared on retry, got %v", m.panels[PanelOutdated].err)
	}
}

func TestStatusDashboardDoesNotShellCallOutdated(t *testing.T) {
	// M9 AC-02 + design decision: fetchStatusData must not shell-call
	// `brew outdated`. It reads from cache only and reports the count as
	// not loaded when the cache has no outdated entries.
	var outdatedCalls int32
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		switch {
		case len(args) >= 1 && args[0] == "outdated":
			atomic.AddInt32(&outdatedCalls, 1)
			return []byte(`{"formulae":[]}`), nil
		case len(args) >= 1 && args[0] == "services":
			return []byte(`[]`), nil
		case len(args) >= 2 && args[0] == "info":
			return []byte(`{"formulae":[],"casks":[]}`), nil
		case len(args) >= 1 && args[0] == "tap-info":
			return []byte(`{"taps":[]}`), nil
		case len(args) >= 1 && args[0] == "doctor":
			return []byte(""), nil
		case len(args) >= 1 && args[0] == "config":
			return []byte(""), nil
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)

	cmd := fetchStatusData(client, false)
	msg := cmd()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if atomic.LoadInt32(&outdatedCalls) != 0 {
		t.Errorf("fetchStatusData must not invoke `brew outdated`, got %d calls", outdatedCalls)
	}
	// The count was never loaded, so the dashboard must say so instead of
	// claiming "0 packages" — that number would mean "nothing outdated"
	// only if brew outdated had actually been checked.
	joined := dashboardCards(dMsg)
	if !strings.Contains(joined, "Outdated:  not loaded — press R") {
		t.Errorf("empty cache should report the count as not loaded, got:\n%s", joined)
	}
	if strings.Contains(joined, "0 packages") {
		t.Errorf("empty cache must not claim a package count, got:\n%s", joined)
	}
}

func TestStatusDashboardReportsCachedOutdatedCount(t *testing.T) {
	// When the cache has outdated entries (e.g. user previously visited
	// Outdated panel), Status should reflect them without re-shelling.
	var outdatedCalls int32
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		switch {
		case len(args) >= 1 && args[0] == "outdated":
			atomic.AddInt32(&outdatedCalls, 1)
			return []byte(`{"formulae":[{"name":"ripgrep","installed_versions":["14.1.0"],"current_version":"14.1.1","pinned":false}]}`), nil
		case len(args) >= 1 && args[0] == "services":
			return []byte(`[]`), nil
		case len(args) >= 2 && args[0] == "info":
			return []byte(`{"formulae":[],"casks":[]}`), nil
		case len(args) >= 1 && args[0] == "tap-info":
			return []byte(`{"taps":[]}`), nil
		case len(args) >= 1 && args[0] == "doctor":
			return []byte(""), nil
		case len(args) >= 1 && args[0] == "config":
			return []byte(""), nil
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)

	// First, populate the cache by calling client.Formulae.Outdated() and
	// client.Casks.Outdated(). (We use the real readers so the cache+TTL is
	// exercised.) Both entries must be cached for the count to be known —
	// a partial cache would be an incomplete count.
	_, _ = client.Formulae.Outdated(context.Background())
	_, _ = client.Casks.Outdated(context.Background())
	if atomic.LoadInt32(&outdatedCalls) != 1 {
		t.Fatalf("setup: expected 1 outdated call after priming cache, got %d", outdatedCalls)
	}
	atomic.StoreInt32(&outdatedCalls, 0)

	cmd := fetchStatusData(client, false)
	msg := cmd()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if atomic.LoadInt32(&outdatedCalls) != 0 {
		t.Errorf("fetchStatusData must not shell-call outdated when cache is fresh, got %d calls", outdatedCalls)
	}
	joined := dashboardCards(dMsg)
	if !oneOutdated.MatchString(joined) {
		t.Errorf("dashboard should reflect cached outdated count (1), got:\n%s", joined)
	}
}

// outdatedCountingRunner returns a mock runner that counts every
// `brew outdated` invocation and answers the other status sources with
// empty results.
func outdatedCountingRunner(calls *int32) *brewtest.MockRunner {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		switch {
		case len(args) >= 1 && args[0] == "outdated":
			atomic.AddInt32(calls, 1)
			return []byte(`{"formulae":[{"name":"ripgrep","installed_versions":["14.1.0"],"current_version":"14.1.1","pinned":false}]}`), nil
		case len(args) >= 1 && args[0] == "services":
			return []byte(`[]`), nil
		case len(args) >= 2 && args[0] == "info":
			return []byte(`{"formulae":[],"casks":[]}`), nil
		case len(args) >= 1 && args[0] == "tap-info":
			return []byte(`{"taps":[]}`), nil
		case len(args) >= 1 && args[0] == "doctor":
			return []byte(""), nil
		case len(args) >= 1 && args[0] == "config":
			return []byte(""), nil
		}
		return []byte{}, nil
	}
	return r
}

func TestStatusDashboardEmptyOutdatedCacheIsKnownZero(t *testing.T) {
	// An empty cached slice is a read that found nothing outdated: "checked,
	// nothing outdated" is a known zero, not an unknown count.
	var outdatedCalls int32
	client := brew.NewClient(outdatedCountingRunner(&outdatedCalls))
	client.Cache.SetWithTTL(brew.KeyOutdatedFormulae, []brew.Formula{}, time.Minute)
	client.Cache.SetWithTTL(brew.KeyOutdatedCasks, []brew.Cask{}, time.Minute)

	msg := fetchStatusData(client, false)()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if atomic.LoadInt32(&outdatedCalls) != 0 {
		t.Errorf("cache-only status fetch must not shell `brew outdated`, got %d calls", outdatedCalls)
	}
	joined := dashboardCards(dMsg)
	if !strings.Contains(joined, "Outdated:  0 packages") {
		t.Errorf("a checked-and-empty cache is a known zero, got:\n%s", joined)
	}
	// The Outdated list card is not loaded (only the counts are), so its box says so;
	// the count row does not.
	if strings.Contains(joined, "Outdated:  not loaded") {
		t.Errorf("a known zero must not render as not loaded, got:\n%s", joined)
	}
}

func TestStatusDashboardPartialOutdatedCacheIsNotKnown(t *testing.T) {
	// Only one of the two outdated cache entries is present: the count
	// would be incomplete, so it must not be rendered as a number.
	var outdatedCalls int32
	client := brew.NewClient(outdatedCountingRunner(&outdatedCalls))
	client.Cache.SetWithTTL(brew.KeyOutdatedFormulae, []brew.Formula{{Name: "ripgrep"}}, time.Minute)

	msg := fetchStatusData(client, false)()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if atomic.LoadInt32(&outdatedCalls) != 0 {
		t.Errorf("cache-only status fetch must not shell `brew outdated`, got %d calls", outdatedCalls)
	}
	joined := dashboardCards(dMsg)
	if !strings.Contains(joined, "not loaded") {
		t.Errorf("a partial cache must render as not loaded, got:\n%s", joined)
	}
	if strings.Contains(joined, "1 package") {
		t.Errorf("a partial cache must not claim a package count, got:\n%s", joined)
	}
}

func TestStatusDashboardExplicitLoadShellsOutdatedOnce(t *testing.T) {
	// An explicit load (the R key) is the only path allowed to shell out
	// to `brew outdated`. The casks class is already cached, so only the
	// formulae class is fetched: exactly one `brew outdated` call.
	var outdatedCalls int32
	client := brew.NewClient(outdatedCountingRunner(&outdatedCalls))
	client.Cache.SetWithTTL(brew.KeyOutdatedCasks, []brew.Cask{}, time.Minute)

	msg := fetchStatusData(client, true)()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if got := atomic.LoadInt32(&outdatedCalls); got != 1 {
		t.Errorf("explicit load must shell `brew outdated` exactly once, got %d calls", got)
	}
	joined := dashboardCards(dMsg)
	if !oneOutdated.MatchString(joined) {
		t.Errorf("explicit load must show the real count, got:\n%s", joined)
	}
}

func TestStatusDashboardExplicitLoadShellsOneOutdatedCall(t *testing.T) {
	// On a cold cache the load reads both outdated classes from one
	// `brew outdated --json`, so a complete count costs one call.
	var outdatedCalls int32
	client := brew.NewClient(outdatedCountingRunner(&outdatedCalls))

	msg := fetchStatusData(client, true)()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if got := atomic.LoadInt32(&outdatedCalls); got != 1 {
		t.Errorf("explicit load must shell `brew outdated` once for both classes, got %d calls", got)
	}
	joined := dashboardCards(dMsg)
	if !oneOutdated.MatchString(joined) {
		t.Errorf("explicit load must show the real count, got:\n%s", joined)
	}
}

func TestStatusDashboardExplicitLoadFailureFallsBackToNotLoaded(t *testing.T) {
	// A failing outdated read must not become a misleading 0: the count
	// falls back to "not loaded" and the error joins the ⚠ lines.
	var outdatedCalls int32
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "outdated" {
			atomic.AddInt32(&outdatedCalls, 1)
			return nil, &brew.BrewExitError{Command: "outdated", ExitCode: 2}
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)

	msg := fetchStatusData(client, true)()
	dMsg, ok := msg.(DataLoadedMsg)
	if !ok {
		t.Fatalf("expected DataLoadedMsg, got %T", msg)
	}
	if atomic.LoadInt32(&outdatedCalls) == 0 {
		t.Error("explicit load must attempt the outdated read")
	}
	joined := dashboardCards(dMsg)
	if !strings.Contains(joined, "not loaded") {
		t.Errorf("a failed outdated read must fall back to not loaded, got:\n%s", joined)
	}
	if strings.Contains(joined, "0 packages") {
		t.Errorf("a failed outdated read must not claim a package count, got:\n%s", joined)
	}
	if !strings.Contains(healthWords(dMsg.Summary), "⚠ outdated:") {
		t.Errorf("a failed outdated read must surface a ⚠ line, got:\n%s", joined)
	}
}

// landed stamps a message the test lands by hand with the generation of the
// read the model issued last, as the read's own Cmd would: a landing with an
// older gen is stale and changes nothing. Use it after a read was issued.
func landed(m *Model, msg tea.Msg) tea.Msg {
	switch v := msg.(type) {
	case DataLoadedMsg:
		v.gen = m.panels[v.PanelID].readGen
		return v
	case TabContentMsg:
		v.gen = m.tabFetching[tabKey(v.PanelID, v.TabIndex, v.ItemName)]
		return v
	case SearchDoneMsg:
		v.gen, v.marks = m.searchGen, m.remarkGen
		return v
	}
	return msg
}

// drainCmds runs a command (and every command in a batch it produces) and
// returns the messages. Every wait is bounded: the commands under test are
// plain reads, not ticks.
func drainCmds(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var msgs []tea.Msg
		for _, c := range batch {
			if c == nil {
				continue
			}
			msgs = append(msgs, drainCmds(c)...)
		}
		return msgs
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}

func TestRefreshMsgPlainDoesNotShellOutdated(t *testing.T) {
	// The path used after an install (and after the auto-refresh tick): a
	// plain RefreshMsg must never shell out to `brew outdated`. This is
	// M9's invariant.
	var outdatedCalls int32
	client := brew.NewClient(outdatedCountingRunner(&outdatedCalls))
	m := New(client, testConfig())
	m.activePanel = PanelStatus
	m.cfg.GUI.AutoRefreshSeconds = 0

	_, cmd := m.Update(RefreshMsg{})
	if cmd == nil {
		t.Fatal("RefreshMsg returned nil cmd")
	}
	drainCmds(cmd)
	if got := atomic.LoadInt32(&outdatedCalls); got != 0 {
		t.Errorf("a plain RefreshMsg must not shell `brew outdated`, got %d calls", got)
	}
}

func TestRefreshMsgWithLoadOutdatedShellsOutdated(t *testing.T) {
	// R is the only path that loads the count: the flag travels from the
	// key to the status fetch.
	var outdatedCalls int32
	client := brew.NewClient(outdatedCountingRunner(&outdatedCalls))
	client.Cache.SetWithTTL(brew.KeyOutdatedCasks, []brew.Cask{}, time.Minute)
	m := New(client, testConfig())
	m.activePanel = PanelStatus
	m.cfg.GUI.AutoRefreshSeconds = 0

	_, cmd := m.Update(RefreshMsg{LoadOutdated: true})
	if cmd == nil {
		t.Fatal("RefreshMsg returned nil cmd")
	}
	msgs := drainCmds(cmd)
	if got := atomic.LoadInt32(&outdatedCalls); got != 1 {
		t.Errorf("RefreshMsg{LoadOutdated: true} must shell `brew outdated` exactly once, got %d calls", got)
	}
	var found bool
	for _, msg := range msgs {
		dMsg, ok := msg.(DataLoadedMsg)
		if !ok || dMsg.PanelID != PanelStatus {
			continue
		}
		found = true
		joined := dashboardCards(dMsg)
		if !oneOutdated.MatchString(joined) {
			t.Errorf("loaded dashboard must show the real count, got:\n%s", joined)
		}
	}
	if !found {
		t.Error("expected a DataLoadedMsg for the status panel")
	}
}

func TestRKeyRequestsOutdatedLoad(t *testing.T) {
	// The R key is the user-facing "load the count" action. Under auto it
	// also runs brew update, so the refresh arrives in a batch with it.
	m := newTestModel()
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})
	if cmd == nil {
		t.Fatal("R should return a refresh command")
	}
	for _, msg := range drainCmds(cmd) {
		if refresh, ok := msg.(RefreshMsg); ok && refresh.LoadOutdated {
			return
		}
	}
	t.Error("R must request the outdated load")
}

func TestAutoRefreshTickStaysCacheOnly(t *testing.T) {
	// The auto-refresh tick is not a user request: it must not load the
	// outdated count.
	m := newTestModel()
	m.cfg.GUI.AutoRefreshSeconds = 60
	m.cfg.GUI.AutoRefreshPause = 0
	msg := m.evaluateAutoRefresh(time.Now())
	refresh, ok := msg.(RefreshMsg)
	if !ok {
		t.Fatalf("expected RefreshMsg from the auto-refresh tick, got %T", msg)
	}
	if refresh.LoadOutdated {
		t.Error("the auto-refresh tick must not request the outdated load")
	}
}

func TestMutationShowsConfirmModal(t *testing.T) {
	m := newTestModel()
	m.activePanel = PanelFormulae
	m.panels[PanelFormulae].items = []string{"foo  1.0"}
	m.panels[PanelFormulae].formulae = []brew.Formula{{Name: "foo"}}
	m.panels[PanelFormulae].selected = 0

	nm, _ := m.confirmMutation(mutInstall, "Install")
	result := nm.(Model)
	if result.activeModal == nil {
		t.Fatal("expected confirm modal after confirmMutation")
	}
	if result.pendingAction != "mutation" {
		t.Fatalf("expected pendingAction 'mutation', got %q", result.pendingAction)
	}
	if result.pendingTarget.mutType != mutInstall {
		t.Fatalf("expected pendingTarget mutInstall, got %v", result.pendingTarget.mutType)
	}
}

func TestBatchUpgradeUpgradesAllSelected(t *testing.T) {
	m := newTestModel()
	panel := m.panels[PanelOutdated]
	panel.items = []string{"foo  1.0", "bar  2.0", "baz  3.0"}
	panel.formulae = []brew.Formula{
		{Name: "foo", Version: "1.0"},
		{Name: "bar", Version: "2.0"},
		{Name: "baz", Version: "3.0"},
	}
	m.batch.selected = map[batchKey]bool{{name: "foo"}: true, {name: "baz"}: true}

	nm, _ := m.batchUpgrade()
	result := nm.(Model)
	if result.batchCount != 2 {
		t.Fatalf("expected batchCount 2 for 2 selected, got %d", result.batchCount)
	}
	if len(result.batch.selected) != 0 {
		t.Fatalf("expected batch selection cleared after upgrade, got %d remaining", len(result.batch.selected))
	}
}

func TestStatusDashboardSurfacesDoctorError(t *testing.T) {
	// Regression for M10 AC-03: a failed doctor must not read as "ready to
	// brew". The Health card names the failure and its reason (v2-05 fix
	// F-r1-02: this check moved from the dead text lines to the card).
	r := newStatusMockRunner(func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "doctor" {
			return nil, &brew.BrewExitError{Command: "doctor", ExitCode: 2}
		}
		return []byte{}, nil
	})
	health := doctorHealth(brew.NewClient(r))
	if !strings.Contains(health, "⚠ doctor unavailable: brew doctor exited with code 2") {
		t.Errorf("expected the doctor failure and its reason in Health, got:\n%s", health)
	}
	if strings.Contains(health, "ready to brew") {
		t.Errorf("did NOT expect 'ready to brew' when doctor failed, got:\n%s", health)
	}
	if strings.Contains(health, "press d") {
		t.Errorf("a doctor that ran and failed must not ask for a run, got:\n%s", health)
	}
}

func TestStatusDashboardDoesNotWarnOnDoctorExitCode1(t *testing.T) {
	// M10 AC-01 / AC-02: brew doctor exit=1 means warnings, not failure.
	// Health shows the warning count and no failure line (v2-05 fix F-r1-02:
	// these checks moved from the dead text lines to the card).
	r := newStatusMockRunner(func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "doctor" {
			return []byte("Warning: Your Homebrew is outdated.\n"), &brew.BrewExitError{Command: "doctor", ExitCode: 1}
		}
		return []byte{}, nil
	})
	health := doctorHealth(brew.NewClient(r))
	if !strings.Contains(health, "⚠ 1 warning") {
		t.Errorf("expected '⚠ 1 warning' in Health, got:\n%s", health)
	}
	if strings.Contains(health, "1 warnings") {
		t.Errorf("singular must not use plural form, got:\n%s", health)
	}
	if strings.Contains(health, "doctor unavailable") {
		t.Errorf("did NOT expect a doctor failure on exit=1 (it's warnings), got:\n%s", health)
	}
}

func TestDoctorTabExitCode1ShowsWarnings(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "doctor" {
			return []byte("Warning: Your Homebrew is outdated.\nRun brew update.\n"),
				&brew.BrewExitError{Command: "doctor", ExitCode: 1}
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)

	m := newTestModel()
	m.activeTab = statusDoctorTab
	m = updateModel(m, fetchDoctor(client, m.doctorGen)())
	out := ansi.Strip(m.doctorTabView())
	if strings.Contains(out, "doctor unavailable") {
		t.Fatalf("exit=1 must not read as a failure on the Doctor tab, got:\n%s", out)
	}
	if !strings.Contains(out, "outdated") {
		t.Errorf("expected warning content, got:\n%s", out)
	}
}

func TestDoctorTabRealErrorShowsError(t *testing.T) {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "doctor" {
			return nil, &brew.BrewExitError{Command: "doctor", ExitCode: 2}
		}
		return []byte{}, nil
	}
	client := brew.NewClient(r)

	m := newTestModel()
	m.activeTab = statusDoctorTab
	m = updateModel(m, fetchDoctor(client, m.doctorGen)())
	if out := ansi.Strip(m.doctorTabView()); !strings.Contains(out, "doctor unavailable: brew doctor exited with code 2") {
		t.Errorf("expected the failure and its reason in the Doctor tab, got:\n%s", out)
	}
}

// newStatusMockRunner wraps a doctor-specific ExecuteFn so callers can
// ignore the JSON shape expected by fetchStatusData for the other panels.
// Other commands return empty JSON objects so the dashboard doesn't show
// spurious "unexpected end of JSON input" warnings.
func newStatusMockRunner(doctorFn func(ctx context.Context, args ...string) ([]byte, error)) *brewtest.MockRunner {
	r := brewtest.NewMockRunner()
	r.ExecuteFn = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) >= 1 && args[0] == "doctor" {
			return doctorFn(ctx, args...)
		}
		switch {
		case len(args) >= 1 && args[0] == "info":
			return []byte(`{"formulae":[],"casks":[]}`), nil
		case len(args) >= 1 && args[0] == "outdated":
			return []byte(`{"formulae":[]}`), nil
		case len(args) >= 1 && args[0] == "tap-info":
			return []byte(`{"taps":[]}`), nil
		case len(args) >= 1 && args[0] == "services":
			return []byte(`{"services":[]}`), nil
		}
		return []byte{}, nil
	}
	return r
}

// TestPauseOnInteractionDefersRefresh locks M12 AC-03: when the user
// pressed a key within the pause window, evaluateAutoRefresh returns
// autoRefreshPausedMsg; once the window elapses, it returns RefreshMsg.
// We drive evaluateAutoRefresh directly so the test is deterministic
// (no dependence on tea.Tick's wall-clock timing).
func TestPauseOnInteractionDefersRefresh(t *testing.T) {
	m := newTestModel()
	m.cfg.GUI.AutoRefreshPause = 100 * time.Millisecond
	m.lastKeyAt = time.Now() // recent key press

	// Tick fires 50ms after the key press — within the 100ms window.
	msg := m.evaluateAutoRefresh(m.lastKeyAt.Add(50 * time.Millisecond))
	if _, ok := msg.(autoRefreshPausedMsg); !ok {
		t.Fatalf("expected autoRefreshPausedMsg within pause window, got %T", msg)
	}

	// Tick fires 200ms after the key press — past the 100ms window.
	msg = m.evaluateAutoRefresh(m.lastKeyAt.Add(200 * time.Millisecond))
	if _, ok := msg.(RefreshMsg); !ok {
		t.Errorf("expected RefreshMsg after pause window, got %T", msg)
	}
}

// TestPauseDisabledWhenZero ensures AutoRefreshPause=0 keeps the legacy
// behaviour (no pause check).
func TestPauseDisabledWhenZero(t *testing.T) {
	m := newTestModel()
	m.cfg.GUI.AutoRefreshPause = 0
	m.lastKeyAt = time.Now()

	msg := m.evaluateAutoRefresh(m.lastKeyAt.Add(10 * time.Millisecond))
	if _, ok := msg.(RefreshMsg); !ok {
		t.Errorf("expected RefreshMsg when AutoRefreshPause=0, got %T", msg)
	}
}

// TestKeyEventResetsLastKeyAt locks AC-03: every key press refreshes
// lastKeyAt so the pause window restarts.
func TestKeyEventResetsLastKeyAt(t *testing.T) {
	m := newTestModel()
	before := time.Now().Add(-1 * time.Hour)
	m.lastKeyAt = before

	nm, _ := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	updated, ok := nm.(Model)
	if !ok {
		t.Fatalf("Update returned unexpected type %T", nm)
	}
	if !updated.lastKeyAt.After(before) {
		t.Errorf("lastKeyAt should advance on key press, was %v, now %v", before, updated.lastKeyAt)
	}
}

// doctorHealth lands the doctor read over client on a fresh model, as Update
// does, and returns the Health card's words.
func doctorHealth(client *brew.Client) string {
	m := newTestModel()
	m = updateModel(m, fetchDoctor(client, m.doctorGen)())
	return strings.Join(strings.Fields(ansi.Strip(m.healthBody(34))), " ")
}
