// Package board shows a person where their project stands, on one screen. The top says what waits on them, what is at
// work, how the monitors do and what landed. The rest shows what is selected, such as a session's tab in Rex as it is
// now.
//
//	err := board.Show(ctx, repo)
//
// The board only reads and calls a [Repo]. So it can be closed at any time, and several can be open.
package board

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
)

// Repo is what the board shows and changes. A [kiln.Repo] is one.
type Repo interface {
	Now(ctx context.Context) (kiln.Now, error)
	Commits(ctx context.Context, commits []string) (string, error)
	Diff(ctx context.Context, j job.Facts) (kiln.Diff, error)
	DiffOnMain(ctx context.Context, landed book.Event) (kiln.Diff, error)
	Screen(ctx context.Context, block string, columns, rows int) (string, error)
	Source(ctx context.Context, j job.Facts) (string, error)
	Spec(ctx context.Context, name string) (string, error)
	StatusLine(job string) (string, error)

	Accept(ctx context.Context, seen job.Facts) error
	Build(ctx context.Context, spec string, after ...string) (*job.Facts, error)
	Drop(ctx context.Context, seen job.Facts) error
	Focus(ctx context.Context, session string) error
	Off(ctx context.Context, monitor string) error
	On(ctx context.Context, monitor string) error
	Press(ctx context.Context, block, key string, asked rex.Status, saw string) error
	Reply(ctx context.Context, session, words string, asked rex.Status, saw string) error
	Run(ctx context.Context, monitor string) (book.Watch, error)
	Settle(ctx context.Context) error
}

// Show draws the board until the person quits it.
func Show(ctx context.Context, repo *kiln.Repo) error {
	p := tea.NewProgram(newModel(ctx, repo), tea.WithContext(ctx))
	repo.Waits = func(what string) { p.Send(waits(what)) }

	_, err := p.Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}

	return err
}

// every is the time between two looks at the repository.
const every = time.Second

// late is how old what the board shows may be before the board says so. A look takes far less.
const late = 5 * time.Second

// readTime is the most that a read of one row may take, since the next one waits for it. Rex gives up sooner by itself,
// and says so.
const readTime = 30 * time.Second

// aside is what the person read of a job's task as its session asked something: how they had it on the screen, and the
// text.
type aside struct {
	selection

	shown detailed
}

// behind is a text that something else is shown in front of, and how far it was scrolled.
type behind struct {
	shown detailed
	from  int
	held  bool
}

// draft holds words that were not sent to the session of a row.
type draft struct {
	to    row
	words string
}

// The messages that the board's commands answer with.
type (
	looked struct {
		now kiln.Now
		err error
	}
	detailed struct {
		// of is the row as the read began. sent is how much had gone to its session, and led how much of that arrived.
		// A key that acts on what the person read takes the row from here, since the list may hold a newer one.
		of     row
		sent   int
		led    int
		sheet  sheet
		text   string
		diff   *diff  // or nil in any other sheet than the diff
		screen bool   // whether text is what a tab shows, and no Markdown
		failed bool   // whether text is why the read failed
		status string // the status line of a job at work, or ""
	}
	did struct {
		what string
		err  error
	}
	// sent is how it went to send something to the session of the row with a key.
	sent struct {
		did

		key string
	}
	// again comes each second, also while a look or a read hangs, so that the board can say how old it is. at is the
	// time by then.
	again struct{ at time.Time }
	// cleared comes once the jobs that are over have left.
	cleared struct{}
	// waits says what something that the person asked for waits for.
	waits string
)

