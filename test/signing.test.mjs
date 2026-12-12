// Signing Brain Setup for macOS (setup/signing/sign.mjs, setup/build.mjs): our certificate,
// never ad hoc for a release.
import { test } from "node:test"
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { codesignArgs, drOK, leaf, plan, requirement } from "../setup/signing/sign.mjs"

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), "..")

test("the noted SHA-1 is the certificate's", () => {
  assert.match(leaf(), /^[0-9a-f]{40}$/)
})

test("without the keychain the build stops; ad hoc only for development", () => {
  assert.throws(() => plan({ env: {}, home: "/nirgends", exists: () => false }), /make-cert\.sh/)
  assert.deepEqual(plan({ env: { BRAIN_SETUP_ADHOC: "1" }, exists: () => false }), { mode: "adhoc" })
  assert.throws(() => plan({ env: { BRAIN_SETUP_ADHOC: "1" }, publish: true }), /nicht veröffentlicht/)
  const p = plan({ env: { BRAIN_SETUP_SIGNING_DIR: "/k" }, exists: () => true })
  assert.equal(p.mode, "ours")
  assert.equal(p.keychain, "/k/brain-setup.keychain-db")
})

test("signed with identifier and an explicit requirement on the leaf certificate", () => {
  const sha1 = "ab".repeat(20)
  const args = codesignArgs({ mode: "ours", keychain: "/k/kc" }, "/x/Brain Setup.app", sha1)
  assert.ok(args.includes("--keychain") && args.includes("/k/kc"))
  assert.ok(args.includes(`-r=designated => identifier "dev.opencode4brain.setup" and certificate leaf = H"${sha1}"`))
  assert.ok(!args.includes("runtime"), "no hardened runtime: it would need entitlements for calendar and Apple events")
  assert.ok(drOK(`Executable=/x\ndesignated => ${requirement(sha1)}\n`, sha1))
  assert.ok(!drOK('designated => cdhash H"0123"', sha1))
})

test("build.mjs signs with the plan and checks the requirement", () => {
  const build = readFileSync(path.join(root, "setup", "build.mjs"), "utf8")
  assert.match(build, /signingPlan\(\{ publish: arg\("--publish"\)\.length > 0 \}\)/)
  assert.match(build, /codesignArgs\(signing, bundle, ourLeaf\)/)
  assert.match(build, /drOK\(dr, ourLeaf\)/)
  assert.doesNotMatch(build, /"--sign", "-"/, "no ad hoc signature in build.mjs itself")
})
