// tambas-konnektor: TAMBAS as a central connector for Brain Agent (MCP over HTTP), one program for
// the bank's Windows server. It installs itself as the Windows service »TAMBAS-Konnektor«.
//
//	tambas-konnektor install     copy to Program Files, settings in ProgramData, register the service
//	tambas-konnektor pruefe      check the settings and sign in once with a TAMBAS login
//	tambas-konnektor start|stop|status|uninstall
//	tambas-konnektor manifest    the part of the Brain Agent manifest that brings the connector to the devices
//	tambas-konnektor run         run in this window (tests)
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

const serviceName = "TAMBAS-Konnektor"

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
	case "manifest":
		err = cmdManifest(args)
	case "install":
		err = cmdInstall(args)
	case "uninstall":
		err = cmdUninstall()
	case "start", "stop", "status":
		err = cmdControl(cmd)
	case "version", "--version", "-v":
		fmt.Println("tambas-konnektor", version)
	default:
		fmt.Printf(`TAMBAS-Konnektor %s – TAMBAS für Brain Agent (MCP über HTTP)

  install [--konto DOMÄNE\gmsa$] [--ohne-firewall]   als Windows-Dienst einrichten (als Administrator)
  pruefe [--benutzer NAME]                           Einstellungen prüfen und einmal anmelden
  start | stop | status | uninstall                  den Dienst steuern
  manifest                                           Eintrag für das Brain-Agent-Manifest ausgeben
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
	return filepath.Join(filepath.Dir(cfgPath), "tambas-konnektor.log")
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
	logger.Printf("TAMBAS-Konnektor %s auf %s://%s, SQL Server %s, Linked Server %s, Anmeldung %s", version, scheme, addr,
		c.SQL.Server, c.SQL.LinkedServer, c.SQL.Anmeldung)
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
	user := fs.String("benutzer", "", "TAMBAS-Login (Anmeldung »sql«)")
	fs.Parse(args)
	c, err := loadConfig(*cfg)
	if err != nil {
		return err
	}
	fmt.Printf("Einstellungen in Ordnung: %s\n  SQL Server %s,%d · Datenbank %s · Linked Server %s · Anmeldung %s\n",
		*cfg, c.SQL.Server, c.SQL.Port, c.SQL.Datenbank, c.SQL.LinkedServer, c.SQL.Anmeldung)
	password := ""
	if c.SQL.Anmeldung == "sql" {
		in := bufio.NewReader(os.Stdin)
		if *user == "" {
			fmt.Print("TAMBAS-Benutzer: ")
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
	cols, rows, _, err := q.query(ctx, openquery(c.SQL.LinkedServer, qTables(c.SQL.Bibliothek, "MWKS")), 5)
	if err != nil {
		return fmt.Errorf("Abfrage über den Linked Server %s: %v", c.SQL.LinkedServer, err)
	}
	fmt.Printf("TAMBAS über den Linked Server: in Ordnung\n%s\n", table(cols, rows, false, 60))
	return nil
}

// ---- the manifest entry -------------------------------------------------------------------------

// manifestFragment: what brain-setup's manifest needs so every device gets the connector; with
// anmeldung »sql« each device asks its user for login and password (Konnektoren → TAMBAS → Zugangsdaten).
func manifestFragment(c *config) (obj, error) {
	url := strings.TrimSpace(c.Dienst.OeffentlicheURL)
	if url == "" {
		return nil, errors.New("dienst.oeffentliche_url fehlt (die Adresse, unter der die Geräte den Dienst erreichen, z. B. https://tambas-mcp.bank.local:8790/mcp)")
	}
	headers := obj{}
	connector := obj{"mode": "ask", "name": "TAMBAS", "description": "Kernbankensystem TAMBAS lesen: Konten, Kredite, Wertpapiere, Sicherheiten, MAUS-Stichtage"}
	if c.SQL.Anmeldung == "sql" {
		headers["X-Tambas-User"] = "{file:konnektor-zugang/tambas/TAMBAS_USER}"
		headers["X-Tambas-Password"] = "{file:konnektor-zugang/tambas/TAMBAS_PASSWORD}"
		connector["fields"] = []obj{
			{"key": "TAMBAS_USER", "label": "Benutzer", "hint": "Ihr Login für TAMBAS (SQL Server)."},
			{"key": "TAMBAS_PASSWORD", "label": "Passwort", "kind": "secret"},
		}
	}
	if c.Dienst.Router != "" {
		headers["Authorization"] = "Bearer {file:nutzer.key}"
	}
	return obj{
		"config": obj{"settings": []obj{
			{"path": "/mcp/servers/tambas/type", "value": "remote"},
			{"path": "/mcp/servers/tambas/url", "value": url},
			{"path": "/mcp/servers/tambas/headers", "value": headers},
			{"path": "/mcp/servers/tambas/oauth", "value": false},
			// the tools straight to the model with their descriptions, not behind opencode's Code Mode
			// (search + execute): measured 22.12.2026 with opencode 2.6.4
			{"path": "/mcp/servers/tambas/codemode", "value": false},
		}},
		"faehigkeiten": obj{"connectors": obj{"tambas": connector}},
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
