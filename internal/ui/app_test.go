package ui

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gputop/gputop-go/internal/config"
	"github.com/gputop/gputop-go/internal/model"
	"github.com/gputop/gputop-go/internal/sessionlog"
)

func appConfig(allowKill bool) config.Config {
	cfg := config.Default()
	cfg.IntervalMs = 1000
	cfg.Process.AllowKill = allowKill
	cfg.Alerts.FlashHz = 1
	cfg.UI.Theme = "default"
	return cfg
}

func appProcess(pid int, name string) model.GpuProcess {
	// Resident memory, because a client with none is "demonstrably idle" and
	// the table hides those by default: a zero-memory fixture would describe
	// a process gputop deliberately does not show.
	vram, gtt := model.Bytes(256*1024*1024), model.Bytes(64*1024*1024)
	return model.GpuProcess{
		PID: pid, Name: name, User: "david",
		BDF: "0000:0c:00.0", ClientID: pid,
		Cmdline:  []string{name, "--scene", "42"},
		VramUsed: &vram, GttUsed: &gtt,
	}
}

func appSnapshot(m model.AmdgpuMetrics, procs ...model.GpuProcess) model.GpuSnapshot {
	return model.GpuSnapshot{
		Sequence: 1, TimestampNs: 1_000_000, WallClockNs: 1_700_000_000_000_000_000,
		Devices: []model.AmdgpuMetrics{m}, Processes: procs,
		VisibleProcessCount: len(procs), TotalProcessCount: len(procs),
	}
}

// press delivers one key the way the event loop would. The text field is set
// for printable keys because that is what bubbletea v2 reports.
func press(a *App, key string) tea.Cmd {
	switch key {
	case "down":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyDown})
	case "up":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyUp})
	case "tab":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyTab})
	case "esc":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	case "enter":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	case "backspace":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyBackspace})
	case "pgup":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyPgUp})
	case "pgdown":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyPgDown})
	case "home":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyHome})
	case "end":
		return a.handleKey(tea.KeyPressMsg{Code: tea.KeyEnd})
	default:
		r := []rune(key)[0]
		return a.handleKey(tea.KeyPressMsg{Code: r, Text: key})
	}
}

func viewText(a *App) string { return a.View().Content }

func TestAppKeepsConfigTogglesWhenTheStateDidNotRecordThem(t *testing.T) {
	// A first run (or --config with no state:) has an all-nil StateConfig.
	// The config file's process toggles must survive that: a zero-value
	// state block must not silently override a hand-written value.
	cfg := appConfig(false)
	cfg.Process.ShowIdle = true
	cfg.Process.ProcessTree = true
	cfg.Process.FullCommand = true
	app := NewApp(AppOptions{Config: cfg})
	if !app.view.Filter.ShowIdle || !app.view.Tree || !app.view.FullCommand {
		t.Fatalf("config toggles were overridden by an unrecorded state: "+
			"idle=%v tree=%v full=%v", app.view.Filter.ShowIdle, app.view.Tree, app.view.FullCommand)
	}
}

func TestAppSurfacesConfigurationWarningsOnStartup(t *testing.T) {
	cfg := appConfig(false)
	cfg.Warnings = []string{"process.max_rows invalid", "ui.theme unknown"}
	app := NewApp(AppOptions{Config: cfg})
	if got, want := app.Status(), "process.max_rows invalid (+1 more)"; got != want {
		t.Fatalf("startup status = %q, want %q", got, want)
	}
}

func TestAppAppliesTheProcessFiltersFromTheConfig(t *testing.T) {
	// min_usage_percent and hide_kernel_threads are documented config keys;
	// they must reach the filter state rather than being parsed and dropped.
	cfg := appConfig(false)
	cfg.Process.ShowIdle = true
	cfg.Process.MinUsagePercent = 5
	cfg.Process.HideKernelThreads = true
	app := NewApp(AppOptions{Config: cfg})
	if app.view.Filter.MinUsagePercent != 5 || !app.view.Filter.HideKernelThreads {
		t.Fatalf("filters = %+v, want min usage 5%% and kernel threads hidden", app.view.Filter)
	}
}