type model struct {
	ctx  context.Context
	repo Repo

	// ticked is when the last [again] came, or when the board opened. The board tells by it how old what it shows is,
	// since a draw that read the clock itself would change with no message.
	ticked time.Time
	// now is what the last look that went well found. seen is what ticked was then, or when the board opened, and known
	// is whether there was one. lost is why the last look failed, or nil. See unseen.
	now   kiln.Now
	seen  time.Time
	known bool
	lost  error
	// looking is whether a look is under way. The next one waits for it. changed is whether something was done
	// meanwhile, which that look may have missed.
	looking, changed bool
	// clearing is whether jobs that are over are leaving. That may take long, so no look waits for it.
	clearing bool
	// rows are those that the list holds, and ends how each job that is over ended, the newest first. See listed.
	rows []row
	ends []book.Event
	find find
	selection
	// shown is what is selected, in full, as the last read found it, and asked is when what it asks came up. See
	// upToDate.
	shown detailed
	asked time.Time
	// reading is whether a read of a row is under way. The next one waits for it, so that a gesture over the list does
	// not start one for each row that it passes.
	reading bool
	submits bool // whether the text in shown is a question's last step, which takes no words
	w, h    int
	theme

	// to is the row whose session gets the words in input, or nil. m always sets it, and only return and esc end it. So
	// no letter of a message is taken for a key, whatever the session does meanwhile.
	input textarea.Model
	to    *row
	// asides hold what the person read of each job that asks something by now, by the key of its row. See keepTasks.
	asides map[string]aside
	// drafts are the words that were not sent, by the key of their row. m brings them back.
	drafts map[string]draft
	// sure is the question that waits for y, or nil. The foot shows it until it is answered.
	sure *question
	// sending is what goes to sessions. The first for each is under way. Any other waits for the one before it, since a
	// question's next part takes the next key.
	sending []sending
	// sent is how much went to each session so far, by the key of its row.
	sent map[string]int
	// led is how much of that arrived. Only this may have led on from a part of a question to the next one.
	led map[string]int
	// line is shown at the foot: what was done, or why it failed, which stays until the next key. What is wrong for
	// longer stands below the head.
	line string
	bad  bool
	help bool
	// helpFrom is to the help what from is to a text, so that a text stays where it is behind the help.
	helpFrom int
	spin     int
}

// question is what the board asks before it does something that cannot be undone.
type question struct {
	text string
	yes  tea.Cmd
}

// selection is the selected row, and how far its text is scrolled. They are set as one, so each text opens at its top.
type selection struct {
	key string
	// sheet is what the person reads of work that is ready, or of a job at work. Any but the report takes all the room
	// of the list too.
	sheet sheet
	// from is the first line shown of a text that is longer than its part of the screen. A tab's screen shows its end
	// instead, where the tab goes on, until the person scrolled up. Then held is true.
	from int
	held bool
	// behind is what was beside the list as the person opened the diff or the spec, and goes back there. It is the zero
	// value while none is open.
	behind behind
	panel  panel
	search search
	// left is the row that was selected until it left the board. moved is when the board selected another in its place,
	// and came is when the text of that one was there. See unnoticed.
	left        *row
	moved, came time.Time
}

// sending is something on its way to the session of a row. words is "" where a key was pressed.
type sending struct {
	draft

	do func() did
}

// isNewsAfter is whether the text is new to a person who read was, which the board showed before it. The text of a job
// may stay the same while much happens to the job, and may become another though nothing does.
func (d detailed) isNewsAfter(was detailed) bool {
	switch {
	case d.screen != was.screen, d.screen && !claude.SameQuestion(d.text, was.text):
		return true
	case !d.screen && d.of.job != nil && was.of.job != nil:
		return d.text != was.text
	}

	return !d.of.changed().Equal(was.of.changed())
}

// Init implements [tea.Model].
func (m model) Init() tea.Cmd {
	return tea.Batch(tea.RequestBackgroundColor, func() tea.Msg { return again{clock()} })
}

