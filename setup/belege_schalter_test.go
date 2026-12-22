package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func belSwitchServer(t *testing.T) (*env, *appServer, func(method, target, body string) (int, map[string]any)) {
	t.Helper()
	e := &env{home: t.TempDir(), configDirOverride: t.TempDir()}
	a := &appServer{base: e, token: "tok"}
	return e, a, func(method, target, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.Header.Set("X-Token", "tok")
		rec := httptest.NewRecorder()
		a.api(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
}

func belFile(e *env) string { b, _ := os.ReadFile(e.belSwitchFile()); return string(b) }

func TestBelegeSwitchSettingChatAndAPI(t *testing.T) {
	e, _, call := belSwitchServer(t)
	// no file: »Bei Recherchen«, every chat switched on (the plugin checks the research rounds)
	if code, out := call("GET", "/api/belege/schalter?id=ses_1", ""); code != 200 || out["vorgabe"] != "recherche" || out["on"] != true || out["eigen"] != false {
		t.Fatalf("default: %d %v", code, out)
	}
	// a chat off: kept, wins
	if code, out := call("POST", "/api/belege/schalter", `{"id":"ses_1","on":false}`); code != 200 || out["on"] != false || out["eigen"] != true {
		t.Fatalf("chat off: %d %v", code, out)
	}
	// on again: what the setting gives it – nothing kept
	call("POST", "/api/belege/schalter", `{"id":"ses_2","on":true}`)
	if strings.Contains(belFile(e), "ses_2") || !strings.Contains(belFile(e), `"ses_1": false`) {
		t.Errorf("file: %s", belFile(e))
	}
	// »Aus«: the off chat equals it and goes; another chat switched on stays
	if code, out := call("POST", "/api/belege/schalter", `{"what":"aus"}`); code != 200 || out["vorgabe"] != "aus" || out["on"] != false {
		t.Fatalf("aus: %d %v", code, out)
	}
	if strings.Contains(belFile(e), "ses_1") {
		t.Errorf("a choice equal to »Aus« is kept: %s", belFile(e))
	}
	call("POST", "/api/belege/schalter", `{"id":"ses_3","on":true}`)
	if _, out := call("GET", "/api/belege/schalter?id=ses_3", ""); out["on"] != true || out["eigen"] != true {
		t.Errorf("aus, own choice: %v", out)
	}
	// »Immer«: the hand-switched »on« equals it and goes
	call("POST", "/api/belege/schalter", `{"what":"immer"}`)
	if _, out := call("GET", "/api/belege/schalter?id=ses_9", ""); out["vorgabe"] != "immer" || out["on"] != true {
		t.Errorf("immer: %v", out)
	}
	if strings.Contains(belFile(e), "ses_3") {
		t.Errorf("a choice equal to »Immer« is kept: %s", belFile(e))
	}
	if code, _ := call("POST", "/api/belege/schalter", `{"what":"manchmal"}`); code != 400 {
		t.Errorf("odd value: %d", code)
	}
	if code, _ := call("GET", "/api/belege/schalter?id=..%2Fx", ""); code != 400 {
		t.Errorf("odd id: %d", code)
	}
	if code, _ := call("POST", "/api/belege/schalter", `{"id":"../x","on":true}`); code != 400 {
		t.Errorf("odd id set: %d", code)
	}
	if _, err := os.Stat(e.belSwitchFile() + ".tmp"); err == nil {
		t.Error("the temporary file stays")
	}
}

func TestBelegeSwitchReadsAnOldBoolean(t *testing.T) {
	e, _, call := belSwitchServer(t)
	os.MkdirAll(filepath.Dir(e.belSwitchFile()), 0o755)
	os.WriteFile(e.belSwitchFile(), []byte(`{"vorgabe": false, "chats": {"ses_2": true}}`), 0o644)
	if _, out := call("GET", "/api/belege/schalter?id=ses_1", ""); out["vorgabe"] != "aus" || out["on"] != false {
		t.Errorf("false → aus: %v", out)
	}
	if _, out := call("GET", "/api/belege/schalter?id=ses_2", ""); out["on"] != true {
		t.Errorf("own choice: %v", out)
	}
	os.WriteFile(e.belSwitchFile(), []byte(`{"vorgabe": true}`), 0o644)
	if _, out := call("GET", "/api/belege/schalter?id=ses_1", ""); out["vorgabe"] != "immer" || out["on"] != true {
		t.Errorf("true → immer: %v", out)
	}
	os.WriteFile(e.belSwitchFile(), []byte(`{"vorgabe": "seltsam"}`), 0o644)
	if _, out := call("GET", "/api/belege/schalter", ""); out["vorgabe"] != "recherche" {
		t.Errorf("odd → recherche: %v", out)
	}
}

func TestBelegeSwitchKeepsTheNewestChats(t *testing.T) {
	e, a, _ := belSwitchServer(t)
	s := belSwitch{Vorgabe: belNever, Chats: map[string]bool{}, Seit: map[string]int64{}}
	for n := 0; n < belSwitchMax; n++ {
		id := "ses_" + itoa(n)
		s.Chats[id], s.Seit[id] = true, int64(1000+n)
	}
	if err := e.writeBelSwitch(s); err != nil {
		t.Fatal(err)
	}
	if _, ok := a.belSwitchSet("ses_new", true, ""); !ok {
		t.Fatal("set")
	}
	got := e.readBelSwitch()
	if len(got.Chats) != belSwitchMax {
		t.Errorf("chats: %d", len(got.Chats))
	}
	if _, ok := got.Chats["ses_0"]; ok {
		t.Error("the oldest choice stays")
	}
	if _, ok := got.Chats["ses_new"]; !ok {
		t.Error("the newest choice goes")
	}
}
