//go:build windows

package main

// The Windows service: install copies the program to Program Files, puts the settings in
// ProgramData and registers »OnBase-Konnektor« (automatic start, restart after a failure).

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"
	"golang.org/x/term"
)

func dataDir() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, serviceName)
}

func programDir() string {
	base := os.Getenv("ProgramFiles")
	if base == "" {
		base = `C:\Program Files`
	}
	return filepath.Join(base, serviceName)
}

func defaultConfigPath() string { return filepath.Join(dataDir(), "konnektor.json") }

// ---- as a service ---------------------------------------------------------------------------------

type handler struct{ cfg string }

func (h handler) Execute(args []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, h.cfg, nil) }()
	status <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case err := <-done:
			cancel()
			if err != nil {
				if el, e := eventlog.Open(serviceName); e == nil {
					el.Error(1, "OnBase-Konnektor beendet: "+err.Error())
					el.Close()
				}
				return true, 1 // the service manager restarts it (recovery)
			}
			return false, 0
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-done:
				case <-time.After(15 * time.Second):
				}
				return false, 0
			}
		}
	}
}

func runAsService() bool {
	is, err := svc.IsWindowsService()
	if err != nil || !is {
		return false
	}
	fs := flag.NewFlagSet("service", flag.ContinueOnError)
	cfg := fs.String("config", defaultConfigPath(), "")
	if len(os.Args) > 2 {
		fs.Parse(os.Args[2:])
	}
	svc.Run(serviceName, handler{*cfg})
	return true
}

// ---- install --------------------------------------------------------------------------------------

func elevated() bool { return windows.GetCurrentProcessToken().IsElevated() }

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := to + ".neu"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

func cmdInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	account := fs.String("konto", "", `Dienstkonto, z. B. BANK\svc-onbase$ (gMSA, ohne Passwort) oder BANK\svc-onbase; leer: Lokales System`)
	noFirewall := fs.Bool("ohne-firewall", false, "keine Firewall-Regel anlegen")
	fs.Parse(args)
	if !elevated() {
		return fmt.Errorf("bitte als Administrator starten (Eingabeaufforderung »Als Administrator ausführen«)")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(programDir(), 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir(), 0o755); err != nil {
		return err
	}
	exe := filepath.Join(programDir(), "onbase-konnektor.exe")
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	existing, err := m.OpenService(serviceName)
	if err == nil { // an update: stop, replace, start again
		existing.Control(svc.Stop)
		waitState(existing, svc.Stopped, 20*time.Second)
	}
	if !strings.EqualFold(filepath.Clean(self), filepath.Clean(exe)) {
		if err := copyFile(self, exe); err != nil {
			return fmt.Errorf("Programm nicht nach %s kopiert: %v", exe, err)
		}
	}
	cfg := defaultConfigPath()
	fresh := false
	if _, err := os.Stat(cfg); os.IsNotExist(err) {
		if err := os.WriteFile(cfg, exampleConfig, 0o640); err != nil {
			return err
		}
		fresh = true
	}
	password := ""
	if *account != "" && !strings.HasSuffix(*account, "$") {
		fmt.Printf("Passwort für %s: ", *account)
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Println()
		if err != nil {
			return err
		}
		password = string(b)
	}
	if existing != nil {
		conf, err := existing.Config()
		if err == nil {
			conf.BinaryPathName = fmt.Sprintf(`"%s" run --config "%s"`, exe, cfg)
			if *account != "" {
				conf.ServiceStartName, conf.Password = *account, password
			}
			if err := existing.UpdateConfig(conf); err != nil {
				return err
			}
		}
		existing.Close()
		fmt.Println("Dienst aktualisiert:", serviceName)
	} else {
		conf := mgr.Config{DisplayName: "OnBase-Konnektor (Brain Agent)", Description: "OnBase (Dokumente und Workflow) lesend für Brain Agent (MCP über HTTP)",
			StartType: mgr.StartAutomatic, DelayedAutoStart: true, ServiceStartName: *account, Password: password}
		s, err := m.CreateService(serviceName, exe, conf, "run", "--config", cfg)
		if err != nil {
			return fmt.Errorf("Dienst nicht angelegt: %v", err)
		}
		s.SetRecoveryActions([]mgr.RecoveryAction{{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
			{Type: mgr.ServiceRestart, Delay: 30 * time.Second}, {Type: mgr.ServiceRestart, Delay: 60 * time.Second}}, 86400)
		s.Close()
		eventlog.InstallAsEventCreate(serviceName, eventlog.Error|eventlog.Warning|eventlog.Info)
		fmt.Println("Dienst angelegt:", serviceName)
	}
	if !*noFirewall {
		port := "8791"
		if c, err := loadConfig(cfg); err == nil {
			port = strconv.Itoa(c.Dienst.Port)
		}
		exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+serviceName).Run()
		if out, err := exec.Command("netsh", "advfirewall", "firewall", "add", "rule", "name="+serviceName, "dir=in", "action=allow",
			"protocol=TCP", "localport="+port, "program="+exe).CombinedOutput(); err != nil {
			fmt.Printf("Firewall-Regel nicht angelegt: %s\n", strings.TrimSpace(string(out)))
		} else {
			fmt.Printf("Firewall: TCP %s eingehend erlaubt\n", port)
		}
	}
	fmt.Println("Programm:      ", exe)
	fmt.Println("Einstellungen: ", cfg)
	if fresh {
		fmt.Printf("\nNächste Schritte:\n  1. %s anpassen (SQL Server, Datenbank, Kunden-Stichwort, TLS-Zertifikat, öffentliche Adresse)\n"+
			"  2. \"%s\" pruefe\n  3. \"%s\" start\n  4. \"%s\" manifest  → an die Brain-Agent-Betreuung\n", cfg, exe, exe, exe)
		return nil
	}
	if _, err := loadConfig(cfg); err != nil {
		fmt.Println("\nDie Einstellungen sind noch nicht gültig:", err)
		return nil
	}
	return cmdControl("start")
}

