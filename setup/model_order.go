package main

// The order of the models in the chat's model choice. opencode 2.5.1 sorts that list by name,
// with no setting for another order. The manifest names the models in the order wanted (the
// setting /provider/<id>/models), and opencode.json keeps that order; embed.js puts the list in
// it (owner's decision 2026-12-16: the order follows the manifest, so an update can change it).

import (
	"bytes"
	"encoding/json"
	"os"
)

// modelOrder: the models of opencode.json as opencode's model list names them
// ("<provider>:<model>"), in the order the file has them; nil when the file cannot be read.
func modelOrder(configFile string) []string {
	data, err := os.ReadFile(configFile)
	if err != nil {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var out []string
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return out
		}
		if key != "provider" {
			var skip json.RawMessage
			if dec.Decode(&skip) != nil {
				return out
			}
			continue
		}
		if t, err := dec.Token(); err != nil || t != json.Delim('{') {
			return out
		}
		for dec.More() {
			pt, err := dec.Token()
			if err != nil {
				return out
			}
			provider, _ := pt.(string)
			var p struct {
				Models json.RawMessage `json:"models"`
			}
			if dec.Decode(&p) != nil {
				return out
			}
			out = append(out, objectKeys(p.Models, provider+":")...)
		}
		return out
	}
	return out
}

// objectKeys: the keys of a JSON object in their order, each with prefix.
func objectKeys(raw json.RawMessage, prefix string) []string {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return keys
		}
		var skip json.RawMessage
		if dec.Decode(&skip) != nil {
			return keys
		}
		if s, ok := k.(string); ok {
			keys = append(keys, prefix+s)
		}
	}
	return keys
}
