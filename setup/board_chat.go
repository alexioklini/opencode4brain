package main

// Views in the chat (Ansichten im Chat, docs/plan-ansichten.md, step 4.5a, way B). The LLM gives a
// view as a code block with the language brain-ansicht in its answer, the rows in the block. The
// chat on the right is opencode's interface, so the window does not look into it; instead the app
// reads the background service's event stream – the same connection as the PII review
// (pii_review.go followEvents) – and keeps the text parts of the answers of the chats the window
// shows:
//
//   - a block counts when it is complete (opening and closing fence; while the answer streams a
//     closing fence counts only with the line break after it, or at the end of the part);
//   - it is checked by the plugin opencode-ansichten (boardCheck, the page with its rows) once per
//     version: the result is kept by the hash of the block;
//   - the result is kept per chat, message and number of the block in the message – a valid view with
//     its page, an invalid one with its title only – and the window is told (event "chatboards");
//   - a chat the window opens is looked through once over the service's message list.
//
// The window lists the views of the chat it shows (GET /api/chat/<id>/boards) and draws them in a
// panel beside the chat (ui/boardchat.js). Asking about a row of a table goes to the same chat
// (chat/ask), a source opens its file (chat/source). Forms and »Als Auswertung speichern« (step
// 4.5b/c): board_chat_form.go.
//
// Repair (canto-4 often writes a view that does not check, and does not check it itself): when a
// turn of the service ends (session.execution.*) and an answer streamed in it holds a view that
// does not check, the problems (code detail (place), at most 10) go back to the same chat as a
// synthetic message without description – opencode 2.4.4 gives it to the model as the user's
// input and does not show it in the chat (web interface: a synthetic message without description
// is left out). At most 3 rounds per answer the chain began with (the answer to a repair belongs to
// the same chain) and at most boardRepairHour per chat and hour; the window shows »Wird korrigiert
// …« meanwhile. A chain that ends with a view that checks replaces the broken ones. Only answers
// seen streaming are repaired, never one looked through later. Followed are the chats the window
// shows and the chats of brain-setup's own agent runs (metadata brainAgent): nobody watches those,
// and a form at their end (Nr. 12) has to be usable.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	boardChatEvent    = "chatboards" // to the window: {session}
	boardChatMax      = 200 << 10    // a block with its rows
	boardChatWatch    = 4            // chats followed at once (the window's newest)
	boardChatCache    = 256          // results kept by hash
	boardChatPerChat  = 50           // views kept per chat (the newest)
	boardChatScan     = 100          // answers looked through when a chat is opened
	boardChatAskMax   = 2000         // a question from a view
	boardRepairRounds = 3            // repairs per chain
	boardRepairIssues = 10           // problems named in one repair
	boardRepairHour   = 10           // repairs per chat and hour (a backstop)
	boardChatRuns     = 8            // agent runs followed at once
)

// boardChatView: one view of a chat as the window gets it.
type boardChatView struct {
	Message string          `json:"message"`
	Index   int             `json:"index"`
	Title   string          `json:"title"`
	OK      bool            `json:"ok"`
	Board   json.RawMessage `json:"board,omitempty"`
	Kind    string          `json:"kind,omitempty"`   // form · calc · data (boardKind)
	Fixing  bool            `json:"fixing,omitempty"` // does not check, a repair is on its way
	Form    *boardFormEntry `json:"form,omitempty"`   // what the window keeps of it (board_chat_form.go)
	order   int64
	hash    string
	issues  []boardIssue
	mended  int  // how its brackets were put right (board_mend.go)
	gone    bool // replaced by a repair that checks
}

// boardChatPart: one text part of an answer. ordinal: as the stream numbers it; -1 when it came
// from the message list. final: the part is complete (a fence at its very end counts).
type boardChatPart struct {
	ordinal int
	text    strings.Builder
	final   bool
}

type boardChatMsg struct {
	order int64
	parts []*boardChatPart
	// live: seen in the stream; ended: its turn is over; origin: the answer its repair chain began
	// with (empty: it began one); repaired: looked at for a repair.
	live, ended, repaired bool
	complete              bool // from the message list: the answer was complete
	origin                string
}

