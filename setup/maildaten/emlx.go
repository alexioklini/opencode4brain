package maildaten

// One message from its .emlx file. The format (Library of Congress, fdd000615 »Apple Mail
// emlx«; jwz.org/blog/2005/07/emlx-flags): a first line with the length in bytes of the message,
// the message itself (RFC 5322 with MIME), then a property list (flags, dates) this package does
// not need. A .partial.emlx has the bodies of large attachments cut out (their part keeps its
// headers, with X-Apple-Content-Length the size); Mail keeps those under …/Attachments/<ROWID>/
// <part>/<file name> next to the Messages folder.
//
// Where the file lies: …/<mailbox>.mbox/<store UUID>/Data/<d…>/Messages/<ROWID>.emlx, with one
// folder per digit of ROWID/1000 in reverse order (ROWID 258226 → Data/8/5/2/Messages, 5515 →
// Data/5/Messages, below 1000 → Data/Messages; claudskills.com »apple-mail-query«). Older layouts
// keep Messages directly in the .mbox; when the computed place is empty the mailbox's folder is
// searched – only that mailbox's, never the rest of ~/Library/Mail.

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Message: one mail as `mail lesen` needs it. Text is cut at the limit asked for (plus a little,
// brain-mail cuts at a word end); Zeichen is the length of the whole text.
type Message struct {
	Datum    int64        `json:"datum"`
	Von      string       `json:"von"`
	Betreff  string       `json:"betreff"`
	An       []string     `json:"an,omitempty"`
	Cc       []string     `json:"cc,omitempty"`
	Text     string       `json:"text"`
	Zeichen  int          `json:"zeichen"`
	Anhaenge []Attachment `json:"anhaenge,omitempty"`
	// Kennung: the Message-ID header – Mail opens the message by it (message://, brain-mail zeigen)
	Kennung string `json:"kennung,omitempty"`
}

type Attachment struct {
	Name    string `json:"name"`
	Groesse int64  `json:"groesse,omitempty"`
}

// maxFile: an .emlx larger than this is not read (a mail of 200 MB is an attachment, and the
// attachment is fetched on its own).
const maxFile = 256 << 20

// Read: the message ref names, its text cut after maxChars (+200) characters.
func (lib *Library) Read(ref Ref, maxChars int) (Message, error) {
	var m Message
	ix, err := lib.openIndex()
	if err != nil {
		return m, err
	}
	defer ix.close()
	box, date, err := ix.locate(ref)
	if err != nil {
		return m, err
	}
	to, cc := ix.recipientsOf(ref.Nr)
	file, err := findEmlx(ix.dir(box), ref.Nr)
	if err != nil {
		return m, err
	}
	p, err := parseEmlxFile(file)
	if err != nil {
		return m, err
	}
	m = Message{Datum: date, Von: clean(p.from), Betreff: clean(p.subject), An: to, Cc: cc, Kennung: p.messageID}
	if len(m.An) == 0 && len(m.Cc) == 0 {
		m.An, m.Cc = p.to, p.cc
	}
	text := p.text
	m.Zeichen = utf8.RuneCountInString(text)
	if limit := maxChars + 200; maxChars > 0 && m.Zeichen > limit {
		text = string([]rune(text)[:limit])
	}
	m.Text = text
	for _, a := range p.parts {
		size := a.size
		if size == 0 {
			size = int64(len(a.body))
		}
		m.Anhaenge = append(m.Anhaenge, Attachment{Name: clean(a.name), Groesse: size})
	}
	return m, nil
}

// AttachmentData: attachment nr (from 1, as Read lists them) with its name and content.
func (lib *Library) AttachmentData(ref Ref, nr int) (string, []byte, error) {
	ix, err := lib.openIndex()
	if err != nil {
		return "", nil, err
	}
	defer ix.close()
	box, _, err := ix.locate(ref)
	if err != nil {
		return "", nil, err
	}
	file, err := findEmlx(ix.dir(box), ref.Nr)
	if err != nil {
		return "", nil, err
	}
	p, err := parseEmlxFile(file)
	if err != nil {
		return "", nil, err
	}
	if nr < 1 || nr > len(p.parts) {
		return "", nil, fmt.Errorf("%w: Anhang %d", ErrNotFound, nr)
	}
	a := p.parts[nr-1]
	if !a.cut {
		return a.name, a.body, nil
	}
	// a .partial.emlx: the content lies next to the Messages folder
	data, err := cutAttachment(filepath.Dir(filepath.Dir(file)), ref.Nr, a.name)
	return a.name, data, err
}

func cutAttachment(dataDir string, nr int64, name string) ([]byte, error) {
	root := filepath.Join(dataDir, "Attachments", strconv.FormatInt(nr, 10))
	var found string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == filepath.Base(name) {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	if found == "" {
		return nil, fmt.Errorf("%w: Anhang ist nicht auf diesem Mac geladen", ErrNotFound)
	}
	return os.ReadFile(found)
}

// digitDirs: ROWID 258226 → 8/5/2.
func digitDirs(nr int64) string {
	k := strconv.FormatInt(nr/1000, 10)
	if nr < 1000 {
		return ""
	}
	parts := make([]string, len(k))
	for i := range k {
		parts[i] = string(k[len(k)-1-i])
	}
	return filepath.Join(parts...)
}

// findEmlx: <nr>.emlx or <nr>.partial.emlx in the mailbox's folder.
func findEmlx(mbox string, nr int64) (string, error) {
	names := []string{strconv.FormatInt(nr, 10) + ".emlx", strconv.FormatInt(nr, 10) + ".partial.emlx"}
	var dirs []string
	if stores, _ := filepath.Glob(filepath.Join(mbox, "*", "Data")); len(stores) > 0 {
		for _, s := range stores {
			dirs = append(dirs, filepath.Join(s, digitDirs(nr), "Messages"))
		}
	}
	dirs = append(dirs, filepath.Join(mbox, "Data", digitDirs(nr), "Messages"), filepath.Join(mbox, "Messages"))
	for _, d := range dirs {
		for _, n := range names {
			if p := filepath.Join(d, n); fileExists(p) {
				return p, nil
			}
		}
	}
	if _, err := os.Stat(mbox); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return "", ErrNoAccess
		}
		return "", fmt.Errorf("%w: Ordner nicht auf diesem Mac", ErrNotFound)
	}
	// another layout: search this mailbox alone (not its sub-mailboxes)
	var found string
	filepath.WalkDir(mbox, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && p != mbox && strings.HasSuffix(d.Name(), ".mbox") {
			return fs.SkipDir
		}
		if !d.IsDir() && (d.Name() == names[0] || d.Name() == names[1]) {
			found = p
			return fs.SkipAll
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("%w: Mail ist nicht auf diesem Mac geladen", ErrNotFound)
	}
	return found, nil
}

// ---- parsing ---------------------------------------------------------------------------------------

type part struct {
	name string
	body []byte
	size int64 // X-Apple-Content-Length of a part cut out of a .partial.emlx
	cut  bool
}

type parsed struct {
	from, subject string
	messageID     string
	to, cc        []string
	text          string
	parts         []part
}

func parseEmlxFile(path string) (parsed, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return parsed{}, ErrNoAccess
		}
		return parsed{}, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	defer f.Close()
	return parseEmlx(io.LimitReader(f, maxFile))
}

