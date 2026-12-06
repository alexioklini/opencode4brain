//go:build !windows

package main

// The cache probe (docs/plan-skills-konnektoren.md, »Cache-stabil«): switching a skill or a
// connector in a running chat over the routes of this app must not change the beginning of the
// conversation – the system text and every earlier message stay, opencode only appends.
//
// It needs a real opencode and python3, so it runs only when asked for:
//
//	cd setup && BRAIN_SETUP_NO_AGENT=1 BRAIN_SETUP_CACHE_PROBE=/path/to/an/empty/scratch/folder go test -run TestCacheProbe -v .
//
// (opencode is taken from ~/.opencode/bin/opencode, or from BRAIN_SETUP_CACHE_PROBE_OPENCODE.)
//
// It starts a service of its own (own configuration and data in the scratch folder, free ports,
// password of its own), the stand-in for a model and the test connector of
// tools/konnektoren_vorpruefung, and ends them again. The user's service and ~/.config/opencode
// are not touched. Run it again after every update of opencode.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"testing"
	"time"
)

type probeRequest struct {
	Tools    json.RawMessage   `json:"tools"`
	Messages []json.RawMessage `json:"messages"`
}

func sameValue(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// stableStart: are the tools and every message of a the unchanged beginning of b?
func stableStart(a, b probeRequest) bool {
	if !(len(a.Tools) == 0 && len(b.Tools) == 0) && !sameValue(a.Tools, b.Tools) {
		return false
	}
	if len(b.Messages) < len(a.Messages) {
		return false
	}
	for i := range a.Messages {
		if !sameValue(a.Messages[i], b.Messages[i]) {
			return false
		}
	}
	return true
}

func (r probeRequest) system() string {
	var out []string
	for _, m := range r.Messages {
		var msg struct {
			Role string `json:"role"`
		}
		if json.Unmarshal(m, &msg) == nil && msg.Role == "system" {
			out = append(out, string(m))
		}
	}
	return strings.Join(out, "\n")
}

func (r probeRequest) after(a probeRequest) string {
	var out []string
	for _, m := range r.Messages[len(a.Messages):] {
		out = append(out, string(m))
	}
	return strings.Join(out, "\n")
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestCacheProbe(t *testing.T) {
	scratch := os.Getenv("BRAIN_SETUP_CACHE_PROBE")
	if scratch == "" {
		t.Skip("set BRAIN_SETUP_CACHE_PROBE to a scratch folder to run the probe")
	}
	if runtime.GOOS == "windows" {
		t.Skip("not on Windows")
	}
	// The tests keep the computer's own opencode out of the search path (TestMain): name it, or
	// the usual place is taken.
	opencode := os.Getenv("BRAIN_SETUP_CACHE_PROBE_OPENCODE")
	if opencode == "" {
		user, _ := os.UserHomeDir()
		opencode = filepath.Join(user, ".opencode", "bin", "opencode")
	}
	if !exists(opencode) {
		t.Skipf("no opencode at %s (set BRAIN_SETUP_CACHE_PROBE_OPENCODE)", opencode)
	}
	scratch, _ = filepath.Abs(scratch)
	tools, _ := filepath.Abs(filepath.Join("..", "tools", "konnektoren_vorpruefung"))
	if !exists(filepath.Join(tools, "mock_llm.py")) {
		t.Fatalf("%s is missing", tools)
	}
	cfg := filepath.Join(scratch, "cfg", "opencode")
	llm := filepath.Join(scratch, "llm")
	for _, dir := range []string{llm, filepath.Join(scratch, "work"), filepath.Join(scratch, "app-state", "opencode")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old, _ := filepath.Glob(filepath.Join(llm, "req-*.json"))
	for _, f := range old {
		os.Remove(f)
	}
	skill, _ := os.ReadFile(filepath.Join(tools, "skills", "probe-skill", "SKILL.md"))
	put(t, filepath.Join(cfg, "skills", "probe-skill", "SKILL.md"), string(skill))
	os.Remove(filepath.Join(cfg, capFile))
	portLLM, portOC := freePort(t), freePort(t)
	conf := map[string]any{
		"provider": map[string]any{"probe": map[string]any{"npm": "@ai-sdk/openai-compatible", "name": "Attrappe",
			"options": map[string]any{"baseURL": fmt.Sprintf("http://127.0.0.1:%d/v1", portLLM), "apiKey": "x"},
			"models":  map[string]any{"mock": map[string]any{"name": "Mock", "limit": map[string]int{"context": 100000, "output": 8000}}}}},
		"enabled_providers": []string{"probe"},
		"model":             "probe/mock",
		"mcp":               map[string]any{"probe": map[string]any{"type": "local", "command": []string{"python3", filepath.Join(tools, "probe_mcp.py")}, "enabled": true}},
	}
	raw, _ := json.MarshalIndent(conf, "", "  ")
	put(t, filepath.Join(cfg, "opencode.json"), string(raw)+"\n")

	const password = "cache-probe"
	childEnv := append(os.Environ(), "OPENCODE_DISABLE_CLAUDE_CODE=1", "OPENCODE_SERVER_PASSWORD="+password,
		"XDG_CONFIG_HOME="+filepath.Join(scratch, "cfg"), "XDG_DATA_HOME="+filepath.Join(scratch, "data"),
		"XDG_STATE_HOME="+filepath.Join(scratch, "state"), "XDG_CACHE_HOME="+filepath.Join(scratch, "cache"))
	start := func(log string, dir string, name string, args ...string) {
		t.Helper()
		out, err := os.Create(filepath.Join(scratch, log))
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(name, args...)
		cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr = childEnv, dir, out, out
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			done := make(chan struct{})
			go func() { cmd.Wait(); close(done) }()
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
			out.Close()
		})
	}
	start("mock.log", scratch, "python3", filepath.Join(tools, "mock_llm.py"), fmt.Sprint(portLLM), llm)
	start("serve.log", filepath.Join(scratch, "work"), opencode, "serve", "--port", fmt.Sprint(portOC))

	// This app: its configuration folder is the one of the probe service, and it finds only that
	// service (a service file of its own).
	t.Setenv("XDG_STATE_HOME", filepath.Join(scratch, "app-state"))
	t.Setenv(ownConnectorsEnv, "1")
	put(t, filepath.Join(scratch, "app-state", "opencode", "service.json"), fmt.Sprintf(`{"url":"http://127.0.0.1:%d","password":%q}`, portOC, password))
	forgetService(ocCached)
	t.Cleanup(func() { forgetService(ocCached) })
	home := t.TempDir()
	e := &env{home: home, base: filepath.Join(home, "base"), configDirOverride: cfg, out: io.Discard, log: io.Discard, now: time.Now, goos: runtime.GOOS, goarch: runtime.GOARCH}
	a := &appServer{base: e, listeners: map[chan event]bool{}, status: &deviceStatus{}}

	service := func() *ocService {
		for i := 0; i < 120; i++ {
			if s := readServiceFile(e.serviceFiles()); s != nil && s.alive() {
				return s
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Fatalf("the probe service does not answer (see %s)", filepath.Join(scratch, "serve.log"))
		return nil
	}()
	call := func(method, path string, body any) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			data, _ := json.Marshal(body)
			reader = bytes.NewReader(data)
		}
		res, err := service.request(method, path, reader, 5*time.Minute)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		data, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode >= 300 {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, data)
		}
	}
	connected := false
	for i := 0; i < 120 && !connected; i++ {
		connected = connectorStates(e)["probe"] == "connected"
		if !connected {
			time.Sleep(500 * time.Millisecond)
		}
	}
	if !connected {
		t.Fatalf("the test connector does not connect: %v", connectorStates(e))
	}
	requests := func() []string {
		list, _ := filepath.Glob(filepath.Join(llm, "req-*.json"))
		sort.Strings(list)
		return list
	}
	session := func(rules ...string) string {
		t.Helper()
		body := map[string]any{"title": "probe", "model": map[string]string{"providerID": "probe", "id": "mock"}}
		if len(rules) > 0 {
			var list []json.RawMessage
			for _, r := range rules {
				list = append(list, json.RawMessage(r))
			}
			body["permissions"] = list
		}
		var s struct {
			ID string `json:"id"`
		}
		if err := e.oc("POST", "/api/session", body, &s); err != nil || s.ID == "" {
			t.Fatalf("session: %v", err)
		}
		return s.ID
	}
	// prompt sends a message, waits for the answer and gives the requests the model got for it
	// (without the small ones beside, as for the title).
	prompt := func(id, text string) []probeRequest {
		t.Helper()
		before := map[string]bool{}
		for _, f := range requests() {
			before[f] = true
		}
		call("POST", "/api/session/"+id+"/prompt", map[string]string{"text": text})
		call("POST", "/api/experimental/session/"+id+"/wait", map[string]any{})
		var out []probeRequest
		for _, f := range requests() {
			if before[f] {
				continue
			}
			var r probeRequest
			var list []json.RawMessage
			data, _ := os.ReadFile(f)
			if json.Unmarshal(data, &r) == nil && json.Unmarshal(r.Tools, &list) == nil && len(list) > 3 {
				out = append(out, r)
			}
		}
		if len(out) == 0 {
			t.Fatalf("no request reached the model for %q", text)
		}
		return out
	}
	app := func(path, body string) map[string]any {
		t.Helper()
		res, err := a.capAction(path, json.RawMessage(body))
		if err != nil {
			t.Fatalf("%s %s: %v", path, body, err)
		}
		time.Sleep(time.Second)
		return res.(map[string]any)
	}
	failed := 0
	say := func(ok bool, text string, detail ...string) {
		word := "OK    "
		if !ok {
			word, failed = "ANDERS", failed+1
			if len(detail) > 0 {
				text += "  | " + truncate(strings.Join(detail, " "), 400)
			}
		}
		t.Log(word + " " + text)
		fmt.Println(word + " " + text)
	}
	const skillID, toolName = "<id>probe-skill</id>", "tools.probe.probe_echo"

	// 1. »Immer dabei«: both are there from the start; switched off and on again in the chat.
	app("skills/mode", `{"id": "probe-skill", "mode": "always"}`)
	app("connectors/mode", `{"id": "probe", "mode": "always"}`)
	time.Sleep(5 * time.Second) // the service reads its file anew
	id := session()
	r1 := prompt(id, "Hallo 1")
	say(strings.Contains(r1[0].system(), skillID) && strings.Contains(r1[0].system(), toolName), "Stufe „Immer dabei“: Skill und Konnektor stehen im Systemtext", r1[0].system())
	r2 := prompt(id, "Hallo 2")
	say(stableStart(r1[len(r1)-1], r2[0]), "ohne Umschalten: Anfang unverändert (Gegenprobe)")
	app("skills/chat", `{"session": "`+id+`", "name": "probe-skill", "on": false}`)
	app("connectors/chat", `{"session": "`+id+`", "name": "probe", "on": false}`)
	r3 := prompt(id, "Hallo 3")
	say(stableStart(r2[len(r2)-1], r3[0]) && r2[0].system() == r3[0].system(), "Abschalten über /api/skills/chat und /api/connectors/chat: Systemtext und frühere Nachrichten unverändert")
	say(strings.Contains(r3[0].after(r2[len(r2)-1]), "<system-update>"), "… und die Änderung ist als <system-update> angehängt", r3[0].after(r2[len(r2)-1]))
	app("skills/chat", `{"session": "`+id+`", "name": "probe-skill", "on": true}`)
	app("connectors/chat", `{"session": "`+id+`", "name": "probe", "on": true}`)
	r4 := prompt(id, "Hallo 4")
	say(stableStart(r3[len(r3)-1], r4[0]) && r1[0].system() == r4[0].system(), "Wieder zuschalten: Systemtext und frühere Nachrichten unverändert")
	say(strings.Contains(r4[0].after(r3[len(r3)-1]), "<system-update>"), "… und die Änderung ist angehängt", r4[0].after(r3[len(r3)-1]))
	// »Zurücksetzen«.
	app("skills/chat", `{"session": "`+id+`", "name": "probe-skill", "on": false}`)
	r5 := prompt(id, "Hallo 5")
	app("skills/chat", `{"session": "`+id+`", "reset": true}`)
	app("connectors/chat", `{"session": "`+id+`", "reset": true}`)
	r6 := prompt(id, "Hallo 6")
	say(stableStart(r4[len(r4)-1], r5[0]) && stableStart(r5[len(r5)-1], r6[0]) && r1[0].system() == r6[0].system(), "„Zurücksetzen“: Systemtext und frühere Nachrichten unverändert")
	// The same choice again sends nothing, so nothing is appended either.
	app("skills/chat", `{"session": "`+id+`", "reset": true}`)
	r7 := prompt(id, "Hallo 7")
	say(stableStart(r6[len(r6)-1], r7[0]) && !strings.Contains(r7[0].after(r6[len(r6)-1]), "<system-update>"), "ohne Änderung wird nichts angehängt", r7[0].after(r6[len(r6)-1]))

	// 2. The level changes while the chat runs (rules in opencode.json): appended as well.
	app("skills/mode", `{"id": "probe-skill", "mode": "ask"}`)
	app("connectors/mode", `{"id": "probe", "mode": "ask"}`)
	time.Sleep(5 * time.Second)
	r8 := prompt(id, "Hallo 8")
	say(stableStart(r7[len(r7)-1], r8[0]) && r1[0].system() == r8[0].system(), "Stufe auf „Auf Anfrage“ im laufenden Chat: Systemtext und frühere Nachrichten unverändert")

	// 3. »Auf Anfrage«: a new chat starts without them; switched on, they are appended.
	id = session()
	q1 := prompt(id, "Hallo 1")
	say(!strings.Contains(q1[0].system(), skillID) && !strings.Contains(q1[0].system(), toolName), "Stufe „Auf Anfrage“: neuer Chat ohne Skill und Konnektor", q1[0].system())
	res := app("skills/chat", `{"session": "`+id+`", "name": "probe-skill", "on": true}`)
	app("connectors/chat", `{"session": "`+id+`", "name": "probe", "on": true}`)
	on := false
	for _, item := range res["items"].([]chatCap) {
		on = on || (item.Name == "probe-skill" && item.On)
	}
	q2 := prompt(id, "Hallo 2")
	added := q2[0].after(q1[len(q1)-1])
	say(on && stableStart(q1[len(q1)-1], q2[0]) && q1[0].system() == q2[0].system(), "Zuschalten bei „Auf Anfrage“: Systemtext und frühere Nachrichten unverändert")
	say(strings.Contains(added, "probe-skill") && strings.Contains(added, "probe_echo"), "… Skill und Werkzeuge stehen in der angehängten Mitteilung", added)
	q3 := prompt(id, `CALL execute {"code":"return await tools.probe.probe_echo({text:'hallo'})"}`)
	last := q3[len(q3)-1]
	say(strings.Contains(string(last.Messages[len(last.Messages)-1]), "PROBE-ECHO"), "… und der Konnektor ist nutzbar", string(last.Messages[len(last.Messages)-1]))
	app("skills/chat", `{"session": "`+id+`", "name": "probe-skill", "on": false}`)
	app("connectors/chat", `{"session": "`+id+`", "name": "probe", "on": false}`)
	q4 := prompt(id, "Hallo 4")
	say(stableStart(q3[len(q3)-1], q4[0]) && q1[0].system() == q4[0].system(), "Wieder abschalten: Systemtext und frühere Nachrichten unverändert")

	// 4. An agent whose session allows every skill keeps one that is »Auf Anfrage«.
	id = session(`{"action":"skill","resource":"*","effect":"allow"}`, `{"action":"question","resource":"*","effect":"deny"}`)
	g := prompt(id, "Hallo")
	say(strings.Contains(g[0].system(), skillID), "Agent mit {skill, *, allow} in der Sitzung: Skill trotz globalem deny im Systemtext", g[0].system())

	// 5. »Aus«: gone for new chats.
	app("skills/mode", `{"id": "probe-skill", "mode": "off"}`)
	app("connectors/mode", `{"id": "probe", "mode": "off"}`)
	time.Sleep(5 * time.Second)
	o := prompt(session(), "Hallo")
	say(!strings.Contains(o[0].system(), skillID) && !strings.Contains(o[0].system(), toolName), "Stufe „Aus“: neuer Chat ohne Skill und Konnektor", o[0].system())
	if _, err := openDocument(read(t, filepath.Join(cfg, "opencode.json"))); err != nil {
		t.Errorf("opencode.json no longer reads: %v", err)
	}
	if failed > 0 {
		t.Fatalf("Abweichungen: %d (Mitschnitte in %s)", failed, llm)
	}
}
