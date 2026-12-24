package main

// The manifest: the wanted state of a device, one signed JSON file per channel. It is read
// from an ordered list of sources (a local update server, a folder, GitHub); the files it
// names are looked for beside it first and at their original address otherwise.

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultSource  = "https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/channels"
	manifestSchema = 3
)

type artifact struct {
	File   string `json:"file"`
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size,omitempty"`
}

type product struct {
	Version string `json:"version"`
	// "exact": the device gets exactly this version; "minimum": a newer one is left alone.
	Policy string              `json:"policy,omitempty"`
	Files  map[string]artifact `json:"files"`
}

type setting struct {
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
	// "enforce" (the default): always set. "default": only while the user has not chosen otherwise.
	Mode string `json:"mode,omitempty"`
}

// healthCheck is a service the device must reach: the address from a file in opencode's
// configuration folder, and with keyFile the key from another one, which must be accepted.
type healthCheck struct {
	Name    string `json:"name"`
	URLFile string `json:"urlFile"`
	Path    string `json:"path"`
	KeyFile string `json:"keyFile,omitempty"`
}

// serviceCall names a service by the files of its address and key, plus a path.
type serviceCall struct {
	URLFile     string `json:"urlFile"`
	Path        string `json:"path"`
	KeyFile     string `json:"keyFile"`
	UserKeyFile string `json:"userKeyFile,omitempty"`
}

// credential is a value only this user or this installation has: an address or a key. It is
// asked for at the installation and lies in a file of its own in opencode's configuration
// folder, which opencode.json refers to with {file:…}. It is never part of the manifest.
type credential struct {
	File    string `json:"file"`
	Label   string `json:"label"`
	Secret  bool   `json:"secret,omitempty"`
	Example string `json:"example,omitempty"`
}

type manifest struct {
	Schema   int    `json:"schema"`
	Serial   int64  `json:"serial"`
	Channel  string `json:"channel"`
	Released string `json:"released,omitempty"`
	// Beta: on stable, the serial of the beta it was promoted from (build.mjs --promote).
	Beta int64 `json:"beta,omitempty"`
	// Neuigkeiten: what is new, for the people (neuigkeiten.go); written by build.mjs.
	Neuigkeiten json.RawMessage `json:"neuigkeiten,omitempty"`
	// NewsVersions: the same entries grouped by the version people know (the stand of stable).
	NewsVersions json.RawMessage `json:"neuigkeitenVersionen,omitempty"`
	Deadline     string          `json:"deadline,omitempty"`
	Setup        *product        `json:"setup,omitempty"`
	Opencode     *product        `json:"opencode,omitempty"`
	// "desktop" (opencode's desktop app) is no longer read since 0.36.0: an older manifest's part
	// is ignored, the app brain-setup installed is removed (desktop_alt.go).
	// PortableGit for Windows: Git Bash, where the device has none (gitbash.go).
	Git *product `json:"git,omitempty"`
	// Hex: speech to text for meeting transcripts (hex.go); Apple silicon and Windows.
	Hex *product `json:"hex,omitempty"`
	// The hash of the admin key: without that key nothing on a device is changed.
	Admin  *adminHash `json:"admin,omitempty"`
	Config struct {
		Settings []setting `json:"settings,omitempty"`
		// Paths (JSON pointers) the manifest takes away from opencode.json: a connector it no
		// longer brings (/mcp/servers/<name>) goes with its rules. A version before this one
		// leaves the key alone.
		Remove  []string          `json:"remove,omitempty"`
		Plugins []json.RawMessage `json:"plugins,omitempty"`
		// The zip of a plugin, by its package as Plugins names it: brain-setup unpacks it and
		// names the folder in place of the package (plugins_local.go), so no git is needed.
		PluginFiles map[string]artifact `json:"pluginFiles,omitempty"`
		Credentials []credential        `json:"credentials,omitempty"`
		Files       map[string]string   `json:"files,omitempty"`
	} `json:"config"`
	ReadyTimeout int           `json:"readyTimeoutSeconds,omitempty"`
	Checks       []healthCheck `json:"checks,omitempty"`
	// Services the app asks: who the user is, what the API key cost, where the device
	// reports its state. Addresses and keys come from the credential files.
	Identity *serviceCall `json:"identity,omitempty"`
	Usage    *serviceCall `json:"usage,omitempty"`
	Report   *serviceCall `json:"report,omitempty"`
	// Skills and connectors: levels suggested centrally and whether own connectors are allowed
	// (faehigkeiten.go). Without it own connectors are not allowed.
	Faehigkeiten *capabilityPolicy `json:"faehigkeiten,omitempty"`
	// Chats deleted when unused for a period (aufraeumen.go); without it nothing goes by itself.
	Aufbewahrung *retention `json:"aufbewahrung,omitempty"`
	// ChatFrontend: who draws the chat in the window – "eigen" (the app's own chat view, chatview.js) or
	// "opencode" (opencode's web interface in the frame, the default). A device's own choice wins.
	ChatFrontend string `json:"chatFrontend,omitempty"`
	// Theme: the look of devices without an own choice (look.go, ui/themes.json: brain, warm, klar,
	// fluent, violett); empty or unknown: »brain«. A device's own choice wins.
	Theme string `json:"theme,omitempty"`

	raw, sig []byte
	source   string
	// fromRouter: read from the LLM router, which serves the release's files fresh.
	fromRouter bool
	// localZips: the zip of each plugin folder localizePlugins put into Plugins.
	localZips map[string]artifact
	// localFrom: the package each such folder stands for (the git address of the manifest).
	localFrom map[string]string
}

