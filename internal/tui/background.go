package tui

import (
	"fmt"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/render"
)

const (
	// patience is how long an update may take before the status bar says that
	// it runs.
	patience = 150 * time.Millisecond
	// spinEvery is how long each step of the spinner shows.
	spinEvery = 100 * time.Millisecond
)

var spinner = []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")

func spinnerAt(step int) string { return string(spinner[step%len(spinner)]) }

// background is the program's model: it runs each update of m apart from the
// event loop, so that a slow write leaves the screen alive. Until the update is
// done the last frame stays, with a spinner once the patience is over, and
// every message waits: they are handled in order, one at a time, as without it.
// m is touched only by the running update, or by the event loop while none
// runs.
type background struct {
	m *Model
	// writing is set once the running update writes the board.
	writing *atomic.Bool
	// running is the update that outlasted the patience, nil when none does.
	running *update
	// leaves is whether q and ctrl+c quit in the mode that the running update
	// started in. m cannot be asked while it runs.
	leaves bool
	// waiting is the messages that came meanwhile. next is set while a nextMsg
	// for the first of them is under way.
	waiting []tea.Msg
	next    bool
	// frame is the last frame of m and width the window's in it.
	frame tea.View
	width int
	// spin counts the steps of the spinner.
	spin int
	// animated is set while a workMsg is under way.
	animated bool
	patience time.Duration
}

// update is one update of the model. cmd and panicked are set when done is
// closed.
type update struct {
	done     chan struct{}
	cmd      tea.Cmd
	panicked any
}

type (
	// doneMsg says that an update which outlasted the patience is done.
	doneMsg struct{ of *update }
	// spinMsg turns the spinner of an update.
	spinMsg struct{ of *update }
	// workMsg turns the spinner of the work that m runs in the background.
	workMsg struct{}
	// nextMsg has the first waiting message handled. It goes through the event
	// loop so that a frame is drawn between two of them.
	nextMsg struct{}
)

// writingSource is a Source that notes when a write starts.
type writingSource struct {
	Source
	writing *atomic.Bool
}

func (s writingSource) Command(fn func() (render.Summary, error)) (string, error) {
	s.writing.Store(true)
	return s.Source.Command(fn)
}

func newBackground(src Source, o Options) *background {
	writing := new(atomic.Bool)
	return &background{m: New(writingSource{src, writing}, o), writing: writing, patience: patience}
}

func (b *background) Init() tea.Cmd { return b.m.Init() }

func (b *background) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case doneMsg:
		if msg.of != b.running {
			return b, nil
		}
		b.running = nil
		return b, b.finish(msg.of)
	case spinMsg:
		if msg.of != b.running {
			return b, nil
		}
		b.spin++
		return b, b.turn(msg.of)
	case workMsg:
		b.animated = false
		if b.running == nil && b.m.works() {
			b.m.spin++
		}
		return b, b.animate()
	case nextMsg:
		b.next = false
		if len(b.waiting) == 0 {
			return b, nil
		}
		first := b.waiting[0]
		b.waiting = b.waiting[1:]
		return b, b.start(first)
	}
	if b.running != nil || b.next {
		b.waiting = append(b.waiting, msg)
		return b, nil
	}
	return b, b.start(msg)
}

// start runs the update for msg and waits for it until the patience is over.
func (b *background) start(msg tea.Msg) tea.Cmd {
	b.writing.Store(false)
	b.leaves = (b.m.mode == modeNormal || b.m.mode == modeMove) && b.m.unreadFiles() == ""
	u := &update{done: make(chan struct{})}
	go func() {
		defer close(u.done)
		defer func() {
			if r := recover(); r != nil {
				u.panicked = fmt.Sprintf("%v\n\n%s", r, debug.Stack())
			}
		}()
		_, u.cmd = b.m.Update(msg)
	}()
	timer := time.NewTimer(b.patience)
	defer timer.Stop()
	select {
	case <-u.done:
		return b.finish(u)
	case <-timer.C:
	}
	b.running, b.spin = u, 0
	return tea.Batch(func() tea.Msg { <-u.done; return doneMsg{u} }, b.turn(u))
}

// turn is the next step of u's spinner.
func (b *background) turn(u *update) tea.Cmd {
	return tea.Tick(spinEvery, func(time.Time) tea.Msg { return spinMsg{u} })
}

// animate is the next step of the spinner of the work that m runs in the
// background, unless one is under way. Without such work there is none, so that
// an idle program does not wake. While an update runs, m cannot be asked.
func (b *background) animate() tea.Cmd {
	if b.animated || b.running == nil && !b.m.works() {
		return nil
	}
	b.animated = true
	return tea.Tick(spinEvery, func(time.Time) tea.Msg { return workMsg{} })
}

// finish is the command of the done update u, and the next waiting message's
// turn. Once the user has quit nothing more is handled. A panic goes on here,
// in the event loop, which restores the terminal.
func (b *background) finish(u *update) tea.Cmd {
	if u.panicked != nil {
		panic(u.panicked)
	}
	if b.m.quitting {
		b.waiting = nil
		return u.cmd
	}
	cmd := tea.Batch(u.cmd, b.animate())
	if len(b.waiting) == 0 {
		return cmd
	}
	b.next = true
	return tea.Batch(cmd, func() tea.Msg { return nextMsg{} })
}

// wait waits for the running update, for a program that a signal ended
// meanwhile. What waits for its turn is lost.
func (b *background) wait() {
	if u := b.running; u != nil {
		<-u.done
		b.running, b.waiting = nil, nil
		b.finish(u)
	}
}

func (b *background) View() tea.View {
	if b.running == nil {
		b.frame, b.width = b.m.View(), b.m.width
		return b.frame
	}
	v := b.frame
	v.Content = b.overStatus(v.Content)
	return v
}

// overStatus puts what runs at the right end of the frame's status bar.
func (b *background) overStatus(frame string) string {
	text := "loading…"
	if b.writing.Load() {
		text = "saving…"
	}
	if b.quits() {
		text = strings.TrimSuffix(text, "…") + ", then quit…"
	}
	text = spinnerAt(b.spin) + " " + text
	w := ansi.StringWidth(text)
	st := render.NewStyles(b.m.opts.Color)
	at := strings.LastIndexByte(frame, '\n') + 1
	if w >= b.width {
		return frame[:at] + st.Progress(ansi.Truncate(text, b.width, "…"))
	}
	left := ansi.Truncate(frame[at:], max(b.width-w-2, 0), "")
	return frame[:at] + pad(left, b.width-w) + st.Progress(text)
}

// quits reports whether a waiting key will surely quit: q or ctrl+c, where they
// quit, and before any other key or click, as that one may open something which
// they then go to.
func (b *background) quits() bool {
	if !b.leaves {
		return false
	}
	for _, msg := range b.waiting {
		switch msg := msg.(type) {
		case tea.KeyPressMsg:
			if bareModifier(msg.Code) {
				continue
			}
			k := msg.String()
			return k == "q" || k == "ctrl+c"
		case tea.MouseClickMsg, tea.PasteMsg:
			return false
		}
	}
	return false
}
