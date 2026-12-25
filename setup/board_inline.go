package main

// Views in place of their block (docs/plan-ansichten.md, step 4.5d, way A). embed.js finds a
// brain-ansicht block in opencode's interface (code.language-brain-ansicht in
// [data-component="markdown-code"]) and asks the proxy (chat_proxy.go) what to show there:
//
//   - POST /__brain/board {session, text}: the text of the block as the page shows it. Whether it is
//     complete and valid decides what board_chat.go found in the event stream and checked – the
//     same result as the panel beside the chat (way B). Matched by the hash of the block; a block
//     whose text differs from the stream (protected values shown as they are) by its title, if only
//     one view of the chat has it.
//   - GET /__brain/board.js, /__brain/board.css: the renderer of the plugin opencode-ansichten, as
//     /board/ serves it to the window.
//
// The answer: state ok (with the page, message and number of the block, and what the device keeps
// of its form: the inputs and whether it was sent – a sent form stays locked after the page is
// loaded anew), invalid, wait (not complete or not checked yet) or off (no plugin). Nothing found means: wait – embed.js gives up
// after a while and leaves the block as it is.

import (
	"encoding/json"
	"net/http"
	"strings"
)

// boardInline: what is shown in place of a block.
type boardInline struct {
	State   string          `json:"state"` // ok · invalid · fixing (goes back to the model) · wait · off
	Message string          `json:"message,omitempty"`
	Index   int             `json:"index"`
	Board   json.RawMessage `json:"board,omitempty"`
	Own     bool            `json:"own,omitempty"`  // matched by title: the page's own text is drawn
	Form    *boardFormEntry `json:"form,omitempty"` // inputs kept and whether it was sent (board_chat_form.go)
}

// inlineView looks the block up among the views of the chat.
func (a *appServer) inlineView(session, text string) boardInline {
	if !a.base.boardInstalled() {
		return boardInline{State: "off"}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	hashes := map[string]bool{boardHash(text): true, boardHash(strings.TrimRight(text, "\n")): true,
		boardHash(strings.TrimSpace(text)): true}
	views := a.boardChat.views(session)
	pick := func(v boardChatView, own bool) boardInline {
		if !v.OK && v.Fixing {
			return boardInline{State: "fixing", Message: v.Message, Index: v.Index}
		}
		if !v.OK {
			return boardInline{State: "invalid", Message: v.Message, Index: v.Index}
		}
		return boardInline{State: "ok", Message: v.Message, Index: v.Index, Board: v.Board, Own: own, Form: v.Form}
	}
	for _, v := range views {
		if hashes[v.hash] {
			return pick(v, false)
		}
	}
	// The same block with other values (the stream has placeholders where the page shows the
	// protected values, or the other way round): by its title, if it is unique and the block complete.
	for reading := 0; reading <= boardMendExtra; reading++ {
		page := text
		if reading > 0 {
			var can bool
			if page, can = boardMend(text, reading); !can {
				continue
			}
		}
		title := boardTitle(page)
		if title == "" || !json.Valid([]byte(page)) {
			continue
		}
		var found []boardChatView
		for _, v := range views {
			if v.Title == title && (!v.OK || v.mended == reading) {
				found = append(found, v)
			}
		}
		if len(found) == 1 {
			r := pick(found[0], true)
			if r.State == "ok" {
				r.Board = json.RawMessage(strings.TrimSpace(page))
			}
			return r
		}
	}
	// Not (yet) known: the chat is followed from now on (the window does that when it shows it).
	if len(views) == 0 {
		a.boardChat.show(session)
	}
	return boardInline{State: "wait"}
}

// inlineBoard: the proxy's answer to embed.js.
func (p *chatProxy) inlineBoard(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "unbekannt", 405)
		return
	}
	var req struct {
		Session string `json:"session"`
		Text    string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, boardChatMax+16<<10)).Decode(&req); err != nil ||
		!sessionPattern.MatchString(req.Session) {
		http.Error(w, "unbekannt", 400)
		return
	}
	data, _ := json.Marshal(p.a.inlineView(req.Session, req.Text))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}