type boardChatSession struct {
	messages map[string]*boardChatMsg
	views    map[string]*boardChatView // message + "#" + index
	scanned  bool
	run      bool            // an agent run's chat, not shown by the window
	repairs  map[string]int  // rounds per chain
	fixing   map[string]bool // chains waiting for the answer to a repair
	awaiting string          // the chain the next answer belongs to
	sent     []int64         // when repairs were sent (the last hour)
}

type boardChatResult struct {
	ok     bool
	title  string
	issues []boardIssue
	kind   string
	board  string // the page as it is shown (its brackets put right, board_mend.go)
	mended int    // how
}

type boardChatKey struct {
	session, message string
	index            int
	order            int64
}

// boardChatAnswer: an answer of the service's message list.
type boardChatAnswer struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Time struct {
		Created   int64 `json:"created"`
		Completed int64 `json:"completed"`
	} `json:"time"`
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type boardChats struct {
	mu       sync.Mutex
	sessions map[string]*boardChatSession
	watched  []string
	cache    map[string]boardChatResult
	order    []string // hashes of the cache, oldest first
	inflight map[string][]boardChatKey
	pending  sync.WaitGroup
	sem      chan struct{}

	// check: the page through the plugin (errBoardMissing: no plugin, no view); fetch: the newest
	// answers of a chat; notify: tell the window; now: milliseconds.
	check  func(page []byte) (bool, []boardIssue, *boardInfo, error)
	fetch  func(session string) ([]boardChatAnswer, error)
	notify func(session string)
	now    func() int64
	// repair: a synthetic message to a chat (hidden from the user); isRun: whether a chat is one of
	// brain-setup's agent runs (nil: none followed); runs: what isRun said, by chat.
	repair func(session, text string) error
	isRun  func(session string) bool
	runs   map[string]bool
	runOrd []string
	asking map[string]bool

	forms boardForms // board_chat_form.go
}

func newBoardChats(a *appServer) *boardChats {
	c := &boardChats{sessions: map[string]*boardChatSession{}, cache: map[string]boardChatResult{},
		inflight: map[string][]boardChatKey{}, sem: make(chan struct{}, 2), runs: map[string]bool{}, asking: map[string]bool{}}
	c.now = func() int64 { return time.Now().UnixMilli() }
	if a != nil {
		c.check = func(page []byte) (bool, []boardIssue, *boardInfo, error) { return a.base.boardCheck(page, nil) }
		c.forms.dir = filepath.Join(a.base.base, "ansichten-chat")
		c.repair = func(session, text string) error {
			return a.base.oc("POST", "/api/session/"+url.PathEscape(session)+"/synthetic",
				map[string]any{"text": text, "delivery": "queue", "metadata": map[string]any{"brainAnsicht": "repair"}}, nil)
		}
		c.isRun = func(session string) bool {
			var s ocSession
			if a.base.oc("GET", "/api/session/"+url.PathEscape(session), nil, &s) != nil {
				return false
			}
			agent, _ := s.Metadata["brainAgent"].(string)
			return agent != ""
		}
		c.fetch = func(session string) ([]boardChatAnswer, error) {
			var list []boardChatAnswer
			err := a.base.oc("GET", "/api/session/"+url.PathEscape(session)+"/message?type=assistant&order=desc&limit="+
				strconv.Itoa(boardChatScan), nil, &list)
			return list, err
		}
		c.notify = func(session string) { a.broadcast(event{boardChatEvent, map[string]string{"session": session}}) }
	}
	return c
}

// ---- finding blocks ------------------------------------------------------------------------------

// boardBlocks: the complete brain-ansicht blocks of a text, their content without the fences. A
// closing fence counts with the line break after it; at the very end of the text only when final.
func boardBlocks(text string, final bool) []string {
	var out []string
	pos := 0
	for pos < len(text) {
		end := strings.IndexByte(text[pos:], '\n')
		if end < 0 {
			return out // the opening line is not complete yet
		}
		line := text[pos : pos+end]
		pos += end + 1
		n := fenceOpen(line)
		if n == 0 {
			continue
		}
		// The content up to a closing fence of at least as many backticks.
		start := pos
		for pos <= len(text) {
			e := strings.IndexByte(text[pos:], '\n')
			last := e < 0
			if last {
				e = len(text) - pos
			}
			l := text[pos : pos+e]
			if fenceClose(l, n) {
				if last && !final {
					return out
				}
				out = append(out, strings.TrimSuffix(text[start:pos], "\n"))
				pos += e
				if !last {
					pos++
				}
				break
			}
			if last {
				return out // not closed yet
			}
			pos += e + 1
		}
	}
	return out
}