func (m *manifest) products() []*product {
	var list []*product
	for _, p := range []*product{m.Setup, m.Opencode, m.Git, m.Hex} {
		if p != nil {
			list = append(list, p)
		}
	}
	return list
}

func (m *manifest) deadlinePassed(now time.Time) bool {
	if m.Deadline == "" {
		return false
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, m.Deadline, time.Local); err == nil {
			return !now.Before(t)
		}
	}
	return false
}

var httpClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ResponseHeaderTimeout: 30 * time.Second,
	TLSHandshakeTimeout:   20 * time.Second,
}}

// downloadIdle: a download that sends nothing for this long is broken off (a proxy that holds
// the line open would otherwise stall the update service for good).
var downloadIdle = 60 * time.Second

// idleBody closes the body when no byte came for idle; the read then fails.
type idleBody struct {
	r     io.ReadCloser
	idle  time.Duration
	timer *time.Timer
}

func withIdle(r io.ReadCloser, idle time.Duration) io.ReadCloser {
	b := &idleBody{r: r, idle: idle}
	b.timer = time.AfterFunc(idle, func() { r.Close() })
	return b
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if n > 0 {
		b.timer.Reset(b.idle)
	}
	return n, err
}

func (b *idleBody) Close() error {
	b.timer.Stop()
	return b.r.Close()
}

// openAt opens a file of a source: an http(s) address, a file:// address or a folder.
func openAt(source, name string) (io.ReadCloser, error) {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return openURL(strings.TrimRight(source, "/") + "/" + name)
	}
	dir := source
	if strings.HasPrefix(source, "file://") {
		u, err := url.Parse(source)
		if err != nil {
			return nil, err
		}
		dir = u.Path
		// file:///C:/folder
		if len(dir) > 2 && dir[0] == '/' && dir[2] == ':' {
			dir = dir[1:]
		}
	}
	return os.Open(filepath.Join(dir, filepath.FromSlash(name)))
}

func openURL(address string) (io.ReadCloser, error) {
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "brain-setup/"+version)
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != 200 {
		res.Body.Close()
		return nil, fmt.Errorf("%s: HTTP %d", address, res.StatusCode)
	}
	return withIdle(res.Body, downloadIdle), nil
}

func readAt(source, name string, limit int64) ([]byte, error) {
	r, err := openAt(source, name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s ist zu groß", name)
	}
	return data, nil
}

// verifySignature checks a manifest against the keys built into the program.
func verifySignature(data, sig []byte) error {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(raw) != ed25519.SignatureSize {
		return errors.New("Signatur ist unlesbar")
	}
	for _, key := range trustedKeys {
		pub, err := base64.StdEncoding.DecodeString(key)
		if err == nil && len(pub) == ed25519.PublicKeySize && ed25519.Verify(ed25519.PublicKey(pub), data, raw) {
			return nil
		}
	}
	return errors.New("Signatur stimmt nicht")
}

func parseManifest(data, sig []byte, channel string) (*manifest, error) {
	if err := verifySignature(data, sig); err != nil {
		return nil, err
	}
	m := &manifest{}
	if err := json.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("Manifest ist kein gültiges JSON: %v", err)
	}
	if m.Channel != channel {
		return nil, fmt.Errorf("Manifest gehört zum Kanal %q, verlangt ist %q", m.Channel, channel)
	}
	m.raw, m.sig = data, sig
	return m, nil
}

// loadManifest asks the sources in their order and takes the first one that answers with a
// validly signed manifest that is not older than what this device has already applied.
// updateRouter gives the LLM router's address and this device's API key (llmrouter.url/.key in
// the opencode configuration folder); set by newEnv. Empty: no router.
var updateRouter func() (base, key string)

