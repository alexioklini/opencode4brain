// Signing Brain Setup for macOS with our own certificate (make-cert.sh), for build.mjs.
// macOS keeps Calendar and Full Disk Access by the designated requirement; with this one it stays
// the same from version to version (an ad hoc signature's requirement is the program's hash).
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import { existsSync, readFileSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"

const here = path.dirname(fileURLToPath(import.meta.url))
export const identifier = "dev.opencode4brain.setup"

// leaf: the SHA-1 of the certificate in the repo (brain-setup.cer), lower case; brain-setup.sha1
// must say the same (the devices compare with it).
export function leaf(dir = here) {
  const cer = readFileSync(path.join(dir, "brain-setup.cer"))
  const sum = createHash("sha1").update(cer).digest("hex")
  const noted = readFileSync(path.join(dir, "brain-setup.sha1"), "utf8").trim().toLowerCase()
  if (noted !== sum) throw new Error(`signing/brain-setup.sha1 (${noted}) passt nicht zu brain-setup.cer (${sum})`)
  return sum
}

export const requirement = (sha1) => `identifier "${identifier}" and certificate leaf = H"${sha1}"`

// plan: how this build signs. Our certificate from the keychain of make-cert.sh; ad hoc only for
// a development build with BRAIN_SETUP_ADHOC=1, never for a release (publish). Without the
// keychain it stops: an ad hoc release would cost every Mac its Calendar and Full Disk Access.
export function plan({ env = process.env, home = os.homedir(), publish = false, exists = existsSync } = {}) {
  if (env.BRAIN_SETUP_ADHOC) {
    if (publish) throw new Error("BRAIN_SETUP_ADHOC: ad hoc signiert wird nicht veröffentlicht")
    return { mode: "adhoc" }
  }
  const dir = env.BRAIN_SETUP_SIGNING_DIR || path.join(home, ".config", "opencode4brain", "signing")
  const keychain = path.join(dir, "brain-setup.keychain-db")
  const password = path.join(dir, "keychain-password")
  if (!exists(keychain) || !exists(password)) {
    throw new Error(`Signatur-Schlüsselbund fehlt (${keychain}): setup/signing/make-cert.sh einmal auf dem Build-Mac ausführen (oder --restore aus der .p12-Sicherung); nur zum Entwickeln: BRAIN_SETUP_ADHOC=1`)
  }
  return { mode: "ours", keychain, password }
}

// codesignArgs: the call for a bundle or program.
export function codesignArgs(p, target, sha1) {
  if (p.mode === "adhoc") return ["--force", "--sign", "-", "--identifier", identifier, target]
  return ["--force", "--sign", sha1.toUpperCase(), "--keychain", p.keychain, "--identifier", identifier,
    "--timestamp=none", `-r=designated => ${requirement(sha1)}`, target]
}

// drOK: the output of `codesign -d -r-` names our identifier and certificate, not a hash.
export const drOK = (text, sha1) =>
  text.includes(`designated => ${requirement(sha1)}`) && !/cdhash/.test(text)

// unlock: the keychain of make-cert.sh, without a dialog. The password is never printed.
export function unlock(p) {
  if (p.mode !== "ours") return
  const pw = readFileSync(p.password, "utf8").trim()
  execFileSync("security", ["unlock-keychain", "-p", pw, p.keychain], { stdio: "ignore" })
}