func TestAppStartsFromTheSavedState(t *testing.T) {
	cfg := appConfig(false)
	theme, interval, sort := "dracula", 250, "vram"
	reverse := true
	showIdle, tree, full, overview := true, true, true, true
	cfg.State = config.StateConfig{
		Theme: &theme, IntervalMs: &interval, Sort: &sort, SortReverse: &reverse,
		Filter: "render", ShowIdle: &showIdle, ProcessTree: &tree,
		FullCommand: &full, Overview: &overview, GpuIndex: 1,
	}
	app := NewApp(AppOptions{Config: cfg})
	if app.view.ThemeName != "dracula" || app.view.IntervalS != 0.25 {
		t.Errorf("theme/interval = %q/%v, want dracula/0.25", app.view.ThemeName, app.view.IntervalS)
	}
	if string(app.view.Sort.Column) != "vram" || !app.view.Sort.Reverse {
		t.Errorf("sort = %+v, want vram reversed", app.view.Sort)
	}
	if app.view.Filter.Text != "render" || !app.view.Filter.ShowIdle ||
		!app.view.Tree || !app.view.FullCommand || !app.view.Overview || app.view.DeviceIndex != 1 {
		t.Errorf("view did not start from the saved state: %+v", app.view)
	}
}

func TestAppAdoptsASnapshotAndWritesTheRecording(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.csv")
	log := sessionlog.OpenLog(path, 0)
	t.Cleanup(log.Close)
	app := NewApp(AppOptions{Config: appConfig(false), Log: log})

	app.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})

	if got := viewText(app); !strings.Contains(got, "AMD Radeon Test") {
		t.Fatalf("screen does not show the device: %q", got)
	}
	if log.Records() != 1 {
		t.Fatalf("records = %d, want 1", log.Records())
	}
	lines, err := sessionlog.ReadLog(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	if len(lines) != 2 {
		t.Fatalf("log lines = %d, want a header and one row", len(lines))
	}
}

func TestAppFilterModalEditsAndApplies(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})

	press(app, "/")
	if app.overlay != overlayFilter {
		t.Fatalf("overlay = %v, want the filter prompt", app.overlay)
	}
	for _, ch := range []string{"r", "e", "n"} {
		press(app, ch)
	}
	if app.filterBuffer != "ren" {
		t.Fatalf("buffer = %q, want ren", app.filterBuffer)
	}
	press(app, "backspace")
	if app.filterBuffer != "re" {
		t.Fatalf("buffer after backspace = %q, want re", app.filterBuffer)
	}
	press(app, "enter")
	if app.overlay != overlayNone || app.view.Filter.Text != "re" {
		t.Fatalf("overlay/filter = %v/%q, want closed and re", app.overlay, app.view.Filter.Text)
	}
}

func TestAppFilterEscapeClears(t *testing.T) {
	cfg := appConfig(false)
	cfg.State.Filter = "stale"
	app := NewApp(AppOptions{Config: cfg})
	press(app, "/")
	press(app, "esc")
	if app.overlay != overlayNone || app.view.Filter.Text != "" || app.filterBuffer != "" {
		t.Fatalf("esc left overlay=%v filter=%q buffer=%q", app.overlay, app.view.Filter.Text, app.filterBuffer)
	}
}

func TestAppKillIsRefusedWhenDisabled(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
	press(app, "down")
	press(app, "k")
	if app.overlay != overlayNone {
		t.Fatalf("overlay = %v, want none when signalling is disabled", app.overlay)
	}
	if !strings.Contains(app.Status(), "allow_kill") {
		t.Fatalf("status = %q, want the configuration key named", app.Status())
	}
}

func TestAppKillAsksForConfirmationAndSendsTheChosenSignal(t *testing.T) {
	var got struct {
		pid    int
		signal string
	}
	calls := 0
	cfg := appConfig(true)
	app := NewApp(AppOptions{
		Config: cfg,
		Terminate: func(p *model.GpuProcess, signal string, _ int) string {
			calls++
			got.pid, got.signal = p.PID, signal
			return ""
		},
	})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
	press(app, "down")
	press(app, "k")
	if app.overlay != overlayKill || app.confirm == nil || app.confirm.PID != 4242 {
		t.Fatalf("confirmation did not open on the selected process: %+v", app.confirm)
	}
	press(app, "t")
	if calls != 1 || got.pid != 4242 || got.signal != "SIGTERM" {
		t.Fatalf("terminate = %+v after %d calls, want pid 4242 SIGTERM", got, calls)
	}
	if app.overlay != overlayNone {
		t.Fatalf("overlay = %v, want closed after the signal", app.overlay)
	}
	if !strings.Contains(app.Status(), "SIGTERM") {
		t.Fatalf("status = %q, want the delivered signal", app.Status())
	}
}