// routerManifest reads manifest and signature from the router (GET /v1/updates/<channel>.json and
// .sig, router ≥ 0.1.285): fresh, where GitHub's raw files are a copy of up to five minutes. Any
// failure (no router, an older one, offline) leaves the sources to answer.
func routerManifest(channel string) ([]byte, []byte, bool) {
	if updateRouter == nil {
		return nil, nil, false
	}
	base, key := updateRouter()
	if base == "" || key == "" {
		return nil, nil, false
	}
	client := &http.Client{Timeout: 10 * time.Second, Transport: httpClient.Transport}
	get := func(name string, limit int64) ([]byte, error) {
		req, err := http.NewRequest("GET", strings.TrimRight(base, "/")+"/v1/updates/"+name, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("User-Agent", "brain-setup/"+version)
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("HTTP %d", res.StatusCode)
		}
		return io.ReadAll(io.LimitReader(res.Body, limit))
	}
	data, err := get(channel+".json", 4<<20)
	if err != nil {
		return nil, nil, false
	}
	sig, err := get(channel+".json.sig", 4096)
	if err != nil {
		return nil, nil, false
	}
	return data, sig, true
}

// The last manifest this process loaded, per channel and sources: a new state is published as two files (the
// manifest and its signature), and a copy that has one new and one old for a minute or so is not
// valid – the window showed »Problem« right before every update (beta 237: »kein gültiges Manifest
// gefunden« 60 s before the update, on both test devices). For a short spell the last good one
// stands in; a failure that lasts is shown as before.
var (
	manifestMu   sync.Mutex
	lastManifest = map[string]*manifest{}
	manifestFail = map[string]time.Time{}
	manifestHold = 15 * time.Minute
	// only in the long-running window and update service; a single command stays strict
	manifestFallback = false
)

func loadManifest(sources []string, channel string, minSerial int64) (*manifest, []string, error) {
	m, problems, err := loadManifestFresh(sources, channel, minSerial)
	key := channel + "\x00" + strings.Join(sources, "\x00")
	manifestMu.Lock()
	defer manifestMu.Unlock()
	if err == nil {
		lastManifest[key] = m
		delete(manifestFail, key)
		return m, problems, nil
	}
	first, failing := manifestFail[key]
	if !failing {
		first = time.Now()
		manifestFail[key] = first
	}
	if last := lastManifest[key]; manifestFallback && last != nil && last.Serial >= minSerial && time.Since(first) < manifestHold {
		// parsed anew from its signed bytes: callers change the manifest they get (local plugin paths)
		if again, perr := parseManifest(last.raw, last.sig, channel); perr == nil {
			again.source, again.fromRouter = last.source, last.fromRouter
			return again, append(problems, "Manifest gerade nicht lesbar ("+err.Error()+") – der zuletzt geladene Stand gilt weiter"), nil
		}
	}
	return nil, problems, err
}

func loadManifestFresh(sources []string, channel string, minSerial int64) (*manifest, []string, error) {
	// The router first: a new state at once. Its files are checked like any source's – the
	// signature makes them genuine; the large files still come from their addresses.
	var fromRouter *manifest
	if data, sig, ok := routerManifest(channel); ok {
		if m, err := parseManifest(data, sig, channel); err == nil && m.Serial >= minSerial {
			if len(sources) > 0 {
				m.source = sources[0]
			}
			m.fromRouter = true
			// A copy on the router somebody forgot to renew must not hide a newer state: now and
			// then the sources are asked too, and the higher state wins.
			if time.Since(sourcesAsked) < sourcesEvery {
				return m, nil, nil
			}
			fromRouter = m
		}
	}
	if fromRouter != nil {
		sourcesAsked = time.Now()
		if other, _, err := loadFromSources(sources, channel, fromRouter.Serial+1); err == nil && other.Serial > fromRouter.Serial {
			return other, []string{fmt.Sprintf("der Router hat Stand %d, die Quelle schon %d", fromRouter.Serial, other.Serial)}, nil
		}
		return fromRouter, nil, nil
	}
	return loadFromSources(sources, channel, minSerial)
}

// sourcesAsked: when the sources were last asked although the router answered.
var (
	sourcesAsked time.Time
	sourcesEvery = 30 * time.Minute
)

