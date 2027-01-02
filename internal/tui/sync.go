package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/greendwin/tasker/internal/render"
)

// SyncResult is how a sync ended, as the status bar says it.
type SyncResult struct {
	Text string
	// Warn is whether Text needs attention: a failure or a warning.
	Warn bool
}

// resultStays is how long the result of work in the background ignores key
// presses. It answers no key, so the one pressed right after it appeared was
// not a reaction to it.
const resultStays = 2 * time.Second

// syncState is the model's side of syncing: what runs in the background, and
// what the status bar says about it.
type syncState struct {
	running bool

	// result is how the last sync ended, and any work on files around it,
	// until a key clears it. resultAt is when it appeared, zero while it waits
	// for its place on the bar.
	result   *SyncResult
	resultAt time.Time
	// fileResult is the part of result that came from work on files.
	fileResult *SyncResult

	// remote and unsynced are the last count's; remote is "" while it is not
	// known.
	remote   string
	unsynced int
	// counting is whether a count runs; recount, whether one was asked for
	// meanwhile. wrote is whether the message being handled wrote the board.
	counting, recount bool
	wrote             bool

	// hides is the tasks closed when the sync started, hidden once it ends.
	// What closes while it runs is news and keeps its row.
	hides []string
}

// syncedMsg says the sync ended.
type syncedMsg struct{ result SyncResult }

// unsyncedMsg says a count ended.
type unsyncedMsg struct {
	remote string
	n      int
}

// startSync runs a sync in the background, one at a time.
func (m *Model) startSync() tea.Cmd {
	run := m.opts.Sync
	if run == nil {
		return nil
	}
	if m.sync.running {
		m.setStatus("already syncing", false)
		return nil
	}
	m.sync.running = true
	m.noteClosed()
	// The new sync answers for the one before; what became of a file was asked
	// for apart.
	if !m.resultUnread() {
		m.sync.fileResult = nil
	}
	m.sync.result = m.sync.fileResult
	return func() tea.Msg { return syncedMsg{run()} }
}

// synced takes the result of the sync that ran.
func (m *Model) synced(r SyncResult) tea.Cmd {
	m.sync.running = false
	m.report(r.Text, r.Warn)
	m.src.RefreshFiles() // the sync may have fetched or deleted some
	return tea.Batch(m.requestCount(), m.askNewVersion())
}

// report puts on the bar how work in the background ended. It follows a result
// that was not up long enough to be read.
func (m *Model) report(text string, warn bool) {
	if !m.resultUnread() {
		m.sync.result, m.sync.fileResult = nil, nil
	}
	m.sync.result = m.sync.result.and(SyncResult{Text: render.StripControl(oneLine(text)), Warn: warn})
	m.sync.resultAt = time.Time{}
}

// reportFiles is report for work on files, which a new sync leaves on the bar
// until it was up long enough.
func (m *Model) reportFiles(text string, warn bool) {
	m.report(text, warn)
	m.sync.fileResult = m.sync.fileResult.and(SyncResult{Text: render.StripControl(oneLine(text)), Warn: warn})
}

// and is r followed by next; r may be nil.
func (r *SyncResult) and(next SyncResult) *SyncResult {
	if r != nil {
		next.Text, next.Warn = r.Text+msgSep+next.Text, r.Warn || next.Warn
	}
	return &next
}

// resultUnread reports whether there is a result that waits for its place on the
// bar or was not up long enough to be read.
func (m *Model) resultUnread() bool {
	return m.sync.result != nil && (m.sync.resultAt.IsZero() || m.now().Sub(m.sync.resultAt) < resultStays)
}

// reportFileError is reportFiles for an error, worded as setError does.
func (m *Model) reportFileError(err error) {
	m.reportFiles(strings.TrimPrefix(err.Error(), "tasker: "), true)
}

// newVersionMsg carries the answer of Options.NewVersion.
type newVersionMsg string

// askNewVersion asks in the background for the newer version known.
func (m *Model) askNewVersion() tea.Cmd {
	ask := m.opts.NewVersion
	if ask == nil {
		return nil
	}
	return func() tea.Msg { return newVersionMsg(ask()) }
}

// requestCount counts what is unsynced in the background. Requests made while
// a count runs make one more count once it ends.
func (m *Model) requestCount() tea.Cmd {
	count := m.opts.Unsynced
	if count == nil {
		return nil
	}
	if m.sync.counting {
		m.sync.recount = true
		return nil
	}
	m.sync.counting = true
	return func() tea.Msg {
		remote, n := count()
		return unsyncedMsg{remote, n}
	}
}

func (m *Model) counted(msg unsyncedMsg) tea.Cmd {
	m.sync.remote, m.sync.unsynced, m.sync.counting = msg.remote, msg.n, false
	if !m.sync.recount {
		return nil
	}
	m.sync.recount = false
	return m.requestCount()
}

// settleResult lets a waiting result appear, once no message and no work on
// files is in its place and nothing the user is answering or editing is open.
func (m *Model) settleResult() {
	if m.sync.result == nil || !m.sync.resultAt.IsZero() || m.msg != "" || m.fileText() != "" {
		return
	}
	if m.mode == modeNormal || m.mode == modeKeys {
		m.sync.resultAt = m.now()
	}
}

// resultShown reports whether the bar draws the result.
func (m *Model) resultShown() bool {
	return m.sync.result != nil && !m.sync.resultAt.IsZero() && m.msg == "" && m.fileText() == "" &&
		m.mode != modePrompt && m.mode != modeConfirm
}

// dropResult is called on every key press, before it acts: it clears a result
// that has been on the bar long enough to be read.
func (m *Model) dropResult() {
	if m.resultShown() && m.now().Sub(m.sync.resultAt) >= resultStays {
		m.sync.result = nil
	}
}

// syncingText is the bar's text while a sync runs.
func (m *Model) syncingText() string {
	if m.sync.remote == "" {
		return "syncing…"
	}
	return "syncing with " + oneLine(m.sync.remote) + "…"
}

func (m *Model) unsyncedText() string { return fmt.Sprintf("%d unsynced", m.sync.unsynced) }

// syncHint is F5's hint: only while there is something to send and no sync
// runs.
func syncHint(m *Model) string {
	if m.opts.Sync == nil || m.sync.running || m.sync.unsynced == 0 {
		return ""
	}
	return unmarked("sync")(m)
}
