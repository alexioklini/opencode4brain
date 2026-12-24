// onbase-konnektor: OnBase (documents and workflow) as a central connector for Brain Agent (MCP over HTTP), one program for
// the bank's Windows server. It installs itself as the Windows service »OnBase-Konnektor«.
//
//	onbase-konnektor install     copy to Program Files, settings in ProgramData, register the service
//	onbase-konnektor pruefe      check the settings and sign in once with an OnBase SQL login
//	onbase-konnektor start|stop|status|uninstall
//	onbase-konnektor manifest    the part of the Brain Agent manifest that brings the connector to the devices
//	onbase-konnektor run         run in this window (tests)
package main

import (
	"bufio"
	"context"
	"crypto/tls"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

//go:embed VERSION
var versionFile string

var version = strings.TrimSpace(versionFile)

//go:embed konnektor.example.json
var exampleConfig []byte

const serviceName = "OnBase-Konnektor"

func main() {
	if runAsService() { // started by Windows' service manager
		return
	}
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var args []string
	if len(os.Args) > 2 {
		args = os.Args[2:]
	}
	var err error
	switch cmd {
	case "run":
		err = cmdRun(args)
	case "pruefe", "check":
		err = cmdCheck(args)
	case "openapi":
		_, err = os.Stdout.Write(openAPI)
	case "manifest":
		err = cmdManifest(args)
	case "install":
		err = cmdInstall(args)
	case "uninstall":
		err = cmdUninstall()
	case "start", "stop", "status":
		err = cmdControl(cmd)
	case "version", "--version", "-v":
		fmt.Println("onbase-konnektor", version)
	default:
		fmt.Printf(`OnBase-Konnektor %s – OnBase (Dokumente und Workflow) für Brain Agent (MCP über HTTP)

  install [--konto DOMÄNE\gmsa$] [--ohne-firewall]   als Windows-Dienst einrichten (als Administrator)
  pruefe [--benutzer NAME]                           Einstellungen prüfen und einmal anmelden
  start | stop | status | uninstall                  den Dienst steuern
  manifest                                           Eintrag für das Brain-Agent-Manifest ausgeben
  openapi                                            Beschreibung der REST-Schnittstelle ausgeben (OpenAPI)
  run                                                im Fenster laufen lassen
  --config DATEI                                     andere Einstellungen (Vorgabe: %s)
`, version, defaultConfigPath())
		if cmd == "" && interactive() {
			fmt.Print("\nEingabetaste zum Schließen … ")
			bufio.NewReader(os.Stdin).ReadString('\n')
		}
		if cmd != "" && cmd != "help" && cmd != "-h" && cmd != "--help" {
			os.Exit(2)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Fehler:", err)
		os.Exit(1)
	}
}

func interactive() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

func configFlag(fs *flag.FlagSet) *string {
	return fs.String("config", defaultConfigPath(), "Einstellungen (JSON)")
}

// ---- running ------------------------------------------------------------------------------------

// logFile: beside the settings unless they name one; starts anew above 10 MB (one old file kept).
type logFile struct {
	path string
	mu   sync.Mutex
	f    *os.File
	size int64
}

func openLog(path string) (*logFile, error) {
	l := &logFile{path: path}
	return l, l.reopen()
}

func (l *logFile) reopen() error {
	if l.f != nil {
		l.f.Close()
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	st, _ := f.Stat()
	l.f, l.size = f, st.Size()
	if l.size == 0 { // a BOM: Windows PowerShell's Get-Content then shows umlauts right
		n, _ := f.Write([]byte("\xef\xbb\xbf"))
		l.size += int64(n)
	}
	return nil
}

func (l *logFile) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size+int64(len(p)) > 10<<20 {
		l.f.Close()
		os.Rename(l.path, l.path+".1")
		l.f = nil
		if err := l.reopen(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

func logPath(c *config, cfgPath string) string {
	if c.Dienst.Protokoll != "" {
		return c.Dienst.Protokoll
	}
	return filepath.Join(filepath.Dir(cfgPath), "onbase-konnektor.log")
}

// serve runs until ctx ends. out also gets the log when it is not nil (run in a window).
func serve(ctx context.Context, cfgPath string, out io.Writer) error {
	c, err := loadConfig(cfgPath)
	if err != nil {
		return err
	}
	lf, err := openLog(logPath(c, cfgPath))
	if err != nil {
		return fmt.Errorf("Protokoll nicht schreibbar: %v", err)
	}
	var w io.Writer = lf
	if out != nil {
		w = io.MultiWriter(lf, out)
	}
	logger := log.New(w, "", log.LstdFlags)
	srv := &http.Server{Handler: newService(c, openODBC, logger).handler(), ReadHeaderTimeout: 10 * time.Second,
		ErrorLog: log.New(w, "http: ", log.LstdFlags)}
	addr := net.JoinHostPort(c.Dienst.Host, strconv.Itoa(c.Dienst.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("Port %s nicht verfügbar: %v", addr, err)
	}
	scheme := "http"
	if c.Dienst.TLSZertifikat != "" {
		cert, err := tls.LoadX509KeyPair(c.Dienst.TLSZertifikat, c.Dienst.TLSSchluessel)
		if err != nil {
			ln.Close()
			return fmt.Errorf("TLS-Zertifikat nicht lesbar: %v", err)
		}
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
		scheme = "https"
	}
	logger.Printf("OnBase-Konnektor %s auf %s://%s, SQL Server %s, Datenbank %s, Anmeldung %s, file-access %s, REST %v", version, scheme, addr,
		c.SQL.Server, c.SQL.Datenbank, c.SQL.Anmeldung, c.OnBase.FileAccess, c.Rest.Aktiv)
	if c.OnBase.FileAccess == accessDummy {
		logger.Printf("Testbetrieb: Statt der Dokumente kommen Testdateien mit erfundenem Inhalt; die Ablage von OnBase wird nicht gelesen")
	}
	if scheme == "http" {
		logger.Printf("Hinweis: ohne TLS – nur hinter einem TLS-Proxy betreiben, die Passwörter gehen sonst im Klartext über das Netz")
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
		logger.Printf("beendet")
		return nil
	}
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfg := configFlag(fs)
	fs.Parse(args)
	return serve(context.Background(), *cfg, os.Stdout)
}

// ---- checking -----------------------------------------------------------------------------------

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("pruefe", flag.ExitOnError)
	cfg := configFlag(fs)
	user := fs.String("benutzer", "", "SQL-Login für OnBase (Anmeldung »sql«)")
	fs.Parse(args)
	c, err := loadConfig(*cfg)
	if err != nil {
		return err
	}
	fmt.Printf("Einstellungen in Ordnung: %s\n  SQL Server %s,%d · Datenbank %s · Schema %s · Anmeldung %s\n",
		*cfg, c.SQL.Server, c.SQL.Port, c.SQL.Datenbank, c.SQL.Schema, c.SQL.Anmeldung)
	password := ""
	if c.SQL.Anmeldung == "sql" {
		in := bufio.NewReader(os.Stdin)
		if *user == "" {
			fmt.Print("OnBase-Benutzer (SQL): ")
			line, _ := in.ReadString('\n')
			*user = strings.TrimSpace(line)
		}
		fmt.Print("Passwort: ")
		if interactive() {
			b, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return err
			}
			password = string(b)
		} else {
			line, _ := in.ReadString('\n')
			password = strings.TrimRight(line, "\r\n")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(c.SQL.AnmeldeTimeout+c.SQL.AbfrageTimeout)*time.Second)
	defer cancel()
	q, err := openODBC(ctx, c, *user, password)
	if errors.Is(err, errLogin) {
		return errors.New("der SQL Server hat die Anmeldung abgelehnt")
	}
	var u unreachable
	if errors.As(err, &u) {
		return fmt.Errorf("SQL Server nicht erreicht: %s", u.text)
	}
	if err != nil {
		return err
	}
	defer q.close()
	fmt.Println("Anmeldung am SQL Server: in Ordnung")
	for _, check := range []struct{ what, sql string }{
		{"Dokumente (aktiv)", "SELECT COUNT(*) FROM " + c.SQL.Schema + ".itemdata WHERE status = 0"},
		{"Dokumenttypen", "SELECT COUNT(*) FROM " + c.SQL.Schema + ".doctype"},
		{"Workflows", "SELECT COUNT(*) FROM " + c.SQL.Schema + ".lifecycle"},
		{"Workflow-Verlauf (Einträge)", "SELECT COUNT_BIG(*) FROM " + c.SQL.Schema + ".wflog"},
	} {
		_, rows, _, err := q.query(ctx, check.sql, nil, 1)
		if err != nil {
			return fmt.Errorf("%s nicht lesbar: %v", check.what, err)
		}
		fmt.Printf("  %-28s %s\n", check.what, cell(rows[0][0], 30))
	}
	if len(c.OnBase.KundenKeywords) == 0 {
		fmt.Println("Hinweis: onbase.kunden_keywords ist leer – die Werkzeuge je Kunde melden das dem Modell.")
	}
	src := &source{ctx: ctx, c: c, q: q}
	for _, ref := range c.OnBase.KundenKeywords {
		k, err := src.keyword(ref)
		if err != nil {
			return fmt.Errorf("onbase.kunden_keywords %q: %v", ref, err)
		}
		places, err := k.places(c.SQL.Schema)
		if err != nil {
			return err
		}
		n := int64(0)
		for _, p := range places {
			r, err := src.run("SELECT COUNT_BIG("+p.value+") FROM "+p.from, nil, 1)
			if err != nil {
				return fmt.Errorf("Stichwort %q nicht lesbar: %v", k.name, err)
			}
			n += toInt(r.rows[0][0])
		}
		fmt.Printf("  Kunden-Stichwort %q (Nr. %d): %d Werte\n", k.name, k.num, n)
	}
	if err := checkStorage(src); err != nil {
		return err
	}
	fmt.Println("OnBase lesen: in Ordnung")
	return nil
}

// checkStorage prints where OnBase keeps its files. Only with file-access »ja« it looks whether they can be reached.
func checkStorage(s *source) error {
	fmt.Printf("Zugriff auf Dateien (onbase.file-access): %s\n", s.c.OnBase.FileAccess)
	r, err := s.run(fmt.Sprintf(`SELECT RTRIM(dg.diskgroupname) AS disk_group, RTRIM(pp.lastuseddrive) AS drive, COUNT(*) AS platters
FROM %[1]s.physicalplatter pp LEFT JOIN %[1]s.diskgroup dg ON dg.diskgroupnum = pp.diskgroupnum
GROUP BY dg.diskgroupname, pp.lastuseddrive ORDER BY dg.diskgroupname, pp.lastuseddrive`, s.schema()), nil, 100)
	if err != nil { // the rest works without
		fmt.Printf("  Ablage nicht lesbar: %v\n", err)
		return nil
	}
	for _, row := range r.rows {
		drive := oneLine(str(r.get(row, "drive")))
		state := pathKind(drive)
		if drive == "" {
			drive, state = "(leer)", "kein Pfad"
		} else if s.c.OnBase.FileAccess == accessYes {
			if _, err := os.Stat(drive); err != nil {
				state += "; nicht erreichbar: " + fileDiag(err)
			} else {
				state += "; erreichbar"
			}
		}
		fmt.Printf("  %-24s %s  [%s]\n", oneLine(str(r.get(row, "disk_group"))), drive, state)
	}
	if r.more {
		fmt.Println("  … weitere nicht gezeigt")
	}
	if s.c.OnBase.FileAccess == accessYes {
		fmt.Println("  Geprüft mit dem Konto, das »pruefe« ausführt; der Dienst kann ein anderes haben.")
	}
	return nil
}

// ---- the manifest entry -------------------------------------------------------------------------

// manifestFragment: what brain-setup's manifest needs so every device gets the connector; with
// anmeldung »sql« each device asks its user for login and password (Konnektoren → OnBase → Zugangsdaten).
func manifestFragment(c *config) (obj, error) {
	url := strings.TrimSpace(c.Dienst.OeffentlicheURL)
	if url == "" {
		return nil, errors.New("dienst.oeffentliche_url fehlt (die Adresse, unter der die Geräte den Dienst erreichen, z. B. https://onbase-mcp.bank.local:8791/mcp)")
	}
	headers := obj{}
	connector := obj{"mode": "ask", "name": "OnBase", "description": "Dokumentenarchiv und Workflow OnBase lesen: Dokumente und Stichwörter je Kunde, Workflow-Verlauf und -Status"}
	if c.SQL.Anmeldung == "sql" {
		headers["X-OnBase-User"] = "{file:konnektor-zugang/onbase/ONBASE_USER}"
		headers["X-OnBase-Password"] = "{file:konnektor-zugang/onbase/ONBASE_PASSWORD}"
		connector["fields"] = []obj{
			{"key": "ONBASE_USER", "label": "Benutzer", "hint": "Ihr SQL-Login für die OnBase-Datenbank (nur Leserechte)."},
			{"key": "ONBASE_PASSWORD", "label": "Passwort", "kind": "secret"},
		}
	}
	if c.Dienst.Router != "" {
		headers["Authorization"] = "Bearer {file:nutzer.key}"
	}
	return obj{
		"config": obj{"settings": []obj{
			{"path": "/mcp/servers/onbase/type", "value": "remote"},
			{"path": "/mcp/servers/onbase/url", "value": url},
			{"path": "/mcp/servers/onbase/headers", "value": headers},
			{"path": "/mcp/servers/onbase/oauth", "value": false},
			// the tools straight to the model with their descriptions, not behind opencode's Code Mode
			// (search + execute): measured 22.12.2026 with opencode 2.6.4
			{"path": "/mcp/servers/onbase/codemode", "value": false},
		}},
		"faehigkeiten": obj{"connectors": obj{"onbase": connector}},
	}, nil
}

func cmdManifest(args []string) error {
	fs := flag.NewFlagSet("manifest", flag.ExitOnError)
	cfg := configFlag(fs)
	fs.Parse(args)
	c, err := loadConfig(*cfg)
	if err != nil {
		return err
	}
	frag, err := manifestFragment(c)
	if err != nil {
		return err
	}
	data, _ := json.MarshalIndent(frag, "", "  ")
	fmt.Println(string(data))
	return nil
}
