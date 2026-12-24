package main

// The service's settings: one JSON file on the server, written by the bank's IT. What every device
// needs (SQL Server, OnBase database, how to sign in, which keyword holds the customer number) is kept
// here and nowhere else; a device only sends the user's own SQL login. Example: konnektor.example.json.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

var ident = regexp.MustCompile(`^[A-Za-z0-9_$#@]{1,128}$`)

type sqlConfig struct {
	Server         string `json:"server"`
	Port           int    `json:"port"`
	Datenbank      string `json:"datenbank"` // the OnBase database
	Schema         string `json:"schema"`    // OnBase's tables, hsi
	Treiber        string `json:"treiber"`
	Verschluesseln *bool  `json:"verschluesseln"`
	ZertVertrauen  bool   `json:"zertifikat_vertrauen"`
	Anmeldung      string `json:"anmeldung"` // sql: each user's own login; windows: the service's account
	AnmeldeTimeout int    `json:"anmelde_timeout"`
	AbfrageTimeout int    `json:"abfrage_timeout"`
}

type onbaseConfig struct {
	// Keywords that hold the customer number, by name (as in hsi.keytypetable) or number; the first
	// one a document has counts. Without them onbase_customer_documents says so.
	KundenKeywords []string `json:"kunden_keywords"`
	// The tools for free SQL (onbase_query, onbase_tables, onbase_columns). Off by default: measured 24.12.2026,
	// three models answered as well without them, with fewer tools to choose from.
	FreieAbfragen *bool `json:"freie_abfragen"`
	// Hand out document files (onbase_document_file): the service's account needs read rights on the
	// disk groups' shares. Off: only metadata and keywords.
	// file-access: ja; nein; dummy – the way to the file is looked up, invented files come (dummy.go).
	FileAccess   string `json:"file-access"`
	InhalteLesen bool   `json:"inhalte_lesen"`    // the older switch: true is ja; file-access wins. After loading: whether files are handed out
	InhaltMax    int    `json:"inhalt_max_bytes"` // without effect since 1.2.0; still taken, as settings files have it
	DateiMax     int    `json:"datei_max_bytes"`  // a file handed out at most
}

// restConfig: the connector's own REST interface (rest.go), off unless switched on.
type restConfig struct {
	Aktiv        bool `json:"aktiv"`
	ProMinute    int  `json:"aufrufe_pro_minute"` // per caller
	Gleichzeitig int  `json:"gleichzeitig"`       // calls at once, all callers together
}

type dienstConfig struct {
	Host            string `json:"host"`
	Port            int    `json:"port"`
	TLSZertifikat   string `json:"tls_zertifikat"` // PEM; without it plain HTTP, only behind a TLS proxy
	TLSSchluessel   string `json:"tls_schluessel"`
	Router          string `json:"router"`           // LLM router: then every call needs the user's router key
	OeffentlicheURL string `json:"oeffentliche_url"` // the address the devices use (manifest)
	Protokoll       string `json:"protokoll"`        // log file; empty: beside the settings file
}

type grenzenConfig struct {
	Zeilen         int `json:"zeilen"`
	ZeilenMax      int `json:"zeilen_max"`
	ZellenBreite   int `json:"zellen_breite"`
	TextMax        int `json:"text_max"` // without effect since 1.2.0, as inhalt_max_bytes
	SperreVersuche int `json:"sperre_versuche"`
	SperreSekunden int `json:"sperre_sekunden"`
}

type config struct {
	SQL     sqlConfig     `json:"sql"`
	OnBase  onbaseConfig  `json:"onbase"`
	Rest    restConfig    `json:"rest"`
	Dienst  dienstConfig  `json:"dienst"`
	Grenzen grenzenConfig `json:"grenzen"`
	Zugriff zugriffConfig `json:"zugriff"` // rights per team (zugriff.go)
}

func loadConfig(path string) (*config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("Einstellungen nicht lesbar: %s (%v)", path, err)
	}
	return parseConfig(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))) // Notepad writes a BOM
}

