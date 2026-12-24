package main

// Who a caller is, when the settings name the LLM router: its user management is asked (GET
// /v1/identity with the user's key), as by the demo bank and the PII vault. The key is never kept or
// logged, only a hash of it while the answer is remembered.

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

const keyPrefix = "lru-"

var errRouterDown = errors.New("router does not answer")

type known struct {
	at     time.Time
	person int64 // 0: unknown key
	teams  []string
}

type identity struct {
	url                    string
	ttl, ttlUnknown, stale time.Duration
	ask                    func(key string) (int64, []string, error) // 0 without error: unknown key
	now                    func() time.Time
	mu                     sync.Mutex
	seen                   map[[32]byte]known
}

func newIdentity(url string) *identity {
	id := &identity{url: strings.TrimRight(url, "/"), ttl: 2 * time.Minute, ttlUnknown: 30 * time.Second, stale: 15 * time.Minute,
		now: time.Now, seen: map[[32]byte]known{}}
	client := &http.Client{Timeout: 5 * time.Second}
	id.ask = func(key string) (int64, []string, error) {
		req, _ := http.NewRequest("GET", id.url+"/v1/identity", nil)
		req.Header.Set("Authorization", "Bearer "+key)
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return 0, nil, nil
		}
		if resp.StatusCode != 200 {
			return 0, nil, errors.New(resp.Status)
		}
		var ans struct {
			User struct {
				ID int64 `json:"id"`
			} `json:"user"`
			Teams []struct {
				Name string `json:"name"`
			} `json:"teams"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&ans); err != nil {
			return 0, nil, err
		}
		var teams []string
		for _, t := range ans.Teams {
			teams = append(teams, t.Name)
		}
		return ans.User.ID, teams, nil
	}
	return id
}

// who: the person's id, 0 for an unknown key, errRouterDown when nothing recent enough is known.
func (id *identity) who(key string) (int64, []string, error) {
	if !strings.HasPrefix(key, keyPrefix) {
		return 0, nil, nil
	}
	h := sha256.Sum256([]byte(key))
	now := id.now()
	id.mu.Lock()
	held, ok := id.seen[h]
	id.mu.Unlock()
	if ok {
		ttl := id.ttl
		if held.person == 0 {
			ttl = id.ttlUnknown
		}
		if now.Sub(held.at) < ttl {
			return held.person, held.teams, nil
		}
	}
	person, teams, err := id.ask(key)
	if err != nil {
		if ok && held.person != 0 && now.Sub(held.at) < id.stale {
			return held.person, held.teams, nil
		}
		return 0, nil, errRouterDown
	}
	id.mu.Lock()
	if len(id.seen) > 10000 {
		id.seen = map[[32]byte]known{}
	}
	id.seen[h] = known{now, person, teams}
	id.mu.Unlock()
	return person, teams, nil
}
