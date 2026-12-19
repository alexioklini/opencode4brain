package main

// hello.go: the first name the empty chat greets with (»Guten Morgen, Anna«, ui/hello.js). It is the
// person the LLM router knows for this device's key (status.User, when the router has a display name
// for it), else the full name of the computer's account (macOS: the account's »Vollständiger Name«,
// Windows: the display name). Only shown in the window: it is not part of the status the router
// gets, and nothing else is sent anywhere. No name that looks like a name → a greeting without one.

import (
	"os/exec"
	"os/user"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// firstNamePart: one part of a first name – »Anna«, »Zoë«, »Jean-Luc«; not »MPyzel«, »abnahme«, »X.«
var firstNamePart = regexp.MustCompile(`^\p{Lu}\p{Ll}+$`)

// firstName: the first name in a full name – »Anna Muster« → »Anna«, »Muster, Anna« (as Windows
// domains often write it) → »Anna«; "" when it does not look like a name (a login, initials).
func firstName(full string) string {
	full = strings.TrimSpace(full)
	if before, after, ok := strings.Cut(full, ","); ok {
		full = strings.TrimSpace(after)
		if full == "" {
			full = before
		}
	}
	words := strings.Fields(full)
	if len(words) == 0 {
		return ""
	}
	word := words[0]
	if len([]rune(word)) > 30 {
		return ""
	}
	for _, part := range strings.Split(word, "-") {
		if !firstNamePart.MatchString(part) {
			return ""
		}
	}
	return word
}

// accountName: the full name of the computer's account, looked up once (on a Windows domain the
// lookup may ask the network: at most 3 s, then without).
var accountName = sync.OnceValue(func() string {
	done := make(chan string, 1)
	go func() {
		name := ""
		if u, err := user.Current(); err == nil {
			name = u.Name
		}
		if strings.TrimSpace(name) == "" && runtime.GOOS == "darwin" {
			if out, err := exec.Command("/usr/bin/id", "-F").Output(); err == nil {
				name = string(out)
			}
		}
		done <- strings.TrimSpace(name)
	}()
	select {
	case name := <-done:
		return name
	case <-time.After(3 * time.Second):
		return ""
	}
})

// helloName: the first name for the greeting – the router's person, else the account's.
func (a *appServer) helloName() string {
	a.mu.Lock()
	s := a.status
	a.mu.Unlock()
	return pickHelloName(s, accountName)
}

func pickHelloName(s *deviceStatus, account func() string) string {
	// a display name the router only filled with the login (orDefault in fetchUser) is no name
	if s != nil && s.User != nil && s.User.DisplayName != s.User.Name {
		if n := firstName(s.User.DisplayName); n != "" {
			return n
		}
	}
	return firstName(account())
}
