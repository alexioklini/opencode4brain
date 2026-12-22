package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Old plugin versions go but the newest earlier one of each plugin (a fallback); the configured
// ones and foreign packages stay.
func TestPrunePluginCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", "")
	e := &env{home: home, configDirOverride: filepath.Join(home, "cfg"), out: io.Discard, log: io.Discard, now: time.Now}
	os.MkdirAll(e.configDirOverride, 0o755)
	os.WriteFile(e.configFile(), []byte(`{"plugin": [
	  {"package": "git+https://github.com/alexioklini/opencode4brain.git#v0.14.2"},
	  "git+https://github.com/alexioklini/opencode4brain.git#wiki-v1.7.0::path:wiki"]}`), 0o644)
	cache := e.pluginCacheDir()
	put := func(name, deps string) {
		dir := filepath.Join(cache, name, "1796053938590")
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{`+deps+`}}`), 0o644)
	}
	put("git-opencode4brain-new", `"opencode4brain":"github:alexioklini/opencode4brain#v0.14.2"`)
	put("git-opencode4brain-old", `"opencode4brain":"github:alexioklini/opencode4brain#v0.12.1"`)
	put("git-opencode4brain-wiki", `"opencode-wiki":"github:alexioklini/opencode4brain#wiki-v1.7.0::path:wiki"`)
	put("git-opencode4brain-wikiold", `"opencode-wiki":"github:alexioklini/opencode4brain#wiki-v1.6.0::path:wiki"`)
	put("git-opencode4brain-older", `"opencode4brain":"github:alexioklini/opencode4brain#v0.11.0"`)
	put("git-opencode4brain-wikioldest", `"opencode-wiki":"github:alexioklini/opencode4brain#wiki-v1.5.3::path:wiki"`)
	put("other", `"left-pad":"1.3.0"`)
	os.MkdirAll(filepath.Join(cache, "empty"), 0o755)

	e.prunePluginCache()
	for name, want := range map[string]bool{"git-opencode4brain-new": true, "git-opencode4brain-old": true, "git-opencode4brain-older": false,
		"git-opencode4brain-wiki": true, "git-opencode4brain-wikiold": true, "git-opencode4brain-wikioldest": false, "other": true, "empty": true} {
		if got := exists(filepath.Join(cache, name)); got != want {
			t.Errorf("%s: there %v, want %v", name, got, want)
		}
	}

	// Without a configuration naming the plugin nothing is touched.
	os.WriteFile(e.configFile(), []byte(`{}`), 0o644)
	e.prunePluginCache()
	if !exists(filepath.Join(cache, "git-opencode4brain-new")) {
		t.Error("removed without a configured plugin")
	}
}