// parseEmlx: the length line, the message, the property list after it (ignored).
func parseEmlx(r io.Reader) (parsed, error) {
	br := bufio.NewReader(r)
	line, err := br.ReadString('\n')
	if err != nil {
		return parsed{}, fmt.Errorf("%w: keine Länge", ErrUnreadable)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(line), 10, 64)
	if err != nil || n < 0 || n > maxFile {
		return parsed{}, fmt.Errorf("%w: keine Länge", ErrUnreadable)
	}
	msg, err := mail.ReadMessage(io.LimitReader(br, n))
	if err != nil {
		return parsed{}, fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	var p parsed
	p.from = decodeHeader(msg.Header.Get("From"))
	if a, err := mailParser.Parse(msg.Header.Get("From")); err == nil {
		p.from = senderText(a.Name, a.Address)
	}
	p.subject = decodeHeader(msg.Header.Get("Subject"))
	p.messageID = strings.TrimSpace(msg.Header.Get("Message-Id"))
	p.to = addresses(msg.Header.Get("To"))
	p.cc = addresses(msg.Header.Get("Cc"))
	var plain, htmlText []string
	walk(textproto(msg.Header), msg.Body, &plain, &htmlText, &p.parts, 0)
	switch {
	case len(plain) > 0:
		p.text = strings.Join(plain, "\n\n")
	case len(htmlText) > 0:
		p.text = strings.Join(htmlText, "\n\n")
	}
	p.text = strings.TrimSpace(p.text)
	return p, nil
}

var mailParser = &mail.AddressParser{WordDecoder: wordDecoder}

func addresses(h string) []string {
	if strings.TrimSpace(h) == "" {
		return nil
	}
	list, err := mailParser.ParseList(h)
	if err != nil {
		return []string{clean(decodeHeader(h))}
	}
	var out []string
	for _, a := range list {
		out = append(out, clean(a.Address))
	}
	return out
}

// header: what walk needs of a part's headers (mail.Header and textproto.MIMEHeader alike).
type header interface{ Get(string) string }

type textproto mail.Header

func (h textproto) Get(k string) string { return mail.Header(h).Get(k) }

// walk: text/plain and text/html parts that are no attachment become text; every part with a
// file name or »attachment« becomes an attachment. multipart/alternative: the text of each
// alternative is taken only once (plain wins over html in parseEmlx).
func walk(h header, body io.Reader, plain, htmlText *[]string, parts *[]part, depth int) {
	if depth > 20 {
		return
	}
	ctype, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		ctype, params = "text/plain", map[string]string{}
	}
	if strings.HasPrefix(ctype, "multipart/") && params["boundary"] != "" {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextRawPart()
			if err != nil {
				return
			}
			walk(p.Header, p, plain, htmlText, parts, depth+1)
		}
	}
	disp, dparams, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	name := dparams["filename"]
	if name == "" {
		name = params["name"]
	}
	name = decodeHeader(name)
	data, _ := io.ReadAll(io.LimitReader(body, maxFile))
	data = decodeTransfer(h.Get("Content-Transfer-Encoding"), data)
	isAttachment := disp == "attachment" || (name != "" && !strings.HasPrefix(ctype, "text/")) ||
		(name != "" && disp != "inline")
	if ctype == "message/rfc822" && !isAttachment {
		isAttachment, name = true, "Nachricht.eml"
	}
	if isAttachment {
		if name == "" {
			name = "Anhang"
		}
		a := part{name: name, body: data}
		if v := h.Get("X-Apple-Content-Length"); v != "" {
			if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
				a.size, a.cut = n, len(data) == 0
			}
		}
		*parts = append(*parts, a)
		return
	}
	switch ctype {
	case "text/plain":
		*plain = append(*plain, toUTF8(params["charset"], data))
	case "text/html":
		*htmlText = append(*htmlText, htmlToText(toUTF8(params["charset"], data)))
	}
}

