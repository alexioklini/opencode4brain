package main

// The state of the device in one structure: what the app shows, and what the device
// reports to the router. Collecting it changes nothing on the device.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type componentStatus struct {
	Installed string `json:"installed"`
	Wanted    string `json:"wanted"`
	Policy    string `json:"policy,omitempty"`
	Place     string `json:"place,omitempty"`
	Running   bool   `json:"running,omitempty"`
}

// current: the installed version satisfies the wanted one.
func (c componentStatus) current() bool {
	if c.Wanted == "" {
		return true
	}
	if c.Installed == "" {
		return false
	}
	if c.Policy == "minimum" {
		return compareVersions(c.Installed, c.Wanted) >= 0
	}
	return c.Installed == c.Wanted
}

type pluginStatus struct {
	Package string `json:"package"`
	Name    string `json:"name"`
	Tag     string `json:"tag"`
	Status  string `json:"status"`
	Error   string `json:"error,omitempty"`
}

type credentialStatus struct {
	File    string `json:"file"`
	Label   string `json:"label"`
	Secret  bool   `json:"secret"`
	Example string `json:"example,omitempty"`
	Present bool   `json:"present"`
	// Only an address is shown; a key never leaves the device.
	Value string `json:"value,omitempty"`
}

type costPeriod struct {
	Requests     int     `json:"requests"`
	CostUSD      float64 `json:"cost_usd"`
	CostListUSD  float64 `json:"cost_list_usd"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
}

type costs struct {
	Key struct{ Name string } `json:"key"`
	// "user": only this person's requests (manifest usage.userKeyFile, router 0.1.311); else the key's
	Scope    string                `json:"scope"`
	Currency string                `json:"currency"`
	Periods  map[string]costPeriod `json:"periods"`
	Complete bool                  `json:"complete"`
	// Budget: the key's budget and this person's guide (router 0.1.313, key_budget.py), passed on
	// to the window as it comes.
	Budget json.RawMessage `json:"budget,omitempty"`
}

type userInfo struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Teams       []string `json:"teams"`
}

type deviceStatus struct {
	Version   string `json:"version"`
	Installed bool   `json:"installed"` // this program is in its place
	Platform  string `json:"platform"`
	Hostname  string `json:"hostname"`
	OS        string `json:"os"`
	// ok · update (something to bring up to date) · problem · setup (not set up yet)
	Applied  int64  `json:"applied"` // the state this device has taken in (shown beside the name)
	Overall  string `json:"overall"`
	Headline string `json:"headline"`
	Manifest struct {
		Serial  int64  `json:"serial"`
		Channel string `json:"channel"`
		Error   string `json:"error,omitempty"`
	} `json:"manifest"`
	Setup   componentStatus `json:"setup"`
	CLI     componentStatus `json:"cli"`
	Desktop componentStatus `json:"desktop"`
	Config  struct {
		Path   string `json:"path"`
		Exists bool   `json:"exists"`
		Valid  bool   `json:"valid"`
		Error  string `json:"error,omitempty"`
	} `json:"config"`
	Credentials []credentialStatus `json:"credentials"`
	Service     struct {
		Running  bool   `json:"running"`
		Sessions int    `json:"sessions"`
		Error    string `json:"error,omitempty"`
	} `json:"service"`
	Plugins    []pluginStatus   `json:"plugins"`
	Checks     []checkResult    `json:"checks"`
	Deviations []string         `json:"deviations"`
	Problems   []string         `json:"problems"`
	User       *userInfo        `json:"user,omitempty"`
	Costs      *costs           `json:"costs,omitempty"`
	CostsError string           `json:"costs_error,omitempty"`
	OtherCLI   *foreignCLI      `json:"other_cli,omitempty"`
	Python     *pythonEnvStatus `json:"python,omitempty"`
	// The update service: its view (agent.json), whether it is alive, whether it is set up.
	Agent          *agentInfo `json:"agent,omitempty"`
	AgentRunning   bool       `json:"agent_running"`
	AgentInstalled bool       `json:"agent_installed"`
	// An update that failed and was taken back; the service does not try this state again.
	Failed *struct {
		Serial int64  `json:"serial"`
		At     string `json:"at"`
		Reason string `json:"reason"`
	} `json:"failed,omitempty"`
	Autostart  bool     `json:"autostart"`
	AutoUpdate bool     `json:"auto_update"`
	Channel    string   `json:"channel"`
	Sources    []string `json:"sources"`
	CheckedAt  string   `json:"checked_at"`

	manifest *manifest
}

// MarshalJSON of checkResult: the app reads these fields.
func (c checkResult) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		OK   bool   `json:"ok"`
		Text string `json:"text"`
	}{c.ok, c.text})
}

var pluginTag = regexp.MustCompile(`#([^:]+)`)

func pluginLabel(pkg string) (string, string) {
	if localPlugin(pkg) {
		base := strings.TrimRight(strings.ReplaceAll(pkg, `\`, "/"), "/")
		if m := pluginFolderVersion.FindStringSubmatch(base); m != nil {
			return m[1][strings.LastIndex(m[1], "/")+1:], m[2]
		}
		return base[strings.LastIndex(base, "/")+1:], ""
	}
	name := pkg
	if i := strings.LastIndex(strings.Split(pkg, "#")[0], "/"); i >= 0 {
		name = strings.TrimSuffix(strings.Split(pkg, "#")[0][i+1:], ".git")
	}
	if strings.Contains(pkg, "::path:") {
		name += " (" + pkg[strings.Index(pkg, "::path:")+7:] + ")"
	}
	tag := ""
	if m := pluginTag.FindStringSubmatch(pkg); m != nil {
		tag = m[1]
	}
	return name, tag
}

// collectStatus looks at everything without changing anything. withServices adds the
// calls to router and PII service (costs, user, checks).
func collectStatus(e *env, withServices bool) *deviceStatus {
	s := &deviceStatus{Version: version, Platform: e.platform(), CheckedAt: e.now().Format(time.RFC3339)}
	s.Hostname, _ = os.Hostname()
	s.OS = e.osDescription()
	s.Installed = exists(e.selfPath())
	s.Autostart = e.autostartEnabled()
	set, st := e.loadSettings(), e.loadState()
	s.Channel, s.Sources = set.Channel, set.Sources
	s.AutoUpdate = set.autoUpdate()
	s.Applied = st.Serial

	m, _, err := loadManifest(set.Sources, set.Channel, st.Serial)
	if err != nil {
		s.Manifest.Error = err.Error()
	} else {
		e.localizePlugins(m)
		s.manifest = m
		s.Manifest.Serial, s.Manifest.Channel = m.Serial, m.Channel
	}

	s.Setup = componentStatus{Installed: version}
	s.CLI = componentStatus{Installed: e.cliVersion()}
	if s.CLI.Installed != "" {
		s.OtherCLI = e.foreignCLI()
	}
	// opencode's old desktop app: only reported while it is still there (desktop_alt.go removes it)
	desktop, place := e.desktopVersion()
	s.Desktop = componentStatus{Installed: desktop, Place: place}
	if m != nil {
		if m.Setup != nil {
			s.Setup.Wanted, s.Setup.Policy = m.Setup.Version, "minimum"
		}
		if m.Opencode != nil {
			s.CLI.Wanted, s.CLI.Policy = m.Opencode.Version, orDefault(m.Opencode.Policy, "exact")
		}
	}

	file := e.configFile()
	s.Config.Path = file
	if data, err := os.ReadFile(file); err == nil {
		s.Config.Exists = true
		if _, err := openDocument(string(data)); err != nil {
			s.Config.Error = describeSyntaxError(string(data), err)
		} else {
			s.Config.Valid = true
		}
	}

	if m != nil {
		for _, c := range m.Config.Credentials {
			value := e.credentialValue(c)
			entry := credentialStatus{File: c.File, Label: c.Label, Secret: c.Secret, Example: c.Example, Present: value != ""}
			if !c.Secret && c.isURL() {
				entry.Value = value
			}
			s.Credentials = append(s.Credentials, entry)
		}
	}

	var states map[string]pluginState
	if s.CLI.Installed != "" {
		if n, err := e.activeSessions(); err != nil {
			s.Service.Error = shortError(err)
		} else {
			s.Service.Running, s.Service.Sessions = true, n
			states = e.loadedPlugins()
		}
	}
	if m != nil {
		for _, entry := range m.Config.Plugins {
			pkg := pluginPackage(entry)
			name, tag := pluginLabel(pkg)
			p := pluginStatus{Package: pkg, Name: name, Tag: tag}
			if st, ok := states[pluginTarget(pkg)]; ok {
				p.Status, p.Error = st.Status, st.Error
			} else if s.Service.Running && states != nil {
				p.Status = "missing"
			}
			s.Plugins = append(s.Plugins, p)
		}
	}

	// What a run would change: the runner's own comparison, without output.
	if m != nil && m.Schema == manifestSchema {
		quiet := *e
		quiet.out, quiet.log = io.Discard, io.Discard
		r := &runner{e: &quiet, m: m, st: st, set: set, dry: true}
		r.run()
		// The plugins have their own place in the status.
		for _, d := range r.deviations {
			if !strings.HasPrefix(d, "Plugin ") {
				s.Deviations = append(s.Deviations, d)
			}
		}
		s.Problems = r.problems
		// A plugin of the new state is not loaded before the update writes it: that is the
		// update itself, not a problem (the runner names load failures only when nothing
		// else differs).
		if pendingUpdate(r.deviations) {
			for i, p := range s.Plugins {
				if p.Status == "missing" {
					s.Plugins[i].Status = "update"
					s.Deviations = append(s.Deviations, fmt.Sprintf("Plugin %s %s: neue Version", p.Name, p.Tag))
				}
			}
		}
		// A newer brain-setup is an update too (it is not the runner's part: selfUpdate comes first).
		if m.Setup != nil && version != "dev" && compareVersions(version, m.Setup.Version) < 0 {
			s.Deviations = append(s.Deviations, fmt.Sprintf("brain-setup: %s → %s", version, m.Setup.Version))
		}
	} else if m != nil {
		s.Deviations = append(s.Deviations, fmt.Sprintf("neues Manifest-Format %d: brain-setup muss aktualisiert werden", m.Schema))
	}
	s.Agent = e.readAgent()
	s.AgentRunning = s.Agent.alive(e.now())
	s.AgentInstalled = e.agentInstalled()
	if m != nil && st.FailedSerial != 0 && st.FailedSerial >= m.Serial && len(s.Deviations) > 0 {
		s.Failed = &struct {
			Serial int64  `json:"serial"`
			At     string `json:"at"`
			Reason string `json:"reason"`
		}{st.FailedSerial, st.FailedAt, st.FailedReason}
	}
	// only where the plugin that sets it up is configured
	for _, p := range s.Plugins {
		if name := piiPackageName(p.Package); name == "opencode4brain" || strings.HasPrefix(name, "opencode4brain-") {
			s.Python = e.pythonEnvState(s.CLI.Installed != "", s.Service.Running, e.now())
		}
	}
	if m != nil && withServices {
		s.Checks = e.checkServices(m)
		s.User = e.fetchUser(m)
		s.Costs, s.CostsError = e.fetchCosts(m)
	}
	s.assess()
	return s
}

// pendingUpdate: the dry run found something to change besides plugins that fail to load.
func pendingUpdate(deviations []string) bool {
	for _, d := range deviations {
		if !strings.HasPrefix(d, "Plugin ") || !(strings.Contains(d, ": nicht geladen") || strings.Contains(d, ": Fehler: ")) {
			return true
		}
	}
	return false
}

// pluginBad: a plugin that should be loaded and is not (one waiting for the update is fine).
func pluginBad(status string) bool {
	return status != "" && status != "active" && status != "update"
}

// pluginRetryDelay: the pause before asking a service that answered without our plugins again.
var pluginRetryDelay = 5 * time.Second

// loadedPlugins: the plugins the service has loaded, by target. A service that answers with none
// of ours (only its own built-in ones) is still starting – right after a restart opencode
// answers before it has read the configuration; asked again a few times, and if it stays so,
// nil: the plugins count as unknown, not as missing (seen on mac-test after a restart, beta 110).
func (e *env) loadedPlugins() map[string]pluginState {
	for try := 0; ; try++ {
		states, err := e.pluginStates()
		if err == nil && len(states) > 0 {
			return states
		}
		if try >= 2 || pluginRetryDelay <= 0 {
			return nil
		}
		time.Sleep(pluginRetryDelay)
	}
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

func shortError(err error) string {
	text := err.Error()
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}

// updatingNow: the update service is installing or restarting right now (a fresh heartbeat): the
// opencode service is stopped on purpose then and is no problem (win-test showed »Problem« for 4 s
// during »Update wird abgeschlossen«, beta 239).
func (s *deviceStatus) updatingNow() bool {
	if s.Agent == nil || (s.Agent.State != "updating" && s.Agent.State != "restarting") {
		return false
	}
	beat, err := time.Parse(time.RFC3339, s.Agent.Beat)
	return err != nil || time.Since(beat) < 3*time.Minute
}

// assess sets Overall and Headline.
func (s *deviceStatus) assess() {
	missing := false
	for _, c := range s.Credentials {
		missing = missing || !c.Present
	}
	bad := len(s.Problems) > 0 || s.Manifest.Error != "" || (s.Config.Exists && !s.Config.Valid)
	for _, c := range s.Checks {
		bad = bad || !c.ok
	}
	for _, p := range s.Plugins {
		bad = bad || pluginBad(p.Status)
	}
	if s.CLI.Installed != "" && !s.Service.Running && !s.updatingNow() {
		bad = true
	}
	bad = bad || s.OtherCLI != nil || s.Failed != nil || s.Python.problem() != ""
	switch {
	case s.CLI.Installed == "" || !s.Config.Exists || missing:
		s.Overall, s.Headline = "setup", "Brain-Agent ist nicht eingerichtet"
	case bad:
		s.Overall, s.Headline = "problem", "Es gibt Probleme"
		if s.Failed != nil && len(s.problemList()) == 1 {
			s.Headline = "Update gescheitert"
		}
	case len(s.Deviations) > 0:
		s.Overall, s.Headline = "update", "Neue Version da"
		if s.AgentRunning && s.Agent != nil {
			switch s.Agent.State {
			case "waiting":
				s.Headline = "Neue Version da – Update ausstehend"
			case "updating":
				s.Headline = "Update wird eingespielt"
			case "forced":
				s.Headline = "Update angeordnet"
			}
		}
	default:
		s.Overall, s.Headline = "ok", "Alles in Ordnung"
	}
}

// problemList: everything that is wrong, in words, for the overview and the router.
func (s *deviceStatus) problemList() []string {
	var list []string
	if s.Manifest.Error != "" {
		list = append(list, "Manifest: "+s.Manifest.Error)
	}
	if s.Config.Exists && !s.Config.Valid {
		list = append(list, "opencode.json ist kein gültiges JSON: "+s.Config.Error)
	}
	if s.CLI.Installed != "" && !s.Service.Running && !s.updatingNow() {
		list = append(list, "opencode-Dienst antwortet nicht")
	}
	if s.OtherCLI != nil {
		list = append(list, s.OtherCLI.describe())
	}
	if p := s.Python.problem(); p != "" {
		list = append(list, p)
	}
	if s.Failed != nil {
		list = append(list, fmt.Sprintf("Update auf Stand %d gescheitert und zurückgenommen: %s", s.Failed.Serial, orDefault(s.Failed.Reason, "ohne Angabe")))
	}
	for _, p := range s.Plugins {
		if pluginBad(p.Status) {
			list = append(list, fmt.Sprintf("Plugin %s %s: %s", p.Name, p.Tag, orDefault(p.Error, p.Status)))
		}
	}
	for _, c := range s.Checks {
		if !c.ok {
			list = append(list, c.text)
		}
	}
	return append(list, s.Problems...)
}

// call asks a service named in the manifest with the address and key from the
// credential files.
func (e *env) call(c *serviceCall, method, query string, body []byte, out any) error {
	if c == nil {
		return fmt.Errorf("im Manifest nicht vorgesehen")
	}
	base := e.credentialValue(credential{File: c.URLFile})
	key := e.credentialValue(credential{File: c.KeyFile})
	if base == "" || key == "" {
		return fmt.Errorf("Zugangsdaten fehlen")
	}
	address := strings.TrimRight(base, "/") + c.Path
	if query != "" {
		address += "?" + query
	}
	var reader io.Reader
	if body != nil {
		reader = strings.NewReader(string(body))
	}
	req, err := http.NewRequest(method, address, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "brain-setup/"+version)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.UserKeyFile != "" {
		if user := e.credentialValue(credential{File: c.UserKeyFile}); user != "" {
			req.Header.Set("x-user-token", user)
		}
	}
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("nicht erreichbar")
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	switch {
	case res.StatusCode == 404:
		return fmt.Errorf("der Dienst kennt diese Abfrage nicht (HTTP 404)")
	case res.StatusCode == 401 || res.StatusCode == 403:
		return fmt.Errorf("Schlüssel abgelehnt (HTTP %d)", res.StatusCode)
	case res.StatusCode >= 300:
		return fmt.Errorf("HTTP %d", res.StatusCode)
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (e *env) fetchUser(m *manifest) *userInfo {
	var answer struct {
		User struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
			Teams       []struct {
				Name string `json:"name"`
			} `json:"teams"`
		} `json:"user"`
		Teams []struct {
			Name string `json:"name"`
		} `json:"teams"`
	}
	if m.Identity == nil || e.call(m.Identity, "GET", "", nil, &answer) != nil || answer.User.Name == "" {
		return nil
	}
	u := &userInfo{Name: answer.User.Name, DisplayName: orDefault(answer.User.DisplayName, answer.User.Name)}
	for _, t := range append(answer.User.Teams, answer.Teams...) {
		u.Teams = append(u.Teams, t.Name)
	}
	return u
}

func (e *env) fetchCosts(m *manifest) (*costs, string) {
	if m.Usage == nil {
		return nil, ""
	}
	query := url.Values{}
	if zone := e.timeZoneName(); zone != "" {
		query.Set("tz", zone)
	} else {
		_, offset := e.now().Zone()
		query.Set("utc_offset_minutes", fmt.Sprint(offset/60))
	}
	var c costs
	if err := e.call(m.Usage, "GET", query.Encode(), nil, &c); err != nil {
		return nil, err.Error()
	}
	return &c, ""
}

// timeZoneName is the IANA name of the local zone where the system tells it.
func (e *env) timeZoneName() string {
	if tz := os.Getenv("TZ"); tz != "" && !strings.HasPrefix(tz, ":") && strings.Contains(tz, "/") {
		return tz
	}
	if runtime.GOOS == "windows" {
		return ""
	}
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	if i := strings.Index(target, "zoneinfo/"); i >= 0 {
		return target[i+len("zoneinfo/"):]
	}
	return ""
}

var addressPattern = regexp.MustCompile(`https?://[^\s)]+`)

// report tells the router the state of this device. Addresses and keys are not part
// of it; an address inside a message is replaced.
func (e *env) report(s *deviceStatus) error {
	if s.manifest == nil || s.manifest.Report == nil || os.Getenv("BRAIN_SETUP_NO_REPORT") != "" { // tests on a real device
		return nil
	}
	// While the update service brings a state in, opencode restarts and its plugins are briefly
	// not loaded: what the window or a terminal sees then is no state of the device. The service
	// reports itself once it is through.
	if a := e.readAgent(); a != nil && a.PID != os.Getpid() && a.alive(e.now()) && (a.State == "updating" || a.State == "restarting") {
		return nil
	}
	st := e.loadState()
	if st.DeviceID == "" {
		raw := make([]byte, 12)
		rand.Read(raw)
		st.DeviceID = hex.EncodeToString(raw)
		if err := e.saveState(st); err != nil {
			return err
		}
	}
	clean := func(list []string) []string {
		out := []string{}
		for _, item := range list {
			item = addressPattern.ReplaceAllString(item, "<Adresse>")
			item = strings.ReplaceAll(item, e.home, "~")
			out = append(out, item)
		}
		return out
	}
	plugins := []map[string]string{}
	for _, p := range s.Plugins {
		plugins = append(plugins, map[string]string{"package": p.Package, "status": p.Status, "error": p.Error})
	}
	body, _ := json.Marshal(map[string]any{
		"device_id": st.DeviceID, "hostname": s.Hostname, "os": s.OS, "overall": s.Overall,
		"setup":    map[string]string{"installed": s.Setup.Installed, "wanted": s.Setup.Wanted},
		"cli":      map[string]string{"installed": s.CLI.Installed, "wanted": s.CLI.Wanted},
		"desktop":  map[string]string{"installed": s.Desktop.Installed, "wanted": s.Desktop.Wanted},
		"plugins":  plugins,
		"manifest": map[string]any{"serial": s.Manifest.Serial, "channel": s.Manifest.Channel},
		"service":  map[string]bool{"running": s.Service.Running},
		"problems": clean(s.problemList()), "deviations": clean(s.Deviations), "checked_at": s.CheckedAt,
		"agent": agentReport(s, clean),
	})
	return e.call(s.manifest.Report, "POST", "", body, nil)
}

// agentReport: the service's view for the router's device page.
func agentReport(s *deviceStatus, clean func([]string) []string) map[string]any {
	r := map[string]any{"running": s.AgentRunning, "installed": s.AgentInstalled}
	if a := s.Agent; a != nil {
		text := clean([]string{a.Text})
		r["state"], r["text"], r["auto"] = a.State, text[0], a.Auto
		if !s.AgentRunning {
			r["state"] = "stopped"
		}
		if a.LastUpdate != "" {
			r["last_update"] = a.LastUpdate
		}
	}
	if s.Failed != nil {
		r["failed_serial"] = s.Failed.Serial
	}
	return r
}

// reportQuietly: after a run at the terminal; nothing of it is shown.
func reportQuietly(e *env) {
	quiet := *e
	quiet.out, quiet.log = io.Discard, io.Discard
	quiet.report(collectStatus(&quiet, true))
}

var _ = filepath.Join