func TestAppKillConfirmEscSendsNothing(t *testing.T) {
	calls := 0
	app := NewApp(AppOptions{
		Config: appConfig(true),
		Terminate: func(*model.GpuProcess, string, int) string {
			calls++
			return ""
		},
	})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
	press(app, "down")
	press(app, "k")
	press(app, "esc")
	if calls != 0 || app.overlay != overlayNone || app.confirm != nil {
		t.Fatalf("esc sent %d signals (overlay %v)", calls, app.overlay)
	}
}

func TestAppDropsADeadSelection(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
	press(app, "down")
	if app.view.Selected == nil {
		t.Fatal("no selection after down")
	}
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(7777, "other")), ok: true})
	if app.view.Selected != nil {
		t.Fatal("a selection whose process exited survived the next sample")
	}
}

func TestAppQuitSavesStateAndClosesTheRecording(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.json")
	log := sessionlog.OpenLog(path, 0)
	saved := 0
	var savedState config.StateConfig
	app := NewApp(AppOptions{
		Config: appConfig(false),
		Log:    log,
		SaveState: func(state config.StateConfig) string {
			saved++
			savedState = state
			return ""
		},
	})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
	press(app, "m") // theme cycle marks the state dirty
	cmd := press(app, "q")
	if cmd == nil {
		t.Fatal("q returned no command; the program would not quit")
	}
	if saved != 1 {
		t.Fatalf("state saved %d times, want 1", saved)
	}
	if savedState.Theme == nil || *savedState.Theme != app.view.ThemeName {
		t.Fatalf("saved theme = %v, want %q", savedState.Theme, app.view.ThemeName)
	}
	if log.IsOpen() {
		t.Fatal("the recording was not closed on quit")
	}
	// A second shutdown (the post-Run call) must not save again.
	app.Shutdown()
	if saved != 1 {
		t.Fatalf("Shutdown saved again: %d", saved)
	}
	lines, err := sessionlog.ReadLog(path)
	if err != nil || len(lines) != 1 {
		t.Fatalf("recording = %v (err %v), want one JSON line", lines, err)
	}
}

func TestAppCtrlCQuitsFromEveryOverlay(t *testing.T) {
	// ctrl+c is the one key a user presses without thinking; it must not be
	// swallowed by a modal that happens to own the keyboard.
	for _, tc := range []struct {
		name  string
		open  func(a *App)
		still bool
	}{
		{"filter", func(a *App) { press(a, "/") }, false},
		{"kill", func(a *App) { press(a, "down"); press(a, "k") }, false},
		{"help", func(a *App) { press(a, "h") }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := NewApp(AppOptions{Config: appConfig(true)})
			app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
			tc.open(app)
			cmd := press(app, "ctrl+c")
			if cmd == nil {
				t.Fatalf("ctrl+c returned no command; the program would hang in the %s overlay", tc.name)
			}
			if tc.still && app.overlay != overlayKill {
				t.Fatalf("overlay = %v, want it preserved", app.overlay)
			}
		})
	}
}

func TestAppHelpOverlayExplainsWhyKillIsDisabled(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	press(app, "h")
	if app.overlay != overlayHelp {
		t.Fatalf("overlay = %v, want help", app.overlay)
	}
	if text := viewText(app); !strings.Contains(text, "allow_kill") {
		t.Fatalf("help does not explain the disabled binding: %q", text)
	}
	press(app, "esc")
	if app.overlay != overlayNone {
		t.Fatalf("esc did not close help: %v", app.overlay)
	}
}

func TestAppNoColorEmitsNoEscapeSequences(t *testing.T) {
	cfg := appConfig(false)
	cfg.UI.NoColor = true
	app := NewApp(AppOptions{Config: cfg})
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), appProcess(4242, "renderfarm")), ok: true})
	if text := viewText(app); strings.Contains(text, "\x1b[") {
		t.Fatalf("--no-color emitted an escape sequence: %q", text)
	}
}