func parseConfig(data []byte) (*config, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // a misspelt key would silently fall back to a default
	var c config
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, errors.New("Einstellungen: die Datei ist leer – Vorlage: konnektor.example.json")
	}
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("Einstellungen: %v", err)
	}
	s, o, d, g := &c.SQL, &c.OnBase, &c.Dienst, &c.Grenzen
	def := func(v *int, d int) {
		if *v == 0 {
			*v = d
		}
	}
	defs := func(v *string, d string) {
		*v = strings.TrimSpace(*v)
		if *v == "" {
			*v = d
		}
	}
	def(&s.Port, 1433)
	defs(&s.Schema, "hsi")
	defs(&s.Treiber, "ODBC Driver 18 for SQL Server")
	defs(&s.Anmeldung, "sql")
	def(&s.AnmeldeTimeout, 15)
	def(&s.AbfrageTimeout, 120)
	if s.Verschluesseln == nil {
		t := true
		s.Verschluesseln = &t
	}
	if o.FreieAbfragen == nil {
		o.FreieAbfragen = new(bool)
	}
	if o.FileAccess = strings.ToLower(strings.TrimSpace(o.FileAccess)); o.FileAccess == "" {
		o.FileAccess = accessNo
		if o.InhalteLesen {
			o.FileAccess = accessYes
		}
	}
	o.InhalteLesen = o.FileAccess != accessNo
	def(&o.InhaltMax, 2<<20)
	def(&o.DateiMax, 20<<20)
	def(&c.Rest.ProMinute, 120)
	def(&c.Rest.Gleichzeitig, 8)
	defs(&d.Host, "0.0.0.0")
	def(&d.Port, 8791)
	def(&g.Zeilen, 200)
	def(&g.ZeilenMax, 2000)
	def(&g.ZellenBreite, 200)
	def(&g.TextMax, 20000)
	def(&g.SperreVersuche, 5)
	def(&g.SperreSekunden, 300)
	s.Server, s.Datenbank = strings.TrimSpace(s.Server), strings.TrimSpace(s.Datenbank)
	var kws []string
	for _, k := range o.KundenKeywords {
		if k = strings.TrimSpace(k); k != "" {
			kws = append(kws, k)
		}
	}
	o.KundenKeywords = kws

	switch {
	case s.Server == "" || s.Datenbank == "":
		return nil, errors.New("Einstellungen: sql.server und sql.datenbank fehlen")
	case !ident.MatchString(s.Schema):
		return nil, errors.New("Einstellungen: sql.schema darf nur Buchstaben, Ziffern und _ $ # @ enthalten")
	case o.FileAccess != accessYes && o.FileAccess != accessNo && o.FileAccess != accessDummy:
		return nil, errors.New("Einstellungen: onbase.file-access ist »ja« (echte Dateien), »nein« oder »dummy« (Testdateien mit erfundenem Inhalt)")
	case s.Anmeldung != "sql" && s.Anmeldung != "windows":
		return nil, errors.New("Einstellungen: sql.anmeldung ist »sql« (jede Person mit eigenem Login) oder »windows« (Konto des Dienstes)")
	case s.Anmeldung == "windows" && d.Router == "":
		// the service's account reads for everyone: who calls must be known some other way
		return nil, errors.New("Einstellungen: mit sql.anmeldung »windows« ist dienst.router nötig (wer anfragt, prüft der LLM-Router)")
	case (d.TLSZertifikat == "") != (d.TLSSchluessel == ""):
		return nil, errors.New("Einstellungen: dienst.tls_zertifikat und dienst.tls_schluessel nur gemeinsam")
	case s.Port < 1 || s.Port > 65535 || d.Port < 1 || d.Port > 65535:
		return nil, errors.New("Einstellungen: ein Port liegt nicht zwischen 1 und 65535")
	case g.Zeilen < 1 || g.ZeilenMax < g.Zeilen || g.ZeilenMax > 100000 || g.ZellenBreite < 10 || g.TextMax < 100:
		return nil, errors.New("Einstellungen: grenzen.zeilen ≥ 1, ≤ grenzen.zeilen_max ≤ 100000; grenzen.zellen_breite ≥ 10; grenzen.text_max ≥ 100")
	case s.AnmeldeTimeout < 1 || s.AbfrageTimeout < 1 || g.SperreVersuche < 1 || g.SperreSekunden < 1 || o.InhaltMax < 1 || o.DateiMax < 1:
		return nil, errors.New("Einstellungen: Zeiten, Versuche und Größen müssen größer als 0 sein")
	case o.InhaltMax > 1<<30 || o.DateiMax > 1<<30:
		return nil, errors.New("Einstellungen: onbase.inhalt_max_bytes und onbase.datei_max_bytes höchstens 1 GB")
	case c.Rest.ProMinute < 1 || c.Rest.Gleichzeitig < 1:
		return nil, errors.New("Einstellungen: rest.aufrufe_pro_minute und rest.gleichzeitig müssen größer als 0 sein")
	}
	if err := c.Zugriff.check(d.Router); err != nil {
		return nil, err
	}
	return &c, nil
}
