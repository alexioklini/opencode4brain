package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Mac without Apple's speech models (a virtual machine), or a language Apple does not offer:
// Whisper on the device as on Windows; never the router (decision of 08.12.2026).
func TestUebersetzungenSpeechStaysOnTheDevice(t *testing.T) {
	apple := &uEngine{apple: true, langs: map[string]bool{"de-DE": true, "en-US": true}}
	if !apple.speaks("de") || !apple.speaks("") || apple.speaks("pl") {
		t.Fatal("the languages of Apple's speech")
	}
	if (*uEngine)(nil).speaks("de") || !(&uEngine{model: "whisper"}).speaks("pl") {
		t.Fatal("no engine, or Whisper")
	}
	e, router := uTestEnv(t)
	// Apple without the language and no Whisper here: a plain sentence, the router is not asked
	uEngineHook = func(*env, uSettings) *uEngine { return &uEngine{apple: true, langs: map[string]bool{}} }
	t.Cleanup(func() { uEngineHook = nil })
	file := filepath.Join(e.home, "memo.wav")
	os.WriteFile(file, []byte("ton"), 0o600)
	j := uRunJob(t, e, uRequest{Kind: "audio", File: file, From: "de"})
	if j.State != "failed" || j.Error != uNoSpeech || strings.Contains(strings.Join(router.calls, ","), "transcriptions") {
		t.Fatalf("%+v %v", j, router.calls)
	}
}

// Without speech on the device a live recording is only recorded; its file is whole at the end.
func TestUebersetzungenLiveOnlyRecorded(t *testing.T) {
	wav := filepath.Join(t.TempDir(), "a.wav")
	os.WriteFile(wav, uWavHeader(0), 0o600)
	l, err := uLiveStart("nur-aufnahme", nil, "de", wav)
	if err != nil || l.proc != nil {
		t.Fatal(err)
	}
	defer uCancel("nur-aufnahme")
	if err := l.write(make([]byte, 3200)); err != nil {
		t.Fatal(err)
	}
	l.stop()
	<-l.done
	if info, _ := os.Stat(wav); info.Size() != 44+3200 {
		t.Fatalf("size %d", info.Size())
	}
}

func TestUebersetzungenLongContextTakesBiggerPieces(t *testing.T) {
	if (uModel{Context: 8192}).chunk() != uChunkChars || (uModel{}).chunk() != uChunkChars || (uModel{Context: 131072}).chunk() != uChunkLong {
		t.Fatal("chunk sizes")
	}
}

// The window's attend of a review is seen (the bank QA's look at the window); the page opens.
func TestPIIReviewTakenByTheWindow(t *testing.T) {
	e, _ := uTestEnv(t)
	vault := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id":"rv9","items":[]}`))
	}))
	defer vault.Close()
	cfg := e.configDir()
	os.WriteFile(filepath.Join(cfg, "opencode.json"), []byte(`{"plugin": [["opencode4brain", {"vaultURL": "{file:piivault.url}", "userKey": "{file:nutzer.key}"}]]}`), 0o600)
	os.WriteFile(filepath.Join(cfg, "piivault.url"), []byte(vault.URL+"\n"), 0o600)
	os.WriteFile(filepath.Join(cfg, "nutzer.key"), []byte("nutzer\n"), 0o600)
	a := &appServer{base: e, token: "tok", listeners: map[chan event]bool{}}
	call := func(method, path, body string) map[string]any {
		r := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		r.Header.Set("X-Token", "tok")
		w := httptest.NewRecorder()
		a.api(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}
	if call("GET", "pii/taken?id=rv9", "")["taken"] != false {
		t.Fatal("not yet taken")
	}
	call("POST", "pii", `{"pii":{"method":"POST","path":"/v1/review/rv9/attend","body":""}}`)
	if call("GET", "pii/taken?id=rv9", "")["taken"] != true {
		t.Fatal("taken")
	}
	ch := make(chan event, 4)
	a.listeners[ch] = true
	call("POST", "uebersetzungen/zeigen", "{}")
	if ev := <-ch; ev.Kind != "uezeigen" {
		t.Fatalf("%+v", ev)
	}
}