func decodeTransfer(enc string, data []byte) []byte {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "base64":
		clean := bytes.Map(func(r rune) rune {
			if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, data)
		out := make([]byte, base64.StdEncoding.DecodedLen(len(clean)))
		n, err := base64.StdEncoding.Decode(out, clean)
		if err != nil {
			if n2, err2 := base64.RawStdEncoding.Decode(out, bytes.TrimRight(clean, "=")); err2 == nil {
				return out[:n2]
			}
		}
		return out[:n]
	case "quoted-printable":
		out, err := io.ReadAll(quotedprintable.NewReader(bytes.NewReader(data)))
		if err != nil && len(out) == 0 {
			return data
		}
		return out
	}
	return data
}

// ---- charsets ------------------------------------------------------------------------------------

// windows1252: the characters of 0x80–0x9f where Windows-1252 differs from Latin-1.
var windows1252 = [32]rune{0x20ac, 0x81, 0x201a, 0x192, 0x201e, 0x2026, 0x2020, 0x2021, 0x2c6, 0x2030, 0x160, 0x2039, 0x152, 0x8d, 0x17d, 0x8f,
	0x90, 0x2018, 0x2019, 0x201c, 0x201d, 0x2022, 0x2013, 0x2014, 0x2dc, 0x2122, 0x161, 0x203a, 0x153, 0x9d, 0x17e, 0x178}

// toUTF8: UTF-8, ASCII, Latin-1/-15 and Windows-1252 exactly; anything else as UTF-8 where it is
// valid (most mails are UTF-8 today), the rest replaced.
func toUTF8(charset string, data []byte) string {
	switch strings.ToLower(strings.Trim(strings.TrimSpace(charset), `"`)) {
	case "iso-8859-1", "iso8859-1", "latin1", "iso-8859-15", "windows-1252", "cp1252", "us-ascii", "ascii":
		if utf8.Valid(data) && !bytes.ContainsFunc(data, func(r rune) bool { return r >= 0x80 }) {
			return string(data)
		}
		var b strings.Builder
		for _, c := range data {
			switch {
			case c >= 0x80 && c < 0xa0:
				b.WriteRune(windows1252[c-0x80])
			case c == 0xa4 && strings.Contains(strings.ToLower(charset), "15"):
				b.WriteRune(0x20ac)
			default:
				b.WriteRune(rune(c))
			}
		}
		return b.String()
	}
	return strings.ToValidUTF8(string(data), "�")
}

var wordDecoder = &mime.WordDecoder{CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
	data, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	return strings.NewReader(toUTF8(charset, data)), nil
}}

func decodeHeader(s string) string {
	if out, err := wordDecoder.DecodeHeader(s); err == nil {
		return strings.TrimSpace(out)
	}
	return strings.TrimSpace(s)
}

// ---- html ------------------------------------------------------------------------------------------

var (
	htmlDrop  = regexp.MustCompile(`(?is)<(script|style|head)\b.*?</(script|style|head)\s*>`)
	htmlBreak = regexp.MustCompile(`(?i)<\s*(br|/p|/div|/tr|/li|/h[1-6]|p|div|tr|li|h[1-6])\b[^>]*>`)
	htmlTag   = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlBlank = regexp.MustCompile(`\n[ \t]*\n([ \t]*\n)+`)
)

func htmlToText(s string) string {
	s = htmlDrop.ReplaceAllString(s, "")
	s = htmlBreak.ReplaceAllString(s, "\n")
	s = htmlTag.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = strings.ReplaceAll(s, "\r", "")
	return strings.TrimSpace(htmlBlank.ReplaceAllString(s, "\n\n"))
}