func TestAppTabCyclesDevicesAndWraps(t *testing.T) {
	second := fullMetrics()
	second.Device.Index = 1
	second.Device.Name = "AMD Radeon Second"
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(snapshotMsg{snap: model.GpuSnapshot{
		Sequence: 1, Devices: []model.AmdgpuMetrics{fullMetrics(), second},
		VisibleProcessCount: 0, TotalProcessCount: 0,
	}, ok: true})

	press(app, "tab")
	if app.view.DeviceIndex != 1 {
		t.Fatalf("device index = %d, want 1", app.view.DeviceIndex)
	}
	press(app, "tab")
	if app.view.DeviceIndex != 0 {
		t.Fatalf("device index = %d, want a wrap back to 0", app.view.DeviceIndex)
	}
}

func TestAppFlashTickAlternatesTheAlertPhase(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	if app.flashOn {
		t.Fatal("flash starts on")
	}
	app.Update(flashMsg{})
	if !app.flashOn {
		t.Fatal("flash did not turn on")
	}
	app.Update(flashMsg{})
	if app.flashOn {
		t.Fatal("flash did not turn off")
	}
}

func TestAppThinsTheRecordingAtTheConfiguredInterval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.csv")
	log := sessionlog.OpenLog(path, 0)
	t.Cleanup(log.Close)
	cfg := appConfig(false)
	cfg.Log.IntervalS = 3600 // far longer than the test

	app := NewApp(AppOptions{Config: cfg, Log: log})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics()), ok: true})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics()), ok: true})
	if log.Records() != 1 {
		t.Fatalf("records = %d, want 1: log.interval_s was not applied", log.Records())
	}
}

func TestAppWaitingFrameIsNotAnEmptyScreen(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if text := viewText(app); !strings.Contains(text, "waiting for the first sample") {
		t.Fatalf("first frame = %q, want an explanation", text)
	}
}

// Reverse video is part of the cell contract (the active GPU badge uses it),
// so a style key that carries |reverse must reach lipgloss. Before this test
// the suffix was passed through as if it were part of the colour and the
// badge lost its highlight.
func TestStyleCellAppliesReverseVideo(t *testing.T) {
	app := &App{}
	got := app.styleCell(Cell{Text: " 1 ", Color: "#e6e6e6|reverse"})
	if !strings.Contains(got, "\x1b[7;") && !strings.Contains(got, "\x1b[7m") {
		t.Fatalf("styleCell(reverse) = %q, want a reverse-video escape", got)
	}
}

func TestStyleCellAppliesBoldAndReverseTogether(t *testing.T) {
	app := &App{}
	got := app.styleCell(Cell{Text: "Q", Color: "#e6e6e6|bold|reverse"})
	if !strings.Contains(got, "\x1b[") || !strings.Contains(got, ";") {
		t.Fatalf("styleCell(bold|reverse) = %q, want a combined style escape", got)
	}
	if !strings.Contains(got, "1") || !strings.Contains(got, "7") {
		t.Fatalf("styleCell(bold|reverse) = %q, want both bold and reverse enabled", got)
	}
}

func pageApp(t *testing.T, procs int) *App {
	t.Helper()
	list := make([]model.GpuProcess, 0, procs)
	for i := 0; i < procs; i++ {
		list = append(list, appProcess(2000+i, "client"))
	}
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(), list...), ok: true})
	return app
}

func TestAppSelectionIsBoundedByConfiguredMaxRows(t *testing.T) {
	cfg := appConfig(false)
	cfg.Process.MaxRows = 2
	app := NewApp(AppOptions{Config: cfg})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	app.Update(snapshotMsg{snap: appSnapshot(fullMetrics(),
		appProcess(2000, "first"), appProcess(2001, "second"), appProcess(2002, "third")), ok: true})
	if app.tablePageSize != 2 {
		t.Fatalf("table page size = %d, want config cap 2", app.tablePageSize)
	}
	press(app, "end")
	if got := selectedPID(app); got != 2001 {
		t.Fatalf("end selected pid %d, want last visible pid 2001", got)
	}
	press(app, "down")
	if got := selectedPID(app); got != 2001 {
		t.Fatalf("down selected pid %d past the configured row cap", got)
	}
}

func selectedPID(app *App) int {
	if app.view.Selected == nil {
		return -1
	}
	for _, p := range app.snap.Processes {
		if idOf(p) == *app.view.Selected {
			return p.PID
		}
	}
	return -1
}

