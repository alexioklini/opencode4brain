//go:build darwin

package main

// Our own signature on macOS. macOS keeps Calendar »Vollzugriff« and Full Disk Access by the
// app's designated requirement. Signed ad hoc that is the hash of the program, so every update
// asked again (0.24.8 → 0.25.0 → 0.25.1). Since 0.25.3 the release signs the app with our own
// certificate (setup/signing, build.mjs), and the requirement stays
//
//	identifier "dev.opencode4brain.setup" and certificate leaf = H"<SHA-1 of brain-setup.cer>"
//
// The release signs the program inside the app, so the program's signature seals Info.plist and
// _CodeSignature/CodeResources (the hashes of the icon). The update brings only the program;
// writeBundle writes those files byte for byte as the build had them, and the signature fits.
// The device never signs with our certificate – it has no key; it re-signs ad hoc only a program
// without our signature (versions before 0.25.3) or a bundle that does not fit.

import (
	"crypto/sha1"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed signing/brain-setup.sha1
var ourLeafFile string

// ourLeaf: the SHA-1 of our certificate, in lower case.
func ourLeaf() string { return strings.ToLower(strings.TrimSpace(ourLeafFile)) }

// ourRequirement: the designated requirement the release gives the app (build.mjs).
func ourRequirement() string {
	return fmt.Sprintf(`identifier "%s" and certificate leaf = H"%s"`, bundleID, ourLeaf())
}

// codeSig: what a program's signature says (not whether it is valid).
type codeSig struct {
	identifier string
	leaf       string // SHA-1 of the first certificate, lower case; "" for ad hoc
}

func (s codeSig) ours() bool { return s.identifier == bundleID && s.leaf != "" && s.leaf == ourLeaf() }

// readSignature reads identifier and certificate of a program file.
func readSignature(program string) codeSig {
	var s codeSig
	info, _ := exec.Command("/usr/bin/codesign", "-dv", program).CombinedOutput()
	for _, line := range strings.Split(string(info), "\n") {
		if v, ok := strings.CutPrefix(line, "Identifier="); ok {
			s.identifier = strings.TrimSpace(v)
		}
	}
	dir, err := os.MkdirTemp("", "brain-setup-sig")
	if err != nil {
		return s
	}
	defer os.RemoveAll(dir)
	prefix := filepath.Join(dir, "cert")
	if exec.Command("/usr/bin/codesign", "-d", "--extract-certificates="+prefix, program).Run() == nil {
		if der, err := os.ReadFile(prefix + "0"); err == nil {
			sum := sha1.Sum(der)
			s.leaf = hex.EncodeToString(sum[:])
		}
	}
	return s
}

// bundleValid: the bundle's signature holds (program, Info.plist, resources); with ours also
// our requirement.
func bundleValid(bundle string, ours bool) bool {
	args := []string{"--verify", "--strict"}
	if ours {
		args = append(args, "-R="+ourRequirement())
	}
	return exec.Command("/usr/bin/codesign", append(args, bundle)...).Run() == nil
}

// signDecision: whether the bundle is signed ad hoc, and the line for the log.
//   - our signature and the bundle fits: nothing (re-signing would lose it, and the permissions)
//   - our signature, the bundle does not fit: ad hoc, so that the app works (Local Network needs
//     the identifier); the permissions are asked once more
//   - another signature with our identifier that holds: nothing (ad hoc of a version before 0.25.3)
//   - otherwise (Go's »a.out«, a broken signature): ad hoc
func signDecision(s codeSig, valid bool) (adhoc bool, note string) {
	switch {
	case s.ours() && valid:
		return false, ""
	case s.ours():
		return true, "Brain Setup: die Signatur passt nicht zu den Dateien der App – ad hoc signiert, macOS fragt Kalender und Festplattenzugriff noch einmal"
	case s.identifier == bundleID && valid:
		return false, ""
	default:
		return true, "Brain Setup: Programm ohne unsere Signatur (Version vor 0.25.3) – ad hoc signiert"
	}
}

// signBundle seals the bundle ad hoc where signDecision says so, and returns the line for the
// log ("" when nothing was done). The Go linker signs the program as "a.out"; macOS then does
// not match the program to the app's entry under Privacy & Security, and a router in the local
// network stays unreachable even with "Local Network" switched on.
func signBundle(bundle string) string {
	program := filepath.Join(bundle, "Contents", "MacOS", "brain-setup")
	s := readSignature(program)
	adhoc, note := signDecision(s, bundleValid(bundle, s.ours()))
	if !adhoc {
		return ""
	}
	exec.Command("/usr/bin/codesign", "--force", "--sign", "-", "--identifier", bundleID, bundle).Run()
	return note
}

// codeResources: _CodeSignature/CodeResources as codesign writes it for our bundle (only the
// icon is a resource; Info.plist is sealed in the program's signature itself). build.mjs checks
// that a bundle written from these bytes verifies with the release's signature.
func codeResources(icon []byte) []byte {
	s1 := sha1.Sum(icon)
	s2 := sha256.Sum256(icon)
	return []byte(fmt.Sprintf(codeResourcesTemplate,
		base64.StdEncoding.EncodeToString(s1[:]), base64.StdEncoding.EncodeToString(s2[:])))
}

// keepSignature: the run of the version that is current. An older version (before 0.25.3)
// re-signed the new program ad hoc during the update, and our signature is gone: the program is
// fetched once more as the manifest has it and put back. Once per version (the marker file),
// so that a bundle that does not fit is not fetched again and again.
func (e *env) keepSignature(m *manifest, set *settings) {
	program := e.cliProgram()
	if os.Getenv("BRAIN_SETUP_NO_AGENT") != "" || !exists(program) {
		return
	}
	running, _ := os.Executable()
	if resolved, err := filepath.EvalSymlinks(running); err == nil {
		running = resolved
	}
	if resolved, err := filepath.EvalSymlinks(program); err != nil || resolved != running {
		return // a program outside the bundle (development, the download folder)
	}
	if readSignature(program).ours() {
		if !bundleValid(e.appBundle(), true) {
			// Info.plist or the icon of an older version: written anew for this version.
			if err := e.writeBundleFiles(); err != nil {
				e.say("Brain Setup: App nicht erneuert: %v", err)
			}
		}
		return
	}
	marker := filepath.Join(e.base, "signature-"+version)
	if exists(marker) {
		return
	}
	os.WriteFile(marker, []byte("fetched once more for our signature\n"), 0o644)
	a, ok := m.Setup.Files[e.programKey()]
	if !ok {
		return
	}
	file, err := e.fetch(a, set.Sources, filepath.Join(e.base, "downloads"))
	if err != nil {
		e.say("Brain Setup: Programm mit Signatur nicht geladen: %v", err)
		return
	}
	defer os.Remove(file)
	if !readSignature(file).ours() {
		return // a release without our signature (development)
	}
	data, err := programFrom(file, e.exe("brain-setup"))
	if err == nil {
		err = e.putProgram(data, program)
	}
	if err == nil {
		err = e.writeBundleFiles()
	}
	if err != nil {
		e.say("Brain Setup: Programm mit Signatur nicht abgelegt: %v", err)
		return
	}
	e.say("Brain Setup: Programm mit unserer Signatur wieder abgelegt (ein älteres Update hatte es ad hoc signiert)")
}

const codeResourcesTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>files</key>
	<dict>
		<key>Resources/AppIcon.icns</key>
		<data>
		%s
		</data>
	</dict>
	<key>files2</key>
	<dict>
		<key>Resources/AppIcon.icns</key>
		<dict>
			<key>hash2</key>
			<data>
			%s
			</data>
		</dict>
	</dict>
	<key>rules</key>
	<dict>
		<key>^Resources/</key>
		<true/>
		<key>^Resources/.*\.lproj/</key>
		<dict>
			<key>optional</key>
			<true/>
			<key>weight</key>
			<real>1000</real>
		</dict>
		<key>^Resources/.*\.lproj/locversion.plist$</key>
		<dict>
			<key>omit</key>
			<true/>
			<key>weight</key>
			<real>1100</real>
		</dict>
		<key>^Resources/Base\.lproj/</key>
		<dict>
			<key>weight</key>
			<real>1010</real>
		</dict>
		<key>^version.plist$</key>
		<true/>
	</dict>
	<key>rules2</key>
	<dict>
		<key>.*\.dSYM($|/)</key>
		<dict>
			<key>weight</key>
			<real>11</real>
		</dict>
		<key>^(.*/)?\.DS_Store$</key>
		<dict>
			<key>omit</key>
			<true/>
			<key>weight</key>
			<real>2000</real>
		</dict>
		<key>^(Frameworks|SharedFrameworks|PlugIns|Plug-ins|XPCServices|Helpers|MacOS|Library/(Automator|Spotlight|LoginItems))/</key>
		<dict>
			<key>nested</key>
			<true/>
			<key>weight</key>
			<real>10</real>
		</dict>
		<key>^.*</key>
		<true/>
		<key>^Info\.plist$</key>
		<dict>
			<key>omit</key>
			<true/>
			<key>weight</key>
			<real>20</real>
		</dict>
		<key>^PkgInfo$</key>
		<dict>
			<key>omit</key>
			<true/>
			<key>weight</key>
			<real>20</real>
		</dict>
		<key>^Resources/</key>
		<dict>
			<key>weight</key>
			<real>20</real>
		</dict>
		<key>^Resources/.*\.lproj/</key>
		<dict>
			<key>optional</key>
			<true/>
			<key>weight</key>
			<real>1000</real>
		</dict>
		<key>^Resources/.*\.lproj/locversion.plist$</key>
		<dict>
			<key>omit</key>
			<true/>
			<key>weight</key>
			<real>1100</real>
		</dict>
		<key>^Resources/Base\.lproj/</key>
		<dict>
			<key>weight</key>
			<real>1010</real>
		</dict>
		<key>^[^/]+$</key>
		<dict>
			<key>nested</key>
			<true/>
			<key>weight</key>
			<real>10</real>
		</dict>
		<key>^embedded\.provisionprofile$</key>
		<dict>
			<key>weight</key>
			<real>20</real>
		</dict>
		<key>^version\.plist$</key>
		<dict>
			<key>weight</key>
			<real>20</real>
		</dict>
	</dict>
</dict>
</plist>
`
