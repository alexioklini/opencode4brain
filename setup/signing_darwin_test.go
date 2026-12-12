//go:build darwin

package main

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Our signature stays (re-signing would cost Calendar and Full Disk Access); ad hoc only for a
// program without it or a bundle it does not fit.
func TestSignDecision(t *testing.T) {
	ours := codeSig{identifier: bundleID, leaf: ourLeaf()}
	cases := []struct {
		name  string
		sig   codeSig
		valid bool
		adhoc bool
	}{
		{"ours, bundle fits", ours, true, false},
		{"ours, bundle does not fit", ours, false, true},
		{"ad hoc of an older version, holds", codeSig{identifier: bundleID}, true, false},
		{"ad hoc of an older version, broken", codeSig{identifier: bundleID}, false, true},
		{"Go's a.out", codeSig{identifier: "a.out"}, true, true},
		{"another certificate", codeSig{identifier: bundleID, leaf: strings.Repeat("0", 40)}, true, false},
		{"our certificate, other identifier", codeSig{identifier: "x.y", leaf: ourLeaf()}, true, true},
	}
	for _, c := range cases {
		adhoc, note := signDecision(c.sig, c.valid)
		if adhoc != c.adhoc || (adhoc && note == "") || (!adhoc && note != "") {
			t.Errorf("%s: adhoc=%v note=%q", c.name, adhoc, note)
		}
	}
	if (codeSig{identifier: bundleID}).ours() || !ours.ours() {
		t.Fatal("ours()")
	}
}

// The devices compare with the SHA-1 of the certificate in the repo.
func TestOurLeafIsTheCertificate(t *testing.T) {
	der, err := os.ReadFile(filepath.Join("signing", "brain-setup.cer"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum(der)
	if hex.EncodeToString(sum[:]) != ourLeaf() || len(ourLeaf()) != 40 {
		t.Fatalf("brain-setup.sha1 %q, certificate %x", ourLeaf(), sum)
	}
	if !strings.Contains(ourRequirement(), `certificate leaf = H"`+ourLeaf()+`"`) {
		t.Fatal(ourRequirement())
	}
}

// writeBundle writes CodeResources as codesign does: the program's signature seals its hash.
func TestCodeResourcesAsCodesignWritesThem(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "Brain Setup.app")
	data, err := os.ReadFile("/usr/bin/true")
	if err != nil {
		t.Skip(err)
	}
	program := filepath.Join(bundle, "Contents", "MacOS", "brain-setup")
	os.MkdirAll(filepath.Dir(program), 0o755)
	if err := os.WriteFile(program, data, 0o755); err != nil {
		t.Fatal(err)
	}
	// Apple's signature of »true«: not ours, so ad hoc – and codesign writes CodeResources itself.
	note, err := writeBundleNote(bundle, "0.0.0")
	if err != nil || note == "" {
		t.Fatalf("%q %v", note, err)
	}
	have, _ := os.ReadFile(filepath.Join(bundle, "Contents", "_CodeSignature", "CodeResources"))
	if !bytes.Equal(have, codeResources(appIconICNS())) {
		t.Fatalf("codesign wrote other CodeResources:\n%s", have)
	}
	if !bundleValid(bundle, false) || bundleValid(bundle, true) {
		t.Fatal("ad hoc bundle: valid, but not ours")
	}
	// Now it holds: nothing more is signed.
	if note, _ := writeBundleNote(bundle, "0.0.0"); note != "" {
		t.Fatalf("signed again: %q", note)
	}
}
