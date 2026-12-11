package main

// The service's settings: one JSON file on the server, written by the bank's IT. What every device
// needs (SQL Server, linked server, how to sign in) is kept here and nowhere else; a device only sends
// the user's own TAMBAS login. Example: konnektor.example.json.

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
	Datenbank      string `json:"datenbank"`
	LinkedServer   string `json:"linked_server"`
	Treiber        string `json:"treiber"`
	Verschluesseln *bool  `json:"verschluesseln"`
	ZertVertrauen  bool   `json:"zertifikat_vertrauen"`
	Anmeldung      string `json:"anmeldung"` // sql: each user's own login; windows: the service's account
	Bibliothek     string `json:"bibliothek"`
	AnmeldeTimeout int    `json:"anmelde_timeout"`
	AbfrageTimeout int    `json:"abfrage_timeout"`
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
	SperreVersuche int `json:"sperre_versuche"`
	SperreSekunden int `json:"sperre_sekunden"`
}

type config struct {
	SQL     sqlConfig     `json:"sql"`
	Dienst  dienstConfig  `json:"dienst"`
	Grenzen grenzenConfig `json:"grenzen"`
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
	s, d, g := &c.SQL, &c.Dienst, &c.Grenzen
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
	defs(&s.Datenbank, "inbound")
	defs(&s.Treiber, "ODBC Driver 18 for SQL Server")
	defs(&s.Anmeldung, "sql")
	defs(&s.Bibliothek, "H010DTA")
	def(&s.AnmeldeTimeout, 15)
	def(&s.AbfrageTimeout, 120)
	if s.Verschluesseln == nil {
		t := true
		s.Verschluesseln = &t
	}
	defs(&d.Host, "0.0.0.0")
	def(&d.Port, 8790)
	def(&g.Zeilen, 200)
	def(&g.ZeilenMax, 2000)
	def(&g.ZellenBreite, 200)
	def(&g.SperreVersuche, 5)
	def(&g.SperreSekunden, 300)
	s.Server, s.LinkedServer = strings.TrimSpace(s.Server), strings.TrimSpace(s.LinkedServer)

	switch {
	case s.Server == "" || s.LinkedServer == "":
		return nil, errors.New("Einstellungen: sql.server und sql.linked_server fehlen")
	case !ident.MatchString(s.LinkedServer) || !ident.MatchString(s.Bibliothek):
		return nil, errors.New("Einstellungen: sql.linked_server und sql.bibliothek dürfen nur Buchstaben, Ziffern und _ $ # @ enthalten")
	case s.Anmeldung != "sql" && s.Anmeldung != "windows":
		return nil, errors.New("Einstellungen: sql.anmeldung ist »sql« (jede Person mit eigenem Login) oder »windows« (Konto des Dienstes)")
	case s.Anmeldung == "windows" && d.Router == "":
		// the service's account reads for everyone: who calls must be known some other way
		return nil, errors.New("Einstellungen: mit sql.anmeldung »windows« ist dienst.router nötig (wer anfragt, prüft der LLM-Router)")
	case (d.TLSZertifikat == "") != (d.TLSSchluessel == ""):
		return nil, errors.New("Einstellungen: dienst.tls_zertifikat und dienst.tls_schluessel nur gemeinsam")
	case s.Port < 1 || s.Port > 65535 || d.Port < 1 || d.Port > 65535:
		return nil, errors.New("Einstellungen: ein Port liegt nicht zwischen 1 und 65535")
	case g.Zeilen < 1 || g.ZeilenMax < g.Zeilen || g.ZeilenMax > 100000 || g.ZellenBreite < 10:
		return nil, errors.New("Einstellungen: grenzen.zeilen ≥ 1, ≤ grenzen.zeilen_max ≤ 100000; grenzen.zellen_breite ≥ 10")
	case s.AnmeldeTimeout < 1 || s.AbfrageTimeout < 1 || g.SperreVersuche < 1 || g.SperreSekunden < 1:
		return nil, errors.New("Einstellungen: Zeiten und Versuche müssen größer als 0 sein")
	}
	return &c, nil
}