func loadFromSources(sources []string, channel string, minSerial int64) (*manifest, []string, error) {
	var problems []string
	// GitHub's raw files are a copy of up to five minutes (max-age=300); a query or no-cache does
	// not get past it (tried 2026-12-03): a new state shows up to five minutes late.
	for _, source := range sources {
		data, err := readAt(source, channel+".json", 4<<20)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", source, err))
			continue
		}
		sig, err := readAt(source, channel+".json.sig", 4096)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: Signatur fehlt (%v)", source, err))
			continue
		}
		m, err := parseManifest(data, sig, channel)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", source, err))
			continue
		}
		if m.Serial < minSerial {
			problems = append(problems, fmt.Sprintf("%s: Stand %d ist älter als der schon angewandte Stand %d", source, m.Serial, minSerial))
			continue
		}
		m.source = source
		return m, problems, nil
	}
	return nil, problems, errors.New("kein gültiges Manifest gefunden")
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fetchArtifact puts a file of the manifest into dir, checked against its checksum. Mirrors
// (every source but GitHub) are asked first under files/<name>; the checksum comes from the
// signed manifest, so it does not matter who delivers the bytes.
// onBytes, if given, hears how far a download is (done, total in bytes); done < 0 says it broke off.
// notLoaded marks a file no source gave; the update service tells such a failure from a bad version
// by it (agent.go onlyDownloads).
const notLoaded = "nicht zu bekommen"

func fetchArtifact(a artifact, sources []string, dir string, progress func(string), onBytes func(done, total int64)) (string, error) {
	if a.File == "" || a.File != filepath.Base(a.File) || len(a.SHA256) != 64 {
		return "", fmt.Errorf("ungültiger Eintrag im Manifest: %q", a.File)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	dest := filepath.Join(dir, a.File)
	if sum, err := fileSHA256(dest); err == nil && sum == a.SHA256 {
		return dest, nil
	}
	type origin struct {
		label string
		open  func() (io.ReadCloser, error)
	}
	var origins []origin
	for _, source := range sources {
		if source == defaultSource {
			continue
		}
		source := source
		origins = append(origins, origin{source, func() (io.ReadCloser, error) { return openAt(source, "files/"+a.File) }})
	}
	if a.URL != "" {
		origins = append(origins, origin{a.URL, func() (io.ReadCloser, error) { return openURL(a.URL) }})
	}
	var problems []string
	for _, o := range origins {
		r, err := o.open()
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		if progress != nil {
			size := ""
			if a.Size > 0 {
				size = " (" + strconv.FormatInt(a.Size>>20, 10) + " MB)"
			}
			progress(fmt.Sprintf("lade %s%s von %s", a.File, size, o.label))
		}
		part := dest + ".part"
		f, err := os.Create(part)
		if err != nil {
			r.Close()
			return "", err
		}
		h := sha256.New()
		var sink io.Writer = io.MultiWriter(f, h)
		if onBytes != nil {
			sink = &countingWriter{w: sink, total: a.Size, report: onBytes}
		}
		_, err = io.Copy(sink, r)
		r.Close()
		if onBytes != nil {
			if err != nil {
				onBytes(-1, a.Size)
			} else {
				onBytes(a.Size, a.Size)
			}
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && hex.EncodeToString(h.Sum(nil)) != a.SHA256 {
			err = fmt.Errorf("%s: Prüfsumme stimmt nicht", o.label)
		}
		if err != nil {
			os.Remove(part)
			problems = append(problems, err.Error())
			continue
		}
		if err := os.Rename(part, dest); err != nil {
			return "", err
		}
		return dest, nil
	}
	return "", fmt.Errorf("%s "+notLoaded+": %s", a.File, strings.Join(problems, "; "))
}

// compareVersions orders dotted numbers: -1, 0 or 1.
func compareVersions(a, b string) int {
	x, y := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(x) || i < len(y); i++ {
		var p, q int
		if i < len(x) {
			p, _ = strconv.Atoi(strings.SplitN(x[i], "-", 2)[0])
		}
		if i < len(y) {
			q, _ = strconv.Atoi(strings.SplitN(y[i], "-", 2)[0])
		}
		if p != q {
			if p < q {
				return -1
			}
			return 1
		}
	}
	return 0
}

// wants says whether a product has to be installed over what is there.
func (p *product) wants(installed, fallbackPolicy string) bool {
	if installed == "" {
		return true
	}
	policy := p.Policy
	if policy == "" {
		policy = fallbackPolicy
	}
	if policy == "minimum" {
		return compareVersions(installed, p.Version) < 0
	}
	return compareVersions(installed, p.Version) != 0
}

// countingWriter passes the bytes on and tells how many went through.
type countingWriter struct {
	w      io.Writer
	done   int64
	total  int64
	report func(done, total int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.done += int64(n)
	if c.done < c.total {
		c.report(c.done, c.total)
	}
	return n, err
}