func TestHomeAndEndJumpToTheEndsOfTheVisibleRows(t *testing.T) {
	app := pageApp(t, 30)
	press(app, "end")
	if got := selectedPID(app); got != 2019 {
		t.Fatalf("end selected pid %d, want the last configured row 2019", got)
	}
	press(app, "home")
	if got := selectedPID(app); got != 2000 {
		t.Fatalf("home selected pid %d, want the first row 2000", got)
	}
}

func TestPageDownMovesByOneVisiblePage(t *testing.T) {
	app := pageApp(t, 60)
	press(app, "home")
	press(app, "pgdown")
	want := 2000 + max(1, app.tablePageSize)
	if got := selectedPID(app); got != want {
		t.Fatalf("pgdown selected pid %d, want %d (page size %d)", got, want, app.tablePageSize)
	}
	press(app, "pgup")
	if got := selectedPID(app); got != 2000 {
		t.Fatalf("pgup selected pid %d, want back to 2000", got)
	}
}

func TestPageSizeEstimateMatchesTheLayoutBudget(t *testing.T) {
	// 40 rows, one device: the renderer gives 11 framed rows to the table,
	// of which 7 are process rows after its title, heading and borders.
	if got := estimatePageSize(40, 1, 0); got != 7 {
		t.Fatalf("pageSize = %d, want 7", got)
	}
	// Below the short-height floor there is no table to page through.
	if got := estimatePageSize(19, 1, 0); got != 0 {
		t.Fatalf("pageSize on a short terminal = %d, want 0", got)
	}
	if got := estimatePageSize(40, 1, 3); got != 3 {
		t.Fatalf("pageSize with max_rows=3 = %d, want 3", got)
	}
	if got := estimatePageSize(40, 0, 0); got != 0 {
		t.Fatalf("pageSize without a device = %d, want 0", got)
	}
}

func TestHelpOverlayClosesOnQAndHAsWellAsEsc(t *testing.T) {
	for _, key := range []string{"q", "h", "esc"} {
		app := NewApp(AppOptions{Config: appConfig(false)})
		app.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		press(app, "h")
		if app.overlay != overlayHelp {
			t.Fatalf("%q: overlay did not open: %v", key, app.overlay)
		}
		press(app, key)
		if app.overlay != overlayNone {
			t.Fatalf("%q did not close the help: %v", key, app.overlay)
		}
	}
}

func TestHelpOverlayScrollsOnShortTerminals(t *testing.T) {
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(tea.WindowSizeMsg{Width: 100, Height: 14})
	press(app, "h")
	if app.overlay != overlayHelp {
		t.Fatalf("overlay did not open")
	}
	before := app.helpScroll
	press(app, "end")
	if app.helpScroll <= before {
		t.Fatalf("end did not scroll the help (before %d, after %d)", before, app.helpScroll)
	}
	press(app, "home")
	if app.helpScroll != 0 {
		t.Fatalf("home did not reset the help scroll: %d", app.helpScroll)
	}
}

func TestMouseClickOnTabSwitchesDevice(t *testing.T) {
	second := fullMetrics()
	second.Device.Index = 1
	second.Device.Name = "AMD Radeon Second"
	app := NewApp(AppOptions{Config: appConfig(false)})
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	app.Update(snapshotMsg{snap: model.GpuSnapshot{
		Sequence: 1, Devices: []model.AmdgpuMetrics{fullMetrics(), second},
		VisibleProcessCount: 0, TotalProcessCount: 0,
	}, ok: true})

	// The tab bar is row 3 (after the three-line header). Click the second tab.
	spans := TabSpans(app.snap.Devices)
	app.Update(tea.MouseClickMsg{X: spans[1].Start, Y: 3, Button: tea.MouseLeft})
	if app.view.DeviceIndex != 1 {
		t.Fatalf("device index = %d, want 1 after clicking the second tab", app.view.DeviceIndex)
	}
}

func TestMouseWheelScrollsTheSelection(t *testing.T) {
	app := pageApp(t, 60)
	press(app, "home")
	if got := selectedPID(app); got != 2000 {
		t.Fatalf("home selected pid %d, want 2000", got)
	}
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 0, Y: 0})
	want := 2000 + max(1, app.tablePageSize)
	if got := selectedPID(app); got != want {
		t.Fatalf("wheel-down selected pid %d, want %d", got, want)
	}
	app.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp, X: 0, Y: 0})
	if got := selectedPID(app); got != 2000 {
		t.Fatalf("wheel-up selected pid %d, want back to 2000", got)
	}
}
