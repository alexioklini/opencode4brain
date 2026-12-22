package main

// Plugins from the release zips. opencode installs a plugin named »git+https://…#tag« with git,
// which a Mac without Apple's command line tools does not have (git is only a stub there that
// asks to install them) and a Windows device often neither: no plugin loads. Where the
// manifest gives a plugin's zip (config.pluginFiles, keyed by the plugin's package as the
// manifest names it), brain-setup loads it like every other file of the manifest (checksum,
// sources), unpacks it into <base>/plugins/<zip name without .zip> and puts that folder into
// opencode.json in place of the git address. Without such an entry nothing changes.

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// pluginMarker beside the unpacked files: the checksum of the zip they came from.
const pluginMarker = ".brain-setup-sha256"

func (e *env) pluginsDir() string { return filepath.Join(e.base, "plugins") }

// localPluginDir: where the plugin of a zip lies on this device.
func (e *env) localPluginDir(a artifact) string {
	return filepath.Join(e.pluginsDir(), strings.TrimSuffix(filepath.Base(a.File), ".zip"))
}

// pluginPath: a folder as opencode.json names it, with forward slashes on Windows too.
func pluginPath(dir string) string { return strings.ReplaceAll(dir, `\`, "/") }

// localPlugin: a plugin entry that names a folder on this device (»/…«, »C:/…«, »file://…«).
func localPlugin(pkg string) bool {
	return strings.HasPrefix(pkg, "/") || strings.HasPrefix(pkg, "file://") ||
		(len(pkg) > 2 && pkg[1] == ':' && (pkg[2] == '/' || pkg[2] == '\\'))
}

// pluginFolderVersion: the version at the end of a plugin folder's name (»opencode-wiki-2.0.2«).
var pluginFolderVersion = regexp.MustCompile(`^(.*[/\\][^/\\]+?)-v?(\d+\.\d+\.\d+[0-9A-Za-z.+-]*)$`)

// localizePlugins puts the folders in place of the packages that have a zip, in the entries of
// the manifest as this run uses them, and keeps which zip belongs to which folder. Repeated
// calls change nothing.
func (e *env) localizePlugins(m *manifest) {
	if m == nil || len(m.Config.PluginFiles) == 0 {
		return
	}
	if m.localZips == nil {
		m.localZips, m.localFrom = map[string]artifact{}, map[string]string{}
	}
	for i, entry := range m.Config.Plugins {
		pkg := pluginPackage(entry)
		a, ok := m.Config.PluginFiles[pkg]
		if !ok || a.File == "" || !strings.HasSuffix(a.File, ".zip") {
			continue
		}
		local := pluginPath(e.localPluginDir(a))
		if changed, err := withPackage(entry, local); err == nil {
			m.Config.Plugins[i] = changed
			m.localZips[local], m.localFrom[local] = a, pkg
		}
	}
}

// withPackage: the entry (a string or an object with "package") naming another package.
func withPackage(entry json.RawMessage, pkg string) (json.RawMessage, error) {
	var s string
	if json.Unmarshal(entry, &s) == nil {
		return json.Marshal(pkg)
	}
	var o map[string]json.RawMessage
	if err := json.Unmarshal(entry, &o); err != nil {
		return nil, err
	}
	name, err := json.Marshal(pkg)
	if err != nil {
		return nil, err
	}
	o["package"] = name
	return json.Marshal(o)
}

// pluginFiles brings the zips of the plugins into their folders: a folder already unpacked
// from the same zip stays.
func (r *runner) pluginFiles() {
	e, m := r.e, r.m
	for _, entry := range m.Config.Plugins {
		local := pluginPackage(entry)
		a, ok := m.localZips[local]
		if !ok {
			continue
		}
		dir := e.localPluginDir(a)
		if have, _ := os.ReadFile(filepath.Join(dir, pluginMarker)); strings.TrimSpace(string(have)) == a.SHA256 {
			continue
		}
		label := "Plugin " + strings.TrimSuffix(a.File, ".zip") + " geladen"
		if r.dry {
			r.deviations = append(r.deviations, "Plugin "+strings.TrimSuffix(a.File, ".zip")+" fehlt")
			continue
		}
		file, err := e.fetch(a, r.set.Sources, filepath.Join(e.base, "downloads"))
		if err == nil {
			err = unpackPlugin(file, dir, a.SHA256)
			os.Remove(file)
		}
		if err != nil {
			r.problems = append(r.problems, label+" gescheitert: "+err.Error())
			continue
		}
		r.done = append(r.done, label)
	}
}

// unpackPlugin unpacks the zip of a plugin (one folder at the top, as build.mjs makes them)
// into dir: first beside it, then swapped in, the checksum of the zip last.
func unpackPlugin(file, dir, sum string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	work, err := os.MkdirTemp(filepath.Dir(dir), ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	top := ""
	for _, f := range z.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		first, rest, _ := strings.Cut(name, "/")
		switch {
		case top == "":
			top = first
		case first != top:
			return fmt.Errorf("%s hat mehr als einen Ordner", filepath.Base(file))
		}
		if rest == "" || strings.HasPrefix(name, "__MACOSX/") {
			continue
		}
		clean := filepath.Clean(filepath.FromSlash(rest))
		if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%s: ungültiger Name %q", filepath.Base(file), f.Name)
		}
		to := filepath.Join(work, clean)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := extract(f, to); err != nil {
			return err
		}
	}
	if !exists(filepath.Join(work, "package.json")) {
		return errors.New("im Plugin fehlt package.json")
	}
	if exists(dir) {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	if err := renameRetry(work, dir); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, pluginMarker), []byte(sum+"\n"), 0o644)
}

// prunePluginFolders removes the unpacked plugins the manifest no longer names, but keeps the
// newest earlier version of each plugin: a step back to it (stable rolled back) needs no
// download (a folder still in use on Windows stays and goes at the next update).
func (e *env) prunePluginFolders(m *manifest) {
	if m == nil || len(m.localZips) == 0 {
		return
	}
	keep := map[string]bool{}
	for _, a := range m.localZips {
		keep[filepath.Base(e.localPluginDir(a))] = true
	}
	dirs, _ := os.ReadDir(e.pluginsDir())
	var old []string
	for _, d := range dirs {
		if !d.IsDir() || keep[d.Name()] {
			continue
		}
		// Only what brain-setup unpacked itself, and folders an unpacking left behind.
		dir := filepath.Join(e.pluginsDir(), d.Name())
		if !strings.HasPrefix(d.Name(), ".new-") && !exists(filepath.Join(dir, pluginMarker)) {
			continue
		}
		old = append(old, d.Name())
	}
	for _, name := range previousVersions(old) {
		keep[name] = true
	}
	removed := 0
	for _, name := range old {
		dir := filepath.Join(e.pluginsDir(), name)
		if keep[name] {
			continue
		}
		if os.RemoveAll(dir) == nil {
			removed++
		}
	}
	if removed > 0 {
		e.say("• %d alte Plugin-Versionen entfernt", removed)
	}
}

var versionedName = regexp.MustCompile(`^(.+)-(\d+)\.(\d+)\.(\d+)$`)

// previousVersions: of folders named »<plugin>-<x.y.z>«, the newest version of each plugin.
func previousVersions(names []string) []string {
	best := map[string]string{}
	for _, n := range names {
		m := versionedName.FindStringSubmatch(n)
		if m == nil {
			continue
		}
		if b, ok := best[m[1]]; !ok || compareVersions(strings.TrimPrefix(n, m[1]+"-"), strings.TrimPrefix(b, m[1]+"-")) > 0 {
			best[m[1]] = n
		}
	}
	out := []string{}
	for _, n := range best {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// pluginTarget: a plugin as the service names it and as the manifest does, in one form, so
// that the two can be compared (a folder: without »file://«, forward slashes, any case).
func pluginTarget(pkg string) string {
	if !localPlugin(pkg) {
		return pkg
	}
	p := strings.TrimPrefix(pkg, "file://")
	if len(p) > 3 && p[0] == '/' && p[2] == ':' { // file:///C:/…
		p = p[1:]
	}
	return strings.ToLower(strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/"))
}