func waitState(s *mgr.Service, want svc.State, max time.Duration) bool {
	for end := time.Now().Add(max); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		if st, err := s.Query(); err == nil && st.State == want {
			return true
		}
	}
	return false
}

func cmdUninstall() error {
	if !elevated() {
		return fmt.Errorf("bitte als Administrator starten")
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("Dienst %s ist nicht eingerichtet", serviceName)
	}
	s.Control(svc.Stop)
	waitState(s, svc.Stopped, 20*time.Second)
	err = s.Delete()
	s.Close()
	if err != nil {
		return err
	}
	eventlog.Remove(serviceName)
	exec.Command("netsh", "advfirewall", "firewall", "delete", "rule", "name="+serviceName).Run()
	fmt.Printf("Dienst entfernt. Einstellungen und Protokoll bleiben in %s; das Programm in %s.\n", dataDir(), programDir())
	return nil
}

func cmdControl(what string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(serviceName)
	if err != nil {
		return fmt.Errorf("Dienst %s ist nicht eingerichtet (onbase-konnektor install)", serviceName)
	}
	defer s.Close()
	switch what {
	case "start":
		if _, err := loadConfig(defaultConfigPath()); err != nil {
			return err
		}
		if err := s.Start(); err != nil {
			return err
		}
		if !waitState(s, svc.Running, 20*time.Second) {
			return fmt.Errorf("der Dienst läuft nicht – Protokoll: %s", filepath.Join(dataDir(), "onbase-konnektor.log"))
		}
		fmt.Println("Dienst läuft.")
	case "stop":
		if _, err := s.Control(svc.Stop); err != nil {
			return err
		}
		waitState(s, svc.Stopped, 20*time.Second)
		fmt.Println("Dienst angehalten.")
	default:
		st, err := s.Query()
		if err != nil {
			return err
		}
		names := map[svc.State]string{svc.Stopped: "angehalten", svc.StartPending: "startet", svc.StopPending: "hält an", svc.Running: "läuft"}
		fmt.Printf("%s: %s\n", serviceName, names[st.State])
	}
	return nil
}