// Update implements [tea.Model].
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m = m.sizeInput()

		if m.sheet != reportSheet {
			m = m.findMatches()
			return m.refresh() // a diff is drawn for one width
		}
	case tea.BackgroundColorMsg:
		m.theme = newTheme(msg.IsDark())
	case again:
		m.ticked = msg.at

		var read tea.Cmd

		// What is past does not change, and neither does the diff or the spec of work that is ready. git would
		// otherwise start each second to read it again. Beside a task stands a status line, which does change.
		r, _ := m.selected()
		fixed := r.event != nil || m.sheet != reportSheet && !r.atWork()
		if !fixed || m.shown.failed || !m.upToDate() {
			m, read = m.readSelected()
		}

		m, look := m.look()
		m, clear := m.clearEnded()

		return m, tea.Batch(tea.Tick(every, func(time.Time) tea.Msg { return again{clock()} }), look, clear, read)
	case cleared:
		m.clearing = false
	case looked:
		return m.showLook(msg)
	case detailed:
		m.reading = false
		// A screen that was read before the session went on would take the place of its task.
		r, _ := m.selected()
		if msg.of.key == m.key && msg.sheet == m.sheet && !(msg.screen && r.atWork()) {
			if msg.failed && m.sheet == diffSheet {
				return m.closeSheet().refused(msg.text).refresh()
			}

			was, wasFrom := m.shown, m.from
			if msg.isNewsAfter(was) {
				m.from, m.held = 0, false
			}

			if msg.of.key != was.of.key {
				m.came = time.Now()
			}

			// Something came up that the person has yet to see. The next part of a question that their own answer led
			// to does not count. They wait for that one, and write words for it before it is there.
			if msg.of.key != was.of.key || !msg.of.live().Same(was.of.live()) ||
				msg.led == was.led && !claude.SameQuestion(msg.text, was.text) {
				m.asked = time.Now()
			}

			m.shown, m.submits = msg, claude.Submits(ansi.Strip(msg.text))
			if was.diff != nil && msg.diff != nil {
				m = m.keepPlace(was, wasFrom)
			}

			m = m.findMatches()
		}

		return m.refresh()
	case sent:
		return m.arrived(msg)
	case did:
		m.line, m.bad = msg.what, msg.err != nil
		if m.bad {
			m.line = msg.err.Error()
		}

		m.changed = m.looking

		return m.look()
	case waits:
		m.line, m.bad = string(msg), false
	case tea.MouseClickMsg:
		return m.click(msg)
	case tea.MouseWheelMsg:
		return m.wheel(msg)
	case tea.KeyPressMsg:
		return m.press(msg)
	default: // such as what the person pastes
		switch {
		case m.to != nil:
			var cmd tea.Cmd

			m.input, cmd = m.input.Update(msg)

			return m, cmd
		case m.find.typing:
			return m.updateFind(msg)
		case m.search.typing:
			return m.updateSearch(msg)
		}
	}

	return m, nil
}

// act runs one change of the repository, and says at the foot how it went.
func (m model) act(what string, do func() error) (tea.Model, tea.Cmd) {
	m.line, m.bad = what+" …", false
	return m, func() tea.Msg { return did{what: what, err: do()} }
}

// arrived goes on once something arrived at a session, or failed to. After a failure, nothing more goes there, since
// the rest was meant for what this one would have led to. The words among it are kept for m. The input does not open by
// itself, since the person may be about to press a key for another row.
func (m model) arrived(msg sent) (tea.Model, tea.Cmd) {
	at := slices.IndexFunc(m.sending, func(s sending) bool { return s.to.key == msg.key })
	was := m.sending[at]
	m.sending = slices.Delete(slices.Clone(m.sending), at, at+1)
	m.sent = maps.Clone(m.sent)

	m.sent[msg.key]++
	line, bad := m.line, m.bad
	if msg.err == nil {
		m.led = maps.Clone(m.led)
		m.led[msg.key]++
	} else {
		var lost []string

		m.sending = slices.DeleteFunc(append([]sending{was}, m.sending...), func(s sending) bool {
			if s.to.key == msg.key && s.words != "" {
				lost = append(lost, s.words)
			}

			return s.to.key == msg.key
		})

		if len(lost) > 0 {
			m = m.keep(draft{to: was.to, words: strings.Join(lost, " ")})
			where := "m brings them back"
			if m.to != nil && m.to.key == msg.key {
				where = "are on the line again"
			}

			msg.err = fmt.Errorf("your words were not sent, and %s: %w", where, msg.err)
		}
	}

	next, look := m.Update(msg.did)
	m = next.(model)
	if msg.err == nil && bad && line != "" {
		m.line, m.bad = line, bad // what went wrong meanwhile, which the person may not have read yet
	}

	m, read := m.refresh()

	return m, tea.Batch(look, read, m.sendNext(msg.key))
}

// busy is whether something is on its way to the session of a row.
func (m model) busy(key string) bool {
	return slices.ContainsFunc(m.sending, func(s sending) bool { return s.to.key == key })
}

// choose selects the row with a key. What the foot said was of the row before it.
func (m model) choose(key string) (tea.Model, tea.Cmd) {
	m.selection, m.line = selection{key: key}, ""
	return m.readSelected()
}

// clearEnded has the jobs that are over leave the board, unless some are leaving.
func (m model) clearEnded() (model, tea.Cmd) {
	if m.clearing {
		return m, nil
	}

	m.clearing = true

	return m, func() tea.Msg {
		_ = m.repo.Settle(m.ctx) // an error comes back in a look, or did no harm
		return cleared{}
	}
}

