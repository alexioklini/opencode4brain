package main

// Settings, in this order (the first that names a value wins):
//  1. the environment (MAIL_QUELLE, MAIL_GRAPH_TENANT, MAIL_GRAPH_CLIENT_ID) – tests, development;
//  2. what the user entered in Brain Agent under Skills → Mail und Kalender → Zugangsdaten:
//     <config>/skill-zugang/mail-kalender.env (KEY=value, written by brain-setup, setup/zugang.go);
//  3. the bank's central values: <config>/mail-kalender.json, written by brain-setup from the
//     manifest (config.files) – tenant and client id of the app registration, never a secret.
// No secret is read from any of them: a Graph sign-in lives in the system's own store (token.go).

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

type Config struct {
	Quelle        string // outlook, apple, graph; "" = the one of this system
	GraphTenant   string // "organizations" (work accounts), "consumers" (personal) or the tenant id
	GraphClientID string
	Dir           string // opencode's configuration folder
	Raumliste     string // the address list of the rooms (Outlook), when not »Alle Räume« / »All Rooms«
}

// defaultClientID: Microsoft's public client "Microsoft Graph Command Line Tools" – for trying
// the Graph path with one's own account only. The bank registers its own app (docs/plan-mail-kalender.md).
const defaultClientID = "14d82eec-204b-4c2f-b7e8-296a70dab67e"

func configDir() string {
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "opencode")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "opencode")
}

func loadConfig() Config {
	c := Config{Dir: configDir()}
	var central struct {
		Quelle    string `json:"quelle"`
		Raumliste string `json:"raumliste"`
		Graph     struct {
			Tenant   string `json:"tenant"`
			ClientID string `json:"clientId"`
		} `json:"graph"`
	}
	if data, err := os.ReadFile(filepath.Join(c.Dir, "mail-kalender.json")); err == nil {
		_ = json.Unmarshal(data, &central)
	}
	user := readEnvFile(filepath.Join(c.Dir, "skill-zugang", "mail-kalender.env"))
	pick := func(key, centralValue string) string {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			return v
		}
		if v := strings.TrimSpace(user[key]); v != "" {
			return v
		}
		return strings.TrimSpace(centralValue)
	}
	c.Quelle = strings.ToLower(pick("MAIL_QUELLE", central.Quelle))
	c.GraphTenant = pick("MAIL_GRAPH_TENANT", central.Graph.Tenant)
	c.GraphClientID = pick("MAIL_GRAPH_CLIENT_ID", central.Graph.ClientID)
	c.Raumliste = pick("MAIL_RAUMLISTE", central.Raumliste)
	if c.GraphTenant == "" {
		c.GraphTenant = "organizations"
	}
	if c.GraphClientID == "" {
		c.GraphClientID = defaultClientID
	}
	return c
}

// readEnvFile: KEY=value lines as setup/zugang.go writes them; comments and blanks skipped.
func readEnvFile(path string) map[string]string {
	out := map[string]string{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return out
}

// sourceName: the source to use – the setting, else Outlook on Windows and Apple Mail on a Mac.
func (c Config) sourceName() string {
	switch c.Quelle {
	case "outlook", "apple", "graph":
		return c.Quelle
	}
	if runtime.GOOS == "darwin" {
		return "apple"
	}
	return "outlook"
}
