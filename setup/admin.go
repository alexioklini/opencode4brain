package main

// The admin key: installing and changing a device needs a key that only the
// administrator knows. The manifest carries a slow hash of it (PBKDF2-SHA256), never the
// key; the last accepted hash is remembered for the time a source cannot be reached.
// Looking (check, doctor, the status in the app) needs no key.

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const adminKeyEnv = "BRAIN_SETUP_ADMIN_KEY"

type adminHash struct {
	Salt       string `json:"salt"`
	Iterations int    `json:"iterations"`
	Hash       string `json:"hash"`
}

func makeAdminHash(key string, iterations int) (*adminHash, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	sum, err := pbkdf2.Key(sha256.New, key, salt, iterations, 32)
	if err != nil {
		return nil, err
	}
	return &adminHash{Salt: base64.StdEncoding.EncodeToString(salt), Iterations: iterations,
		Hash: base64.StdEncoding.EncodeToString(sum)}, nil
}

var (
	adminMu     sync.Mutex
	adminPassed = map[string]time.Time{} // sha256 of a key that matched, until when it counts
)

// verify says whether key is the admin key. A key that matched is remembered for a
// quarter of an hour, so that the app does not pay the slow hash at every click.
func (h *adminHash) verify(key string) bool {
	if h == nil || key == "" || h.Iterations < 1 {
		return false
	}
	quick := sha256.Sum256([]byte(h.Hash + "\x00" + key))
	id := base64.StdEncoding.EncodeToString(quick[:])
	adminMu.Lock()
	until, ok := adminPassed[id]
	adminMu.Unlock()
	if ok && time.Now().Before(until) {
		return true
	}
	salt, err1 := base64.StdEncoding.DecodeString(h.Salt)
	want, err2 := base64.StdEncoding.DecodeString(h.Hash)
	if err1 != nil || err2 != nil {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, key, salt, h.Iterations, len(want))
	if err != nil || subtle.ConstantTimeCompare(got, want) != 1 {
		time.Sleep(time.Second) // guessing stays slow
		return false
	}
	adminMu.Lock()
	adminPassed[id] = time.Now().Add(15 * time.Minute)
	adminMu.Unlock()
	return true
}

// adminFor is the hash that counts: the manifest's, else the one last accepted.
func adminFor(m *manifest, st *state) *adminHash {
	if m != nil && m.Admin != nil {
		return m.Admin
	}
	return st.Admin
}

// requireAdmin lets a change go ahead only with the admin key: from the app (already
// checked), from $BRAIN_SETUP_ADMIN_KEY, or typed at the terminal.
func requireAdmin(e *env, h *adminHash) error {
	if e.adminKey != "" && h.verify(e.adminKey) {
		return nil
	}
	if h == nil {
		return errors.New("das Manifest nennt keinen Admin-Schlüssel – Änderungen sind gesperrt")
	}
	if key := os.Getenv(adminKeyEnv); key != "" {
		if h.verify(key) {
			e.adminKey = key
			return nil
		}
		return errors.New("der Admin-Schlüssel aus $" + adminKeyEnv + " ist falsch")
	}
	if !e.interactive {
		return errors.New("Änderungen brauchen den Admin-Schlüssel (Eingabe am Terminal oder $" + adminKeyEnv + ")")
	}
	for try := 0; try < 3; try++ {
		key, ok := e.ask("Admin-Schlüssel: ", true)
		if !ok {
			break
		}
		if h.verify(key) {
			e.adminKey = key
			return nil
		}
		fmt.Fprintln(e.out, "  falscher Admin-Schlüssel")
	}
	return errors.New("ohne gültigen Admin-Schlüssel wird nichts geändert")
}

// adminKeyCommand makes a new admin key for the release: the key into a file that only
// the administrator keeps, the hash for the manifests on standard output.
func adminKeyCommand(e *env, o *options) int {
	if len(o.values) != 1 {
		fmt.Fprintln(e.out, "brain-setup adminkey <Datei für den Admin-Schlüssel>   (Hash für das Manifest auf der Ausgabe)")
		return exitProblem
	}
	file := o.values[0]
	var key string
	if data, err := os.ReadFile(file); err == nil {
		key = strings.TrimSpace(string(data))
	} else {
		raw := make([]byte, 20)
		if _, err := rand.Read(raw); err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		code := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw))
		// Groups of four are easier to type from a sheet of paper.
		var groups []string
		for i := 0; i < len(code); i += 4 {
			groups = append(groups, code[i:min(i+4, len(code))])
		}
		key = strings.Join(groups, "-")
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
		if err := os.WriteFile(file, []byte(key+"\n"), 0o600); err != nil {
			fmt.Fprintln(e.out, err)
			return exitProblem
		}
	}
	h, err := makeAdminHash(key, 600000)
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	data, _ := json.Marshal(h)
	fmt.Fprintln(e.out, string(data))
	return exitOK
}