// closeSheet closes the diff or the spec. What was beside the list before is there again.
func (m model) closeSheet() model {
	b, typing := m.behind, m.search.typing

	m = m.turn(reportSheet)
	m.search.typing = typing

	if m.behind = (behind{}); b.shown.of.key == m.key {
		m.shown, m.from, m.held = b.shown, b.from, b.held
	}

	return m
}

// currentRows is the rows of the last look but the past, and each that left the board while the person has words for
// its session. A session that is no job leaves once its turn ends, and still takes words in its tab for as long as that
// is open.
func (m model) currentRows() []row {
	all := rows(m.now)

	var to []row
	for _, key := range slices.Sorted(maps.Keys(m.drafts)) {
		to = append(to, m.drafts[key].to)
	}

	if m.to != nil {
		to = append(to, *m.to)
	}

	for _, r := range to {
		id, name := r.session()
		if slices.Contains(m.now.Open, id) && !slices.ContainsFunc(all, func(is row) bool { return is.key == r.key }) {
			all = slices.Insert(all, 0, row{part: waiting, key: r.key, tab: &kiln.TabNow{Block: id, Name: name,
				Live: rex.Status{State: rex.Idle, Says: "you have words for it: m"}}})
		}
	}

	return all
}

// index is the selected row's place, or 0 where that row is gone.
func (m model) index() int {
	for i, r := range m.rows {
		if r.key == m.key {
			return i
		}
	}

	return 0
}

// keep holds words that were not sent. They stand before what the person has written to the session since.
func (m model) keep(d draft) model {
	if m.to != nil && m.to.key == d.to.key {
		m.input.SetValue(strings.TrimSpace(d.words + " " + m.input.Value()))
		return m.sizeInput()
	}

	d.words = strings.TrimSpace(d.words + " " + m.drafts[d.to.key].words)
	if d.words != "" {
		m.drafts = maps.Clone(m.drafts)
		m.drafts[d.to.key] = d
	}

	return m
}

// keepPlace puts a diff that was read again back to where it was, or to its top where the job changed since. was is
// what the board showed before, from the line wasFrom on.
func (m model) keepPlace(was detailed, wasFrom int) model {
	if !was.of.changed().Equal(m.shown.of.changed()) {
		m.from, m.panel = 0, panel{open: m.panel.open}
		return m
	}

	moved := func(line int) int {
		return m.shown.diff.lineOf(was.diff.places[min(line, len(was.diff.places)-1)])
	}
	m.from, m.panel.was, m.search.was = moved(wasFrom), moved(m.panel.was), moved(m.search.was)

	return m
}

// keepTasks sets the task of a job aside as the job's tab takes its place on the screen, also while the person looks at
// other rows. Once the session goes on, it puts the task back as they left it, but for a search. was is the row that
// was selected before a look.
func (m model) keepTasks(was row) model {
	asides := maps.Clone(m.asides)

	if is, _ := m.selected(); is.key == was.key && is.key == m.key {
		left, kept := asides[is.key]

		switch {
		case was.atWork() && !is.atWork():
			asides[is.key] = aside{selection: m.selection, shown: m.shown}
		case is.atWork() && kept:
			typing := m.search.typing
			m.selection, m.shown = left.selection, left.shown
			m.search = search{typing: typing}
		}
	}

	m.asides = map[string]aside{}

	for _, r := range m.rows {
		if left, kept := asides[r.key]; kept && r.screen() != "" { // else the job went on, or stands elsewhere by now
			m.asides[r.key] = left
		}
	}

	return m
}

// look looks at the repository, unless a look is under way.
func (m model) look() (model, tea.Cmd) {
	if m.looking {
		return m, nil
	}

	m.looking = true

	return m, func() tea.Msg {
		now, err := m.repo.Now(m.ctx)
		return looked{now: now, err: err}
	}
}

// move selects another row.
func (m model) move(by int) (tea.Model, tea.Cmd) {
	if len(m.rows) == 0 {
		return m, nil
	}

	return m.choose(m.rows[min(max(m.index()+by, 0), len(m.rows)-1)].key)
}