// fenceOpen: the number of backticks of a line that opens a brain-ansicht block, else 0.
func fenceOpen(line string) int {
	l := strings.TrimRight(line, " \t\r")
	trimmed := strings.TrimLeft(l, " ")
	if len(l)-len(trimmed) > 3 {
		return 0
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == '`' {
		n++
	}
	if n < 3 || strings.TrimSpace(trimmed[n:]) != "brain-ansicht" {
		return 0
	}
	return n
}

func fenceClose(line string, n int) bool {
	l := strings.TrimRight(line, " \t\r")
	trimmed := strings.TrimLeft(l, " ")
	if len(l)-len(trimmed) > 3 || len(trimmed) < n {
		return false
	}
	return strings.Trim(trimmed, "`") == ""
}

// boardTitle: the title of a page, also of one that does not check (empty if there is none).
func boardTitle(block string) string {
	var p struct {
		Title any `json:"title"`
	}
	if json.Unmarshal([]byte(block), &p) != nil {
		return ""
	}
	s, _ := p.Title.(string)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 120 {
		s = string([]rune(s)[:119]) + "…"
	}
	return s
}

func boardHash(block string) string {
	sum := sha256.Sum256([]byte(block))
	return hex.EncodeToString(sum[:])
}

// ---- the chats the window shows --------------------------------------------------------------------

// show: the window shows this chat – followed from now on, and looked through once.
func (c *boardChats) show(session string) {
	c.mu.Lock()
	for i, s := range c.watched {
		if s == session {
			c.watched = append(c.watched[:i], c.watched[i+1:]...)
			break
		}
	}
	c.watched = append(c.watched, session)
	for len(c.watched) > boardChatWatch {
		if s := c.sessions[c.watched[0]]; s != nil && !s.run {
			delete(c.sessions, c.watched[0])
		}
		c.watched = c.watched[1:]
	}
	s := c.session(session)
	scan := !s.scanned
	s.scanned = true
	c.mu.Unlock()
	if scan {
		c.pending.Add(1)
		go func() {
			defer c.pending.Done()
			c.scanSession(session)
		}()
	}
}

// connected: the event stream (re)started – what came in between is looked up again.
func (c *boardChats) connected() {
	c.mu.Lock()
	list := append([]string{}, c.watched...)
	for _, id := range list {
		c.session(id).scanned = false
	}
	c.mu.Unlock()
	for _, id := range list {
		c.show(id)
	}
}

func (c *boardChats) session(id string) *boardChatSession {
	s := c.sessions[id]
	if s == nil {
		s = &boardChatSession{messages: map[string]*boardChatMsg{}, views: map[string]*boardChatView{},
			repairs: map[string]int{}, fixing: map[string]bool{}}
		c.sessions[id] = s
	}
	return s
}

// followed: the chat's state if it is followed – shown by the window, or an agent run (c.mu held).
func (c *boardChats) followed(id string) *boardChatSession {
	for _, s := range c.watched {
		if s == id {
			return c.session(id)
		}
	}
	if c.runs[id] {
		s := c.session(id)
		s.run = true
		return s
	}
	return nil
}

// followRun: an agent run's chat is followed from now on (c.mu held); the oldest beyond
// boardChatRuns is let go (its state stays while the window shows it).
func (c *boardChats) followRun(id string) {
	if c.runs[id] {
		return
	}
	c.runs[id] = true
	c.runOrd = append(c.runOrd, id)
	for len(c.runOrd) > boardChatRuns {
		old := c.runOrd[0]
		c.runOrd = c.runOrd[1:]
		delete(c.runs, old)
		if s := c.sessions[old]; s != nil {
			s.run = false
			if !contains(c.watched, old) {
				delete(c.sessions, old)
			}
		}
	}
}

// lookUp: whether an unknown chat is an agent run, asked of the service once, in the background.
func (c *boardChats) lookUp(id string) {
	if c.isRun == nil || id == "" {
		return
	}
	c.mu.Lock()
	known := c.runs[id] || c.asking[id] || contains(c.watched, id)
	if !known {
		if len(c.asking) > 500 {
			c.asking = map[string]bool{} // asked again if they come back
		}
		c.asking[id] = true
	}
	c.mu.Unlock()
	if known {
		return
	}
	c.pending.Add(1)
	go func() {
		defer c.pending.Done()
		if c.isRun(id) {
			c.mu.Lock()
			c.followRun(id)
			c.mu.Unlock()
		}
	}()
}

// scanSession: the newest answers of a chat from the service's message list.
func (c *boardChats) scanSession(session string) {
	if c.fetch == nil {
		return
	}
	list, err := c.fetch(session)
	if err != nil {
		c.mu.Lock()
		if s := c.sessions[session]; s != nil {
			s.scanned = false // tried again when the window asks next
		}
		c.mu.Unlock()
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.followed(session)
	if s == nil {
		return
	}
	for i := len(list) - 1; i >= 0; i-- { // newest first from the service
		m := list[i]
		if m.Type != "assistant" || m.ID == "" {
			continue
		}
		msg := s.messages[m.ID]
		if msg != nil && msg.streamed() {
			continue // the stream knows it better
		}
		msg = &boardChatMsg{order: m.Time.Created, complete: m.Time.Completed != 0}
		for _, part := range m.Content {
			if part.Type == "text" {
				p := &boardChatPart{ordinal: -1, final: m.Time.Completed != 0}
				p.text.WriteString(part.Text)
				msg.parts = append(msg.parts, p)
			}
		}
		if msg.order == 0 {
			msg.order = c.now()
		}
		s.messages[m.ID] = msg
		c.find(session, m.ID, msg)
	}
	c.updateOpen(session, s)
}

func (m *boardChatMsg) streamed() bool {
	for _, p := range m.parts {
		if p.ordinal >= 0 {
			return true
		}
	}
	return false
}

// ---- the event stream ------------------------------------------------------------------------------

// boardChatWanted: a line of the stream that may change an answer's text, or starts or ends a turn.
func boardChatWanted(line []byte) bool {
	return bytes.Contains(line, []byte(`"session.text.`)) || bytes.Contains(line, []byte(`"session.message.content.updated"`)) ||
		bytes.Contains(line, []byte(`"session.execution.`))
}

// event takes one line of the stream (its JSON after »data:«).
func (c *boardChats) event(data []byte) {
	var ev struct {
		Type string `json:"type"`
		Data struct {
			SessionID string `json:"sessionID"`
			Assistant string `json:"assistantMessageID"`
			MessageID string `json:"messageID"`
			Ordinal   int    `json:"ordinal"`
			Delta     string `json:"delta"`
			Text      string `json:"text"`
			Content   []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &ev) != nil {
		return
	}
	d := ev.Data
	if strings.HasPrefix(ev.Type, "session.execution.") {
		if ev.Type == "session.execution.started" {
			c.lookUp(d.SessionID) // an agent run's chat is followed before its answer streams
		} else {
			c.turnEnded(d.SessionID)
		}
		return
	}
	c.mu.Lock()
	s := c.followed(d.SessionID)
	c.mu.Unlock()
	if s == nil {
		c.lookUp(d.SessionID)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if s = c.followed(d.SessionID); s == nil {
		return
	}
	id := d.Assistant
	if id == "" {
		id = d.MessageID
	}
	if id == "" {
		return
	}
	msg := s.messages[id]
	if msg == nil {
		msg = &boardChatMsg{order: c.now()}
		// The answer to a repair belongs to its chain.
		msg.origin, s.awaiting = s.awaiting, ""
		s.messages[id] = msg
	}
	msg.live = true
	part := func() *boardChatPart {
		for _, p := range msg.parts {
			if p.ordinal == d.Ordinal {
				return p
			}
		}
		return nil
	}
	switch ev.Type {
	case "session.text.started":
		if part() == nil {
			msg.parts = append(msg.parts, &boardChatPart{ordinal: d.Ordinal})
		}
	case "session.text.delta":
		p := part()
		if p == nil || p.final {
			return // its start was not seen: the end brings the whole text
		}
		p.text.WriteString(d.Delta)
		// Only a line break right after a fence can complete a block.
		if !strings.Contains(d.Delta, "\n") {
			return
		}
		text := p.text.String()
		tail := text[max(0, len(text)-len(d.Delta)-16):]
		if !strings.Contains(tail, "```") || !strings.Contains(text, "brain-ansicht") {
			return
		}
		c.find(d.SessionID, id, msg)
	case "session.text.ended":
		p := part()
		if p == nil {
			// Begun before the chat was looked through: the part the list had still open.
			for _, x := range msg.parts {
				if x.ordinal < 0 && !x.final {
					p = x
					break
				}
			}
			if p == nil {
				p = &boardChatPart{}
				msg.parts = append(msg.parts, p)
			}
			p.ordinal = d.Ordinal
		}
		p.text.Reset()
		p.text.WriteString(d.Text)
		p.final = true
		c.find(d.SessionID, id, msg)
	case "session.message.content.updated":
		msg.parts = nil
		n := 0
		for _, x := range d.Content {
			if x.Type == "text" {
				p := &boardChatPart{ordinal: n, final: true}
				p.text.WriteString(x.Text)
				msg.parts = append(msg.parts, p)
				n++
			}
		}
		c.find(d.SessionID, id, msg)
	}
}

// ---- repair --------------------------------------------------------------------------------------

// turnEnded: a turn of a chat is over (succeeded, failed or stopped): the answers streamed so far
// are complete; a repair that got no answer in it stops waiting; broken views are repaired.
func (c *boardChats) turnEnded(session string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.followed(session)
	if s == nil {
		return
	}
	for _, m := range s.messages {
		if m.live {
			m.ended = true
		}
	}
	changed := false
	if s.awaiting != "" {
		s.fixing[s.awaiting] = false
		s.awaiting = ""
		changed = true
	}
	if c.repairs(session, s) || changed {
		c.tell(session)
	}
	c.updateOpen(session, s)
}

func (m *boardChatMsg) chain(id string) string {
	if m != nil && m.origin != "" {
		return m.origin
	}
	return id
}

// budget: a repair may go to this chat now (fewer than boardRepairHour in the last hour).
func (c *boardChats) budget(s *boardChatSession) bool {
	now := c.now()
	keep := s.sent[:0]
	for _, t := range s.sent {
		if now-t < int64(time.Hour/time.Millisecond) {
			keep = append(keep, t)
		}
	}
	s.sent = keep
	return len(s.sent) < boardRepairHour
}

// checking: a block of the answer is still being checked (c.mu held).
func (c *boardChats) checking(session, message string) bool {
	for _, keys := range c.inflight {
		for _, k := range keys {
			if k.session == session && k.message == message {
				return true
			}
		}
	}
	return false
}

// repairs looks at every answer of the chat whose turn is over and that was not looked at yet: its
// broken views go back to the model, or its chain ends (c.mu held). true: the window's list changed.
func (c *boardChats) repairs(session string, s *boardChatSession) bool {
	changed := false
	for id, m := range s.messages {
		if !m.live || !m.ended || m.repaired || c.checking(session, id) {
			continue
		}
		m.repaired = true
		origin := m.chain(id)
		var good bool
		var bad []*boardChatView
		for _, v := range s.views {
			if v.Message != id || v.gone {
				continue
			}
			if v.OK {
				good = true
			} else if len(v.issues) > 0 {
				bad = append(bad, v)
			}
		}
		if len(bad) == 0 {
			// The chain ends: with a view that checks, it replaces the broken ones before it.
			if s.fixing[origin] {
				s.fixing[origin] = false
				changed = true
			}
			if good && m.origin != "" {
				for _, v := range s.views {
					if !v.OK && !v.gone && s.messages[v.Message].chain(v.Message) == origin && v.Message != id {
						v.gone = true
						changed = true
					}
				}
			}
			continue
		}
		if c.repair == nil || s.repairs[origin] >= boardRepairRounds || !c.budget(s) {
			if s.fixing[origin] {
				s.fixing[origin] = false
			}
			changed = true // »Wird korrigiert …« becomes »Kann nicht angezeigt werden«
			continue
		}
		sort.Slice(bad, func(i, j int) bool { return bad[i].Index < bad[j].Index })
		s.repairs[origin]++
		s.fixing[origin] = true
		s.awaiting = origin
		s.sent = append(s.sent, c.now())
		text := repairText(bad, s.repairs[origin])
		c.pending.Add(1)
		go func() {
			defer c.pending.Done()
			if err := c.repair(session, text); err != nil {
				c.mu.Lock()
				if s.awaiting == origin {
					s.awaiting = ""
				}
				s.fixing[origin] = false
				c.mu.Unlock()
				c.tell(session)
			}
		}()
		changed = true
	}
	return changed
}

// repairText: what the model is told – the broken views with their problems (at most
// boardRepairIssues in all), in the language of the skill.
func repairText(bad []*boardChatView, round int) string {
	var b strings.Builder
	b.WriteString("The view")
	if len(bad) > 1 {
		b.WriteString("s")
	}
	b.WriteString(" (brain-ansicht) in your last answer cannot be shown. Fix these problems and give the whole view again as a brain-ansicht block (round " +
		strconv.Itoa(round) + " of " + strconv.Itoa(boardRepairRounds) + "; do not mention this to the user):\n")
	n := 0
	for _, v := range bad {
		title := v.Title
		if title == "" {
			title = "block " + strconv.Itoa(v.Index+1)
		}
		b.WriteString("\n" + title + ":\n")
		for _, p := range v.issues {
			if n == boardRepairIssues {
				b.WriteString("- …\n")
				break
			}
			b.WriteString("- " + truncate(p.String(), 300) + "\n")
			n++
		}
	}
	return b.String()
}

// fixingView: a broken view a repair is on its way for, or will be (c.mu held).
func (c *boardChats) fixingView(s *boardChatSession, v *boardChatView) bool {
	if v.OK || len(v.issues) == 0 {
		return false
	}
	m := s.messages[v.Message]
	origin := m.chain(v.Message)
	if s.fixing[origin] {
		return true
	}
	return m != nil && m.live && !m.repaired && c.repair != nil && s.repairs[origin] < boardRepairRounds && len(s.sent) < boardRepairHour
}

// find: the complete blocks of an answer, each checked once per version (c.mu held).
func (c *boardChats) find(session, message string, msg *boardChatMsg) {
	s := c.sessions[session]
	if s == nil {
		return
	}
	index, changed := 0, false
	defer func() {
		if changed {
			c.tell(session)
		}
	}()
	for _, p := range msg.parts {
		text := p.text.String()
		if !strings.Contains(text, "brain-ansicht") {
			continue
		}
		for _, block := range boardBlocks(text, p.final) {
			key := boardChatKey{session, message, index, msg.order}
			index++
			hash := boardHash(block)
			if v := s.views[viewKey(message, key.index)]; v != nil && v.hash == hash {
				continue
			}
			if len(block) > boardChatMax {
				c.cacheResult(hash, boardChatResult{ok: false, title: boardTitle(block),
					issues: []boardIssue{{Code: "too-large", Detail: "over 200 KB – show fewer rows"}}})
			}
			if r, ok := c.cache[hash]; ok {
				changed = c.setView(key, hash, r) || changed
				continue
			}
			if waiting, ok := c.inflight[hash]; ok {
				c.inflight[hash] = append(waiting, key)
				continue
			}
			c.inflight[hash] = []boardChatKey{key}
			c.pending.Add(1)
			go c.checkBlock(hash, block)
		}
	}
}

func viewKey(message string, index int) string { return message + "#" + strconv.Itoa(index) }

// checkBlock checks one version of a block and passes the result to every view waiting for it.
func (c *boardChats) checkBlock(hash, block string) {
	defer c.pending.Done()
	mended := 0
	c.sem <- struct{}{}
	ok, issues, info, err := c.check([]byte(block))
	if !ok && err == nil {
		// only its brackets wrong: put right here instead of having the model write it again
		for _, reading := range []int{boardMendMissing, boardMendExtra} {
			if text, can := boardMend(block, reading); can {
				if ok2, _, info2, err2 := c.check([]byte(text)); ok2 && err2 == nil {
					ok, issues, info, block, mended = true, nil, info2, text, reading
					break
				}
			}
		}
	}
	<-c.sem
	r := boardChatResult{ok: ok && err == nil && json.Valid([]byte(block)), title: boardTitle(block), issues: issues, kind: boardKind(info), board: block, mended: mended}
	if !r.ok && err == nil && len(r.issues) == 0 {
		r.issues = []boardIssue{{Code: "invalid-json"}}
	}
	c.mu.Lock()
	keys := c.inflight[hash]
	delete(c.inflight, hash)
	if errors.Is(err, errBoardMissing) {
		c.mu.Unlock()
		return // no plugin: no view at all
	}
	if err == nil {
		c.cacheResult(hash, r)
	}
	var told []string
	for _, k := range keys {
		if c.setView(k, hash, r) && !contains(told, k.session) {
			told = append(told, k.session)
		}
	}
	for _, id := range told {
		if s := c.followed(id); s != nil {
			c.repairs(id, s)
			c.updateOpen(id, s)
		}
	}
	c.mu.Unlock()
	for _, s := range told {
		c.tell(s)
	}
}

// tell: the window learns that a chat's views changed (in the background: callers may hold c.mu).
func (c *boardChats) tell(session string) {
	if c.notify == nil {
		return
	}
	c.pending.Add(1)
	go func() {
		defer c.pending.Done()
		c.notify(session)
	}()
}

func (c *boardChats) cacheResult(hash string, r boardChatResult) {
	if _, ok := c.cache[hash]; !ok {
		c.order = append(c.order, hash)
	}
	c.cache[hash] = r
	for len(c.order) > boardChatCache {
		delete(c.cache, c.order[0])
		c.order = c.order[1:]
	}
}

// setView keeps the result for one view of a followed chat (c.mu held); false if the chat is not
// followed any more.
func (c *boardChats) setView(k boardChatKey, hash string, r boardChatResult) bool {
	s := c.followed(k.session)
	if s == nil {
		return false
	}
	v := &boardChatView{Message: k.message, Index: k.index, Title: r.title, OK: r.ok, order: k.order, hash: hash,
		issues: r.issues, mended: r.mended}
	if r.ok {
		v.Kind = r.kind
		v.Board = json.RawMessage(r.board)
	}
	s.views[viewKey(k.message, k.index)] = v
	if len(s.views) > boardChatPerChat {
		list := c.sorted(s)
		for _, old := range list[:len(list)-boardChatPerChat] {
			delete(s.views, viewKey(old.Message, old.Index))
		}
	}
	return true
}

func (c *boardChats) sorted(s *boardChatSession) []*boardChatView {
	list := make([]*boardChatView, 0, len(s.views))
	for _, v := range s.views {
		list = append(list, v)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].order != list[j].order {
			return list[i].order < list[j].order
		}
		if list[i].Message != list[j].Message {
			return list[i].Message < list[j].Message
		}
		return list[i].Index < list[j].Index
	})
	return list
}

// views: the views of a chat, oldest first; the window shows the newest.
func (c *boardChats) views(session string) []boardChatView {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []boardChatView{}
	s := c.sessions[session]
	if s == nil {
		return out
	}
	file := c.forms.get(session)
	for _, v := range c.sorted(s) {
		if v.gone {
			continue
		}
		x := *v
		x.Fixing = c.fixingView(s, v)
		if file != nil && v.OK {
			if f := file.Views[viewKey(v.Message, v.Index)]; f != nil {
				kept := *f
				x.Form = &kept
			}
		}
		out = append(out, x)
	}
	return out
}

// boardKind: what a view that checks is for – form: it has closing buttons (the user sends it);
// calc: inputs without them; data: datasets without inputs (it can be kept as an evaluation).
func boardKind(info *boardInfo) string {
	if info == nil {
		return ""
	}
	kinds := map[string]bool{}
	for _, t := range info.Types {
		kinds[t] = true
	}
	switch {
	case kinds["buttons"] || kinds["button"]:
		return "form"
	case kinds["input"] || kinds["edittable"] || kinds["checklist"]:
		return "calc"
	case len(info.Datasets) > 0:
		return "data"
	}
	return ""
}

// ---- the window's calls ----------------------------------------------------------------------------

// chatBoards: GET /api/chat/<session>/boards – the views of the chat shown; the chat is followed.
func (a *appServer) chatBoards(w http.ResponseWriter, session string) {
	if !sessionPattern.MatchString(session) {
		fail(w, 400, "unbekannt")
		return
	}
	if !a.base.boardInstalled() {
		answer(w, 200, map[string]any{"installed": false, "boards": []boardChatView{}})
		return
	}
	a.boardChat.show(session)
	answer(w, 200, map[string]any{"installed": true, "boards": a.boardChat.views(session)})
}

// chatAsk: a row of a table asks – the question goes to the same chat as a message of the user.
func (a *appServer) chatAsk(w http.ResponseWriter, session, text string) {
	text = strings.TrimSpace(text)
	if !sessionPattern.MatchString(session) || text == "" {
		fail(w, 400, "unbekannt")
		return
	}
	if utf8.RuneCountInString(text) > boardChatAskMax {
		text = string([]rune(text)[:boardChatAskMax])
	}
	if err := a.base.oc("POST", "/api/session/"+url.PathEscape(session)+"/prompt", map[string]any{"text": text, "delivery": "queue"}, nil); err != nil {
		fail(w, 500, err.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

// boardOpenTypes: documents a source opens in the program the system has for them; any other file
// (a program, a script) is only shown in its folder.
var boardOpenTypes = map[string]bool{".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true,
	".pptx": true, ".odt": true, ".ods": true, ".odp": true, ".rtf": true, ".txt": true, ".md": true, ".csv": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".tif": true, ".tiff": true, ".eml": true, ".msg": true,
	".pages": true, ".numbers": true, ".key": true}

var errSourceGone = errors.New("Die Datei ist gerade nicht erreichbar.")

// chatSource: a source of a view opens its file – a path relative to the chat's folder, absolute, or
// file://. The path comes from the model: only documents open, anything else is shown in its folder.
// A mail or appointment (brain-mail:…) opens in the user's mail program.
func (a *appServer) chatSource(w http.ResponseWriter, session, doc string) {
	e := a.base
	doc = strings.TrimSpace(doc)
	if !sessionPattern.MatchString(session) || doc == "" || strings.ContainsAny(doc, "\x00\r\n") {
		fail(w, 400, "unbekannt")
		return
	}
	if isMailLink(doc) { // a cell of a column of type mail or termin (mail_zeigen.go)
		if err := showMailItem(e, doc); err != nil {
			fail(w, 422, err.Error())
			return
		}
		answer(w, 200, map[string]bool{"ok": true})
		return
	}
	path, err := a.sourcePath(session, doc)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	if boardOpenTypes[strings.ToLower(filepath.Ext(path))] {
		err = e.openURL(fileURI(path))
	} else {
		err = e.revealFile(path)
	}
	if err != nil {
		fail(w, 500, errSourceGone.Error())
		return
	}
	answer(w, 200, map[string]bool{"ok": true})
}

func (a *appServer) sourcePath(session, doc string) (string, error) {
	e := a.base
	path := doc
	switch {
	case strings.HasPrefix(path, "file://"):
		path = fileURLPath(path)
	case strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`):
		path = filepath.Join(e.home, path[2:])
	case strings.Contains(path, "://"):
		return "", errSourceGone
	}
	if !filepath.IsAbs(path) {
		var s ocSession
		if e.oc("GET", "/api/session/"+url.PathEscape(session), nil, &s) != nil || s.dir() == "" {
			return "", errSourceGone
		}
		path = filepath.Join(s.dir(), path)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errSourceGone
	}
	return filepath.Clean(path), nil
}
