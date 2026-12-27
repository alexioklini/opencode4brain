package main

// A second reading. The text recognition misses a word now and then that stands plainly on the screen:
// »Quellen« in tiefe-kompakt on win-test, Beta 311 and twice in Beta 316 – the same picture moved by
// three pixels is read. So when an expected word was not found in its time, the page is moved by one
// notch of the mouse wheel and read anew, twice at most; then the step fails as before. A word counts
// only when it is read whole and as written, and only when it stood on the screen in the first picture:
// between two lines that were read there. Checks that something is not there never come here.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const rereads = 2

// mayReread: not in menus and popovers (they close when the page moves), not for a step whose text may be
// missing, not in the list on the left (the wheel moves the page).
func mayReread(s map[string]any) bool {
	for _, k := range []string{"optional", "neu", "merke", "linkes", "doppelt"} {
		if flag1(s, k) {
			return false
		}
	}
	_, opens := s["oeffnet"]
	return !opens && num(s, "nr", 0) == 0 && !strings.EqualFold(str(s, "rolle"), "auswahl")
}

func overlaps(a, b textBox) bool { return a.X < b.X+b.Width && b.X < a.X+a.Width }

// stoodBefore: b, read in `now`, was on the screen in `first`: the nearest line above and the nearest one
// below it that both readings have moved by the same way. At the edge of the page, where the wheel
// brings a new line in, one neighbour is the bar or the input, which do not move.
func stoodBefore(first, now []textBox, b textBox) bool {
	type line struct{ y, moved int }
	var above, below *line
	for _, n := range now {
		if n == b || !overlaps(n, b) {
			continue
		}
		for _, f := range first {
			if norm(f.Text) != norm(n.Text) || !near(f.X, n.X) || !near(f.Width, n.Width) {
				continue
			}
			l := &line{n.Y, n.Y - f.Y}
			if n.Y < b.Y && (above == nil || n.Y > above.y) {
				above = l
			}
			if n.Y > b.Y && (below == nil || n.Y < below.y) {
				below = l
			}
			break
		}
	}
	return above != nil && below != nil && near(above.moved, below.moved)
}

// movedOn: a line of `last` stands elsewhere in `now` (the texts alone stay the same with a small step).
func movedOn(last, now []textBox) bool {
	for _, l := range last {
		for _, n := range now {
			if norm(l.Text) == norm(n.Text) && near(l.X, n.X) && !near(l.Y, n.Y) {
				return true
			}
		}
	}
	return false
}

// readAgain: the first of the targets a second reading finds, with the lines that hold it; its picture is
// the frame for a click. notches: how far the page is from where it was.
func (d *driver) readAgain(targets []string) (target string, found []textBox, notches int, ok bool) {
	keep := func(n int, boxes []textBox) {
		d.shot(fmt.Sprintf("neu-lesen-%d", n))
		os.WriteFile(filepath.Join(d.dir, fmt.Sprintf("%02d-neu-lesen-%d.txt", d.shots, n)), []byte(boxLines(boxes)), 0o644)
	}
	first, err := d.o.text()
	if err != nil || len(first) == 0 || systemPrompt(first) != "" {
		return "", nil, 0, false
	}
	keep(0, first)
	wide := first[0] // the widest line is the page's
	for _, b := range first {
		if b.Width > wide.Width {
			wide = b
		}
	}
	last, step := first, -1
	for try := 1; try <= rereads && d.left() > 0; try++ {
		if _, err := d.o.run(30*time.Second, "vm", "scroll", d.o.vm, strconv.Itoa(wide.X+wide.Width/2), strconv.Itoa(wide.Y+wide.Height/2),
			"--frame", d.frame, "--dy", strconv.Itoa(step)); err != nil {
			return "", nil, notches, false
		}
		notches += step
		time.Sleep(d.pause + d.poll)
		boxes, err := d.o.text()
		if err != nil {
			return "", nil, notches, false
		}
		keep(try, boxes)
		for _, t := range targets {
			for _, b := range boxes {
				if wordIn(b.Text, t) && stoodBefore(first, boxes, b) {
					found = append(found, b)
				}
			}
			if len(found) > 0 {
				note := fmt.Sprintf("„%s“ erst beim neuen Lesen gefunden (Versuch %d, Bilder neu-lesen-0 und neu-lesen-%d)", t, try, try)
				d.reread = append(d.reread, note)
				d.say("  VERMERK: %s", note)
				return t, found, notches, true
			}
		}
		if !movedOn(last, boxes) { // the page's top: the other way
			step = 1
		}
		last = boxes
	}
	d.say("  auch beim neuen Lesen nicht gefunden (%d Versuche)", rereads)
	return "", nil, notches, false
}

func (d *driver) clickAgain(s map[string]any, targets []string, failed error) error {
	if !mayReread(s) {
		return failed
	}
	t, found, _, ok := d.readAgain(targets)
	if !ok {
		return failed
	}
	pick := ""
	if flag1(s, "letztes") {
		pick = "letztes"
	}
	if flag1(s, "rechtes") {
		pick = "rechtes"
	}
	if pick != "" && flag1(s, "wort") {
		pick += "-wort"
	}
	h, ok := find(nil, found, t, str(s, "rolle"), pick, 0)
	if !ok {
		return failed
	}
	d.say("  gefunden: %s bei (%d,%d)", h.how, h.x, h.y)
	return d.click(h, 1)
}

func (d *driver) waitAgain(s map[string]any, target string, maxS float64) error {
	failed := d.waitText(target, true, maxS, others(s)...)
	if failed == nil || !mayReread(s) {
		return failed
	}
	_, found, notches, ok := d.readAgain(append([]string{target}, others(s)...))
	if !ok {
		return failed
	}
	// the page back where the next step expects it
	b := found[0]
	d.o.run(30*time.Second, "vm", "scroll", d.o.vm, strconv.Itoa(b.X+b.Width/2), strconv.Itoa(b.Y+b.Height/2), "--frame", d.frame, "--dy", strconv.Itoa(-notches))
	time.Sleep(d.pause)
	return nil
}
