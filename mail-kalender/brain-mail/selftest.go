package main

// selbsttest: every read path once, for test machines and acceptance runs. It prints only
// structure – counts, field names, lengths, seconds, error kinds – never a subject, a sender, a
// folder name or a text, so its output may go into a test protocol.

import (
	"sort"
	"time"
)

type step struct {
	Schritt  string         `json:"schritt"`
	Ok       bool           `json:"ok"`
	Art      string         `json:"art,omitempty"` // error kind
	Sekunden float64        `json:"sekunden"`
	Werte    map[string]any `json:"werte,omitempty"`
}

func fieldNames(m map[string]bool) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func selfTest(src Source, people []string) map[string]any {
	var steps []step
	try := func(name string, f func() (map[string]any, error)) {
		start := time.Now()
		v, err := f()
		s := step{Schritt: name, Ok: err == nil, Sekunden: float64(time.Since(start).Milliseconds()) / 1000, Werte: v}
		if err != nil {
			s.Art = asFailure(err).Kind
		}
		steps = append(steps, s)
	}
	try("pruefen", func() (map[string]any, error) {
		st, err := src.Check()
		return map[string]any{"bereit": st.Bereit, "konten": st.Konten, "ordner": st.Ordner, "kalender": st.Kalender}, err
	})
	try("mail ordner", func() (map[string]any, error) {
		list, err := src.Folders()
		total := 0
		for _, f := range list {
			total += f.Anzahl
		}
		return map[string]any{"ordner": len(list), "mails_gesamt": total}, err
	})
	var firstID string
	try("mail suchen (Eingang, 30 Tage, max 5)", func() (map[string]any, error) {
		list, err := src.SearchMail(MailQuery{Seit: now().AddDate(0, 0, -30), Max: 5})
		fields := map[string]bool{}
		sorted := true
		var last string
		for i, m := range list {
			if i == 0 {
				firstID = m.ID
			}
			if m.ID != "" {
				fields["id"] = true
			}
			if m.Datum != "" {
				fields["datum"] = true
			}
			if m.Von != "" {
				fields["von"] = true
			}
			if m.Betreff != "" {
				fields["betreff"] = true
			}
			if last != "" && m.Datum > last {
				sorted = false
			}
			last = m.Datum
		}
		v := map[string]any{"treffer": len(list), "felder_gefuellt": fieldNames(fields), "neueste_zuerst": sorted}
		inner := src
		if f, ok := src.(*fenced); ok {
			inner = f.src
		}
		if w, ok := inner.(interface{ searchWay() string }); ok && w.searchWay() != "" {
			v["weg"] = w.searchWay() // Outlook: tabelle (GetTable) or items (the fallback); Mac: index or skript
		}
		// Mac without Full Disk Access: said here, not only in the time it took (since 1.2.4)
		if n, ok := inner.(noted); ok && n.Hinweis() != "" {
			v["mail_daten"] = "nicht-erlaubt"
		}
		return v, err
	})
	if firstID != "" {
		try("mail lesen (erster Treffer, max 300 Zeichen)", func() (map[string]any, error) {
			m, err := src.ReadMail(firstID, 300)
			return map[string]any{"text_zeichen": len([]rune(m.Text)), "zeichen_gesamt": m.Zeichen, "gekuerzt": m.Gekuerzt,
				"an": len(m.An), "cc": len(m.Cc), "anhaenge": len(m.Anhaenge), "absender_da": m.Von != ""}, err
		})
	}
	from, _ := parseDay("heute", now())
	try("kalender termine (7 Tage)", func() (map[string]any, error) {
		list, err := src.Events(from, from.AddDate(0, 0, 7), 50)
		series, allDay := 0, 0
		for _, e := range list {
			if e.Serie {
				series++
			}
			if e.Ganztags {
				allDay++
			}
		}
		v := map[string]any{"termine": len(list), "serie": series, "ganztags": allDay}
		inner := src
		if f, ok := src.(*fenced); ok {
			inner = f.src
		}
		if w, ok := inner.(interface{ calendarWay() string }); ok && w.calendarWay() != "" {
			v["weg"] = w.calendarWay() // Mac: eventkit (in Brain Setup) or skript (JXA)
		}
		return v, err
	})
	try("kalender frei (nur eigene, 5 Tage, 30 Min.)", func() (map[string]any, error) {
		busy, err := src.FreeBusy(nil, from, from.AddDate(0, 0, 5))
		slots := freeSlots([][]Busy{busy["ich"]}, from, from.AddDate(0, 0, 5), 30*time.Minute, 8*time.Hour, 17*time.Hour, 50)
		return map[string]any{"belegt": len(busy["ich"]), "freie_zeiten": len(slots)}, err
	})
	if len(people) > 0 {
		try("kalender frei (andere Personen, 5 Tage)", func() (map[string]any, error) {
			busy, err := src.FreeBusy(people, from, from.AddDate(0, 0, 5))
			found, blocks := 0, 0
			for _, p := range people {
				if list, ok := busy[p]; ok {
					found++
					blocks += len(list)
				}
			}
			return map[string]any{"personen": len(people), "mit_angaben": found, "belegt": blocks}, err
		})
	}
	ok := true
	for _, s := range steps {
		ok = ok && s.Ok
	}
	// direktversand: built with the router's key of the signed allow-list (freigabeliste.go)
	return map[string]any{"quelle": src.Name(), "version": version, "alle_ok": ok, "schritte": steps,
		"direktversand": len(publicKeys()) > 0}
}
