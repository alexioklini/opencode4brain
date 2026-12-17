package main

// Setting a device up from the router (router/provision.py): the person installing gives the
// router's address and its admin password (or a setup key), chooses the API key by name and the person; the router
// issues a key of this API key and a user key for this device and names the PII service. The
// values go back to the window, which tests and stores them like typed-in access data.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type provisionRequest struct {
	Router   string `json:"router"`
	SetupKey string `json:"setup_key"`
	KeyID    int    `json:"key_id"`
	UserID   int    `json:"user_id"`
}

// routerBase: the router's address as typed – with or without /v1 – without /v1.
func routerBase(address string) (string, error) {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.ContainsAny(address, " \t") {
		return "", fmt.Errorf("eine Adresse beginnt mit http:// oder https://")
	}
	return strings.TrimSuffix(address, "/v1"), nil
}

// deviceLabel: the name the device's keys carry at the router.
func deviceLabel() string {
	name, _ := os.Hostname()
	name = strings.TrimSuffix(strings.TrimSpace(name), ".local")
	if name == "" {
		name = "Gerät"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	return name
}

func provisionCall(p provisionRequest, method, path string, body any) (map[string]any, int, error) {
	base, err := routerBase(p.Router)
	if err != nil {
		return nil, 400, err
	}
	if strings.TrimSpace(p.SetupKey) == "" {
		return nil, 400, fmt.Errorf("Admin-Passwort des Routers fehlt")
	}
	var reader io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		return nil, 400, err
	}
	// The router's admin password (operator's decision 2026-12-17, router 0.1.318), or a setup key
	// (lre-…) as before.
	if secret := strings.TrimSpace(p.SetupKey); strings.HasPrefix(secret, "lre-") {
		req.Header.Set("Authorization", "Bearer "+secret)
	} else {
		req.SetBasicAuth("admin", p.SetupKey)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return nil, 502, fmt.Errorf("Router nicht erreichbar")
	}
	defer res.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out); err != nil {
		if res.StatusCode == 404 {
			return nil, 502, fmt.Errorf("Der Router kennt die Einrichtung nicht – Adresse oder Version prüfen")
		}
		return nil, 502, fmt.Errorf("unerwartete Antwort des Routers (%d)", res.StatusCode)
	}
	if res.StatusCode >= 300 {
		text, _ := out["error"].(string)
		if text == "" {
			text = fmt.Sprintf("Router antwortet %d", res.StatusCode)
		}
		// never 403: the window takes that as a wrong admin key
		return nil, 422, fmt.Errorf("%s", text)
	}
	return out, 200, nil
}

// provisionOptions: the API keys by name, the people, the PII service's address.
func provisionOptions(p provisionRequest) (map[string]any, int, error) {
	return provisionCall(p, "GET", "/provision/options", nil)
}

// provisionDevice: the access data of this device, under the files the manifest names.
func provisionDevice(p provisionRequest) (map[string]string, int, error) {
	out, code, err := provisionCall(p, "POST", "/provision/device",
		map[string]any{"key_id": p.KeyID, "user_id": p.UserID, "label": deviceLabel()})
	if err != nil {
		return nil, code, err
	}
	base, _ := routerBase(p.Router)
	key, _ := out["key"].(string)
	user, _ := out["user_key"].(string)
	pii, _ := out["pii_url"].(string)
	if key == "" || user == "" {
		return nil, 502, fmt.Errorf("unerwartete Antwort des Routers")
	}
	values := map[string]string{"llmrouter.url": base + "/v1", "llmrouter.key": key, "nutzer.key": user}
	if pii != "" {
		values["piivault.url"] = strings.TrimRight(pii, "/")
	}
	return values, 200, nil
}