// readSelected reads all there is to show of the selected row, unless a read is under way. Once that one ends, it has
// the row read that is selected by then.
func (m model) readSelected() (model, tea.Cmd) {
	r, ok := m.selected()
	if !ok || m.reading {
		return m, nil
	}

	m.reading = true
	columns, rows := m.tabSize()

	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, readTime)
		defer cancel()

		read := detailed{of: r, sent: m.sent[r.key], led: m.led[r.key], sheet: m.sheet}

		if m.sheet == diffSheet {
			var err error
			if read.diff, err = r.diff(ctx, m.repo, m.w-1, m.theme); err != nil {
				read.text, read.failed = err.Error(), true
			}

			return read
		}

		if r.atWork() && r.job.Open {
			read.status = statusLine(m.repo, r.job.ID)
		}

		// A task stays as it is until the session reads another version of it.
		if was := m.shown; m.shows() && !was.failed && was.of.atWork() && r.atWork() &&
			was.of.job.Read[r.job.Source] == r.job.Read[r.job.Source] {
			read.text = was.text
			return read
		}

		text, err := r.detail(ctx, m.repo, m.sheet, columns, rows)
		screen := r.screen() != ""

		if err != nil {
			text = err.Error()
			if !screen {
				text = plain.Fence("text", text)
			}
		}

		if !screen {
			text = plain.Text(text) // only a tab has colors that mean something here
		}

		read.text, read.screen, read.failed = text, screen, err != nil

		return read
	}
}

// refresh reads the selected row where its text is of another moment. While something goes to its session, it waits for
// the text that follows.
func (m model) refresh() (model, tea.Cmd) {
	r, _ := m.selected()
	if m.upToDate() || m.busy(r.key) {
		return m, nil
	}

	return m.readSelected()
}

// scroll moves what stands below or beside the list by some lines. The file that is picked in the panel follows.
func (m model) scroll(by int) model {
	all, from, room := m.scrolled()
	most := max(0, len(all)-room)

	from = min(max(from+by, 0), max(from, most))
	if m.help {
		m.helpFrom = from
		return m
	}

	if m.from, m.held = from, from < most; m.showsPanel() {
		m.panel.pick = m.shown.diff.fileAt(from)
	}

	return m
}

func (m model) selected() (row, bool) {
	if len(m.rows) == 0 {
		return row{}, false
	}

	return m.rows[m.index()], true
}

// send sends something to a session, once all that was sent there before has arrived.
func (m model) send(s sending) (model, tea.Cmd) {
	busy := m.busy(s.to.key)
	m.sending = append(slices.Clone(m.sending), s)
	if busy {
		return m, nil
	}

	return m, m.sendNext(s.to.key)
}

// sendNext starts to send what is next to go to the session of a row.
func (m model) sendNext(key string) tea.Cmd {
	at := slices.IndexFunc(m.sending, func(s sending) bool { return s.to.key == key })
	if at < 0 {
		return nil
	}

	return func() tea.Msg { return sent{did: m.sending[at].do(), key: key} }
}

// showLook shows what a look found. After one that failed, the board keeps what it knew.
func (m model) showLook(msg looked) (tea.Model, tea.Cmd) {
	m.looking, m.lost = false, msg.err

	var look tea.Cmd

	if m.changed {
		m.changed = false
		m, look = m.look()
	}

	if msg.err != nil {
		return m, look
	}

	m.now, m.seen, m.known, m.spin = msg.now, m.ticked, true, m.spin+1
	m.ends = book.Ends(m.now.Log)
	at := m.index()

	typing := m.search.typing

	was, had := m.selected()
	m = m.listed()
	if r, _ := m.selected(); r.key != m.key {
		left := m.unnoticed(m.moved) // the row that the person chose, where others left after it
		if had && left == nil {
			left = &was
		}

		m.selection = selection{left: left, moved: time.Now(), search: search{typing: typing}}
		if len(m.rows) > 0 {
			// The row went, so its place now holds the one that followed it.
			m.key = m.rows[min(at, len(m.rows)-1)].key
		}
	}

	m = m.keepTasks(was)

	if m.to != nil {
		m = m.sizeInput() // its session may ask something by now
	}

	if r, _ := m.selected(); m.sheet != reportSheet && !r.has(m.sheet) {
		m = m.closeSheet() // its session asks something, or went back to work
	}

	if typing && !m.search.on {
		m = m.refused("the text that you search is gone. ⏎ or esc gives you the keys back")
	}

	m, read := m.refresh()

	return m, tea.Batch(look, read)
}

