package main

// Access data: addresses and keys only this user or this installation has. The manifest says
// which ones there are; the values are asked for and lie in files of their own in opencode's
// configuration folder. They are never printed, logged or sent anywhere but to the service
// they belong to.

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// plainFileName: a manifest may only name plain files in the configuration folder, and
// never opencode.json itself.
func plainFileName(name string) bool {
	return name != "" && name == filepath.Base(name) && !strings.HasPrefix(name, "opencode.json") && !strings.HasPrefix(name, ".")
}

func (e *env) credentialValue(c credential) string {
	if !plainFileName(c.File) {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(e.configDir(), c.File))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (c credential) isURL() bool { return strings.HasSuffix(c.File, ".url") }

// clean returns the value as it is stored, or what is wrong with it.
func (c credential) clean(answer string) (string, string) {
	answer = strings.TrimSpace(answer)
	if strings.ContainsAny(answer, " \t\r\n") {
		return "", "der Wert darf keine Leerzeichen enthalten"
	}
	if c.isURL() {
		u, err := url.Parse(answer)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", "eine Adresse beginnt mit http:// oder https://"
		}
		answer = strings.TrimRight(answer, "/")
	}
	return answer, ""
}

// ask prints a question and reads one line. A secret is not shown while it is typed. It
// returns false when there is nobody (left) to answer.
func (e *env) ask(question string, secret bool) (string, bool) {
	fmt.Fprint(e.out, question)
	restore := func() {}
	if secret && e.hidden {
		if r, ok := hideInput(); ok {
			restore = func() { r(); fmt.Fprintln(e.out) }
		}
	}
	line, err := e.in.ReadString('\n')
	restore()
	if err != nil && line == "" {
		fmt.Fprintln(e.out)
		return "", false
	}
	return strings.TrimSpace(line), true
}

// askCredentials asks for the access data the manifest names and stores what is entered.
// An empty answer keeps what is there. It returns whether a value changed.
func (e *env) askCredentials(m *manifest, onlyMissing bool) bool {
	changed, first := false, true
	for _, c := range m.Config.Credentials {
		if !plainFileName(c.File) {
			e.say("Manifest: Datei %q ist nicht erlaubt", c.File)
			continue
		}
		have := e.credentialValue(c)
		if have != "" && onlyMissing {
			continue
		}
		if first {
			first = false
			e.say("")
			e.say("Zugangsdaten – sie bleiben auf diesem Gerät (%s).", e.configDir())
			e.say("Die Eingabetaste allein behält den vorhandenen Wert; Schlüssel werden beim Tippen nicht angezeigt.")
		}
		for {
			question := c.Label
			switch {
			case have != "" && c.Secret:
				question += " [vorhanden]"
			case have != "":
				question += " [" + have + "]"
			case c.Example != "":
				question += " (z. B. " + c.Example + ")"
			}
			answer, ok := e.ask(question+": ", c.Secret)
			if !ok {
				return changed
			}
			if answer == "" {
				break
			}
			value, problem := c.clean(answer)
			if problem != "" {
				fmt.Fprintln(e.out, "  "+problem)
				continue
			}
			if value != have {
				if err := writeAtomic(filepath.Join(e.configDir(), c.File), []byte(value+"\n"), 0o600); err != nil {
					e.say("✗ %s nicht gespeichert: %v", c.File, err)
				} else {
					changed = true
				}
			}
			break
		}
	}
	return changed
}

// enterCredentials asks for the access data and tries them at once against the services;
// what does not work can be entered again.
func (e *env) enterCredentials(m *manifest, onlyMissing bool) bool {
	changed := e.askCredentials(m, onlyMissing)
	if !changed {
		return false
	}
	for {
		results := e.checkServices(m)
		if len(results) == 0 {
			break
		}
		bad := false
		for _, r := range results {
			if !r.ok {
				e.say("✗ %s", r.text)
				bad = true
			}
		}
		if !bad {
			e.say("✓ Adressen und Schlüssel funktionieren")
			break
		}
		answer, ok := e.ask("Zugangsdaten noch einmal eingeben? [j/N]: ", false)
		if !ok || !strings.HasPrefix(strings.ToLower(answer), "j") {
			break
		}
		e.askCredentials(m, false)
	}
	return true
}

type checkResult struct {
	ok   bool
	text string
}

// checkServices calls every service of the manifest with the address, and where one is
// named the key, from the configuration folder.
func (e *env) checkServices(m *manifest) []checkResult {
	client := &http.Client{Timeout: 10 * time.Second}
	read := func(name string) string {
		return e.credentialValue(credential{File: name})
	}
	var results []checkResult
	for _, c := range m.Checks {
		add := func(ok bool, format string, args ...any) {
			results = append(results, checkResult{ok, c.Name + ": " + fmt.Sprintf(format, args...)})
		}
		base := read(c.URLFile)
		if base == "" {
			add(false, "%s fehlt", c.URLFile)
			continue
		}
		address := strings.TrimRight(base, "/") + c.Path
		req, err := http.NewRequest("GET", address, nil)
		if err != nil {
			add(false, "ungültige Adresse %s", address)
			continue
		}
		req.Header.Set("User-Agent", "brain-setup/"+version)
		if c.KeyFile != "" {
			key := read(c.KeyFile)
			if key == "" {
				add(false, "%s fehlt", c.KeyFile)
				continue
			}
			req.Header.Set("Authorization", "Bearer "+key)
		}
		res, err := client.Do(req)
		if err != nil {
			add(false, "nicht erreichbar (%s)", address)
			continue
		}
		res.Body.Close()
		switch {
		case c.KeyFile != "" && (res.StatusCode == 401 || res.StatusCode == 403):
			add(false, "der Schlüssel aus %s wird abgelehnt (%s, HTTP %d)", c.KeyFile, address, res.StatusCode)
		case c.KeyFile != "" && res.StatusCode >= 300, res.StatusCode >= 500:
			add(false, "meldet einen Fehler (%s, HTTP %d)", address, res.StatusCode)
		case c.KeyFile != "":
			add(true, "erreichbar, Schlüssel angenommen (%s)", address)
		default:
			add(true, "erreichbar (%s)", address)
		}
	}
	return results
}