// sizeInput gives the input as many lines as its words take, up to all between the head and the foot's other lines. Of
// more words than that, it shows those around the cursor. A question that the words would answer keeps most of that
// room.
func (m model) sizeInput() model {
	room := m.h - headRows - footRows
	if m.to != nil && slices.ContainsFunc(m.rows, func(r row) bool {
		return r.key == m.to.key && r.asks() == rex.Question
	}) {
		room /= 3
	}

	m.input.MaxHeight = max(1, room)
	m.input.SetWidth(m.w)
	m.input, _ = m.input.Update(nil) // which scrolls to the cursor

	return m
}

// status is what the board tells Rex of itself, so its tab shows that something waits.
func (m model) status() *tea.ProgramStatus {
	if m.ticked.Sub(m.seen) > late {
		return &tea.ProgramStatus{State: tea.ProgramStateError, App: kiln.App, Message: m.unseen()}
	}

	var waits []string

	for _, j := range m.now.Jobs {
		if j.Waits() {
			waits = append(waits, j.ID)
		}
	}

	for _, t := range m.now.Tabs {
		if t.Waits() {
			waits = append(waits, t.Name)
		}
	}

	if len(waits) == 0 {
		return &tea.ProgramStatus{State: tea.ProgramStateIdle, App: kiln.App}
	}

	return &tea.ProgramStatus{State: tea.ProgramStateBlocked, App: kiln.App, Kind: "question",
		Message: fmt.Sprintf("%d waiting: %s", len(waits), waits[0])}
}

// turn has the person read another sheet of the selected row, from its top. The diff opens with its panel of files.
func (m model) turn(to sheet) model {
	if m.sheet == reportSheet && m.shows() {
		_, from, _ := m.scrolled()
		m.behind = behind{shown: m.shown, from: from, held: m.held}
	}

	m.sheet, m.from, m.held = to, 0, false
	m.panel, m.search = panel{open: to == diffSheet}, search{}

	return m
}

// unseen says that the board shows what it last knew, and not what is so now, or "" where the two are the same.
func (m model) unseen() string {
	old := m.ticked.Sub(m.seen)
	why := "the next look has not ended yet"

	switch {
	case m.lost != nil:
		why = m.lost.Error()
	case old <= late:
		return ""
	}

	if !m.known {
		return "kiln has seen nothing yet: " + why
	}

	return fmt.Sprintf("all this is %s old: %s", shortDuration(old), why)
}

// wheel moves what is under the pointer by one line. A trackpad sends an event for each line that the fingers move by,
// and others for their drift to a side, which move nothing.
func (m model) wheel(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	var by int

	switch msg.Button {
	case tea.MouseWheelUp:
		by = -1
	case tea.MouseWheelDown:
		by = 1
	default:
		return m, nil
	}

	if m.overList(msg.X, msg.Y) {
		return m.move(by)
	}

	if _, over := m.overPanel(msg.X, msg.Y); over {
		return m.pickFile(m.panel.pick + by), nil
	}

	return m.scroll(by), nil
}

// clock is the time by the clock on the wall. Between two times from time.Now, Sub leaves out how long the
// laptop slept.
func clock() time.Time { return time.Now().Round(0) }

func newModel(ctx context.Context, repo Repo) model {
	input := textarea.New()
	input.Prompt, input.ShowLineNumbers, input.DynamicHeight = " ", false, true
	input.SetStyles(textarea.Styles{Cursor: input.Styles().Cursor,
		Focused: textarea.StyleState{Selection: lipgloss.NewStyle().Reverse(true)}})

	wanted := textinput.New()
	wanted.Prompt = ""
	wanted.SetStyles(textinput.Styles{Cursor: wanted.Styles().Cursor})

	opened := clock()

	return model{ctx: ctx, repo: repo, input: input, find: find{input: wanted}, theme: newTheme(true),
		ticked: opened, seen: opened,
		asides: map[string]aside{}, drafts: map[string]draft{}, sent: map[string]int{}, led: map[string]int{}}
}

// statusLine is what the status line of a job's session says, without lines that are empty. Claude Code draws none of
// those either. One that cannot be read leaves the task as it is, and the next second tries again.
func statusLine(repo Repo, id string) string {
	says, _ := repo.StatusLine(id)

	var lines []string

	for l := range strings.Lines(plain.Colored(says)) {
		if strings.TrimSpace(ansi.Strip(l)) != "" {
			lines = append(lines, strings.TrimRight(l, "\n"))
		}
	}

	return strings.Join(lines, "\n")
}
