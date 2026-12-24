// Builds brain-setup for every platform and, on request, publishes that version in a channel.
//   node setup/build.mjs                       -> release/setup/brain-setup-<platform>[.exe]
//   node setup/build.mjs --publish beta        -> also: the "setup" part of channels/beta.json, its serial
//                                                 raised, signed (with stable also: checksums into
//                                                 install.sh/install.ps1)
//   node setup/build.mjs --promote stable      -> after the test on beta: channels/stable.json gets the
//                                                 content of beta.json (own channel, serial +1, "beta":
//                                                 the promoted beta's serial), signed;
//                                                 install.sh/install.ps1 name its version. Only when
//                                                 abnahme/protokoll.md has this beta's serial passed on
//                                                 both test VMs for every area – the short acceptance
//                                                 (»<area>-kurz«, --voll: the full runs; --bereiche a,b:
//                                                 only these); else --ohne-abnahme "<Begründung>"
//   node setup/build.mjs --sign stable         -> only raise the serial of channels/stable.json and sign it
//                                                 (after editing the manifest by hand)
//   Every --publish also writes the "opencode" part (the CLI for macOS and Windows, x64 and arm64)
//   of the version OPENCODE below from opencode's GitHub release v<version>, checksums and sizes as
//   GitHub states them; --opencode <version> takes another one for this call.
//   node setup/build.mjs --opencode-show [2.6.4] -> only print that part (changes nothing)
//   Every --publish drops the part "desktop": opencode's desktop app is not shipped since 0.36.0
//   (brain-setup removes the one it installed, desktop_alt.go).
//   node setup/build.mjs --wrap-git beta,stable
//                                              -> the same for PortableGit (Git Bash for Windows,
//                                                 .7z.exe from Git for Windows), release "git-v<version>"
//   node setup/build.mjs --wrap-hex beta[,stable] [--hex-version 3.8.1]
//                                              -> Hex (speech to text for meeting transcripts) from its
//                                                 release feed: Mac zip as it is, Windows hex.exe + hex.com
//                                                 in one zip per architecture, checked against the feed's
//                                                 checksums, release "hex-v<version>", manifest "hex"
//   node setup/build.mjs --plugin-zips beta,stable
//                                              -> the zip of each plugin from its release into
//                                                 config.pluginFiles (no git needed on the devices);
//                                                 together with --publish beta (same channels) in one
//                                                 call: one signature, the serial rises once
//   node setup/build.mjs --agents beta,stable  -> the specialised agents of setup/agents/ (one .json each,
//                                                 icon as .svg beside it) as brain-agents.json into
//                                                 config.files of the channels, manifest signed
//   node setup/build.mjs --agents-out <file>   -> only that file, to try it on this computer
//   node setup/build.mjs --verify beta,stable  -> every file a manifest names can be downloaded and is as
//                                                 large as it says, brain-setup and the plugin zips also
//                                                 with their checksum; run before the manifests go to the
//                                                 router or main is pushed (devices take them at once).
//                                                 --publish builds the programs again (a new Mac signature =
//                                                 other bytes): upload the files of release/setup AFTER it
// Windows files are always zipped: firewalls refuse .exe downloads.
// The secret key lies outside the repository: $BRAIN_SETUP_KEY, else ~/.config/opencode4brain/setup-signing.key.
import { execFileSync } from "node:child_process"
import { createHash } from "node:crypto"
import { copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, rmSync, utimesSync, writeFileSync } from "node:fs"
import os from "node:os"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { codesignArgs, drOK, leaf as signingLeaf, plan as signingPlan, requirement as signingRequirement, unlock as unlockSigning } from "./signing/sign.mjs"

const here = path.dirname(fileURLToPath(import.meta.url))
const out = path.join(here, "..", "release", "setup")
const version = readFileSync(path.join(here, "version.txt"), "utf8").trim()
// an empty one was built into the programs and the addresses once (setup 0.41.2, never handed out)
if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error(`setup/version.txt: »${version}« is no version`)
const key = process.env.BRAIN_SETUP_KEY || path.join(os.homedir(), ".config", "opencode4brain", "setup-signing.key")
const release = `https://github.com/alexioklini/opencode4brain/releases/download/setup-v${version}/`
// macOS needs cgo (menu bar, window); Windows gets a console program ("-cli", brain-setup.exe)
// and the app without a console window ("-app", brain-setup-app.exe), both without cgo, each
// zipped on its own.
const targets = [
  { platform: "darwin-arm64", GOOS: "darwin", GOARCH: "arm64", cgo: true },
  { platform: "darwin-x64", GOOS: "darwin", GOARCH: "amd64", cgo: true },
  { platform: "windows-x64-cli", GOOS: "windows", GOARCH: "amd64" },
  { platform: "windows-arm64-cli", GOOS: "windows", GOARCH: "arm64" },
  { platform: "windows-x64-app", GOOS: "windows", GOARCH: "amd64", gui: true },
  { platform: "windows-arm64-app", GOOS: "windows", GOARCH: "arm64", gui: true },
]
const quiet = { CGO_CFLAGS: "-Wno-deprecated-literal-operator", CGO_CXXFLAGS: "-Wno-deprecated-literal-operator" }
const go = (args, env = {}) => execFileSync("go", args, { cwd: here, stdio: ["ignore", "pipe", "inherit"], env: { ...process.env, ...env } }).toString()
const arg = (name) => {
  const i = process.argv.indexOf(name)
  return i < 0 ? [] : (process.argv[i + 1] || "").split(",").filter(Boolean)
}

// Serial up, date of today, signature beside it. The program itself signs, and refuses a
// key it would not trust.
const sign = (channel, change = () => {}) => {
  const file = path.join(here, "channels", `${channel}.json`)
  const manifest = JSON.parse(readFileSync(file, "utf8"))
  change(manifest)
  manifest.serial += 1
  // »Neuigkeiten« for the people (neuigkeiten.go): on beta the entries up to this serial; a
  // promoted stable takes them over from the beta it equals
  if (channel === "beta") {
    const { eintraege: all, versionen } = JSON.parse(readFileSync(path.join(here, "neuigkeiten.json"), "utf8"))
    if (all.some((e) => e.beta === manifest.serial) && !versionen.some((v) => v.von <= manifest.serial && !(v.bis < manifest.serial))) throw new Error(`neuigkeiten.json: Beta ${manifest.serial} gehört zu keiner Version – oben in »versionen« einen Block {von, highlights} anlegen`)
    manifest.neuigkeiten = all.filter((e) => e.beta <= manifest.serial).sort((a, b) => b.beta - a.beta).slice(0, 40)
    manifest.neuigkeitenVersionen = versionen.filter((v) => v.von <= manifest.serial)
  }
  manifest.released = new Date().toISOString().slice(0, 10)
  writeFileSync(file, JSON.stringify(manifest, null, 2) + "\n")
  process.stdout.write(go(["run", ".", "sign", file, "--key", key]))
  console.log(`${channel}: serial ${manifest.serial}`)
}

// The specialised agents: definitions made centrally, one file each, the icon read in.
const agentsJSON = () => {
  const dir = path.join(here, "agents")
  const agents = readdirSync(dir).filter((f) => f.endsWith(".json")).sort().map((f) => {
    const a = JSON.parse(readFileSync(path.join(dir, f), "utf8"))
    for (const key of ["id", "name", "prompt", "inputs", "output"]) if (!a[key]) throw new Error(`${f}: ${key} fehlt`)
    if (a.icon && a.icon.endsWith(".svg")) a.icon = readFileSync(path.join(dir, a.icon), "utf8").trim()
    return a
  })
  return JSON.stringify({ agents })
}
// The two scripts for the first installation name the version of stable and check what they load.
const stampInstall = (setup) => {
  const stamp = (name, edits) => {
    const file = path.join(here, name)
    let text = readFileSync(file, "utf8")
    for (const [pattern, value] of edits) {
      if (!pattern.test(text)) throw new Error(`${name}: ${pattern} not found`)
      text = text.replace(pattern, value)
    }
    writeFileSync(file, text)
  }
  stamp("install.sh", [
    [/^VERSION=.*$/m, `VERSION=${setup.version}`],
    [/^SHA_ARM64=.*$/m, `SHA_ARM64=${setup.files["darwin-arm64"].sha256}`],
    [/^SHA_X64=.*$/m, `SHA_X64=${setup.files["darwin-x64"].sha256}`],
  ])
  stamp("install.ps1", [
    [/^\$Version = .*$/m, `$Version = '${setup.version}'`],
    [/^\$ShaX64 = .*$/m, `$ShaX64 = '${setup.files["windows-x64-cli"].sha256}'`],
    [/^\$ShaArm64 = .*$/m, `$ShaArm64 = '${setup.files["windows-arm64-cli"].sha256}'`],
  ])
}

// What passed the test on beta becomes stable: the content of channels/beta.json, with the channel
// name of stable and its own serial raised by one; the install scripts then name its version.
if (arg("--promote").length) {
  const tested = JSON.parse(readFileSync(path.join(here, "channels", "beta.json"), "utf8"))
  // The gate: this beta's acceptance on both test VMs (abnahme/protokoll.md), before anything changes.
  const { gate } = await import("../abnahme/gate.mjs")
  const i = process.argv.indexOf("--ohne-abnahme")
  const reason = i < 0 ? "" : (process.argv[i + 1] || "").trim()
  if (i >= 0 && (!reason || reason.startsWith("--"))) throw new Error('--ohne-abnahme braucht eine Begründung: --ohne-abnahme "<Begründung>"')
  // what the gate asks for: the router's group »Abnahme« (the list on the page »Tests«), nothing else
  let members
  try {
    const { execFileSync } = await import("node:child_process")
    members = JSON.parse(execFileSync("python3", [path.join(here, "..", "tools", "testbericht.py"), "--gruppe-zeigen", "Abnahme"], { encoding: "utf8" })).e2e
  } catch (error) {
    if (!reason) throw new Error(`Die Gruppe »Abnahme« im Router ist nicht lesbar – ohne sie keine Freigabe (${String(error.message || error).split("\n")[0]})`)
  }
  const open = gate({ serial: tested.serial, areas: arg("--bereiche"), members, without: reason, full: process.argv.includes("--voll") })
  if (open.without) console.log(`ohne Abnahme (${open.without}) – fehlte: ${open.missing.join("; ")}`)
  else console.log(`abgenommen: Beta ${tested.serial}, ${open.areas.join(", ")} auf allen Test-VMs`)
  // the version in the news that this promotion makes: the block without a number gets it
  const newsFile = path.join(here, "neuigkeiten.json")
  const news = JSON.parse(readFileSync(newsFile, "utf8"))
  const nextVersion = news.versionen.find((v) => !v.version)
  if (!nextVersion || nextVersion.von > tested.serial) throw new Error("neuigkeiten.json: oben in »versionen« fehlt der Block der neuen Version (von, highlights)")
  for (const channel of arg("--promote")) {
    if (channel === "beta") throw new Error("--promote takes the channel that receives beta, e.g. stable")
    sign(channel, (manifest) => {
      const keep = { channel: manifest.channel, serial: manifest.serial }
      for (const k of Object.keys(manifest)) delete manifest[k]
      // `beta`: the serial of the beta this stable was promoted from, signed with the rest; the
      // router keeps the test runs of that beta and later ones by it (brain-setup ignores the field)
      Object.assign(manifest, tested, keep, { beta: tested.serial })
      if (channel === "stable") {
        Object.assign(nextVersion, { version: keep.serial + 1, bis: tested.serial, datum: new Date().toISOString().slice(0, 10) })
        manifest.neuigkeitenVersionen = news.versionen
        // the texts as they stand now: a wording put right after the test needs no beta of its own
        manifest.neuigkeiten = news.eintraege.filter((e) => e.beta <= tested.serial).sort((x, y) => y.beta - x.beta).slice(0, 40)
        writeFileSync(newsFile, JSON.stringify(news, null, 2) + "\n")
      }
    })
  }
  stampInstall(tested.setup)
  process.exit(0)
}

// Before the devices see a state: every address answers, with the size the manifest gives. A
// device that met a missing file would count the update as failed.
if (arg("--verify").length) {
  let bad = 0
  for (const channel of arg("--verify")) {
    const manifest = JSON.parse(readFileSync(path.join(here, "channels", `${channel}.json`), "utf8"))
    const parts = ["setup", "opencode", "git", "hex"].map((part) => [part, (manifest[part] || {}).files || {}])
    parts.push(["plugin", manifest.config?.pluginFiles || {}])
    for (const [part, files] of parts) {
      for (const [platform, file] of Object.entries(files)) {
        if (!file.url) continue
        let res
        try {
          res = await fetch(file.url, { method: "HEAD", redirect: "follow" })
        } catch (err) {
          res = { ok: false, status: err.message }
        }
        const size = Number(res.headers?.get("content-length") || 0)
        let ok = res.ok && (!file.size || !size || size === file.size)
        let why = res.status
        // brain-setup and the plugin zips: also the checksum (beta 140: --publish built and signed
        // the Mac programs again after the upload – same size, other bytes, every Mac refused them).
        if (ok && file.sha256 && (part === "setup" || part === "plugin")) {
          try {
            const body = await fetch(file.url, { redirect: "follow" })
            const sum = createHash("sha256").update(Buffer.from(await body.arrayBuffer())).digest("hex")
            if (sum !== file.sha256) { ok = false; why = `Prüfsumme ${sum.slice(0, 12)} statt ${file.sha256.slice(0, 12)}` }
          } catch (err) {
            ok = false; why = err.message
          }
        }
        if (!ok) bad++
        console.log(`${ok ? "ok  " : "FEHLT"} ${channel} ${part} ${platform} ${why} ${file.url}`)
      }
    }
  }
  if (bad) {
    console.error(`${bad} Datei(en) nicht erreichbar – Stand NICHT verteilen`)
    process.exit(1)
  }
  process.exit(0)
}
if (arg("--agents-out").length) {
  writeFileSync(arg("--agents-out")[0], agentsJSON() + "\n")
  process.exit(0)
}
if (arg("--agents").length) {
  const text = agentsJSON()
  for (const channel of arg("--agents")) sign(channel, (manifest) => {
    manifest.config.files = { ...(manifest.config.files || {}), "brain-agents.json": text }
  })
  process.exit(0)
}

// The zips of the plugins (opencode4brain, wiki, ansichten, …) as config.pluginFiles: brain-setup
// unpacks them instead of opencode installing the git addresses, for which a device needs git.
// The zip is the one asset of the plugin's release (the tag of its git address).
// With --publish in the same call the zips go into the same signature (one serial for the whole
// release, not two); alone (a plugin-only release) they are signed here.
const pluginZips = (channel, manifest) => {
    const repo = "alexioklini/opencode4brain"
    const files = {}
    for (const entry of manifest.config.plugins || []) {
      const pkg = typeof entry === "string" ? entry : entry.package
      const m = /^git\+https:\/\/github\.com\/alexioklini\/opencode4brain\.git#([^:]+)/.exec(pkg || "")
      if (!m) continue
      const assets = JSON.parse(execFileSync("gh", ["release", "view", m[1], "--repo", repo, "--json", "assets"]).toString()).assets
        .filter((a) => a.name.endsWith(".zip"))
      if (assets.length !== 1) throw new Error(`${m[1]}: ${assets.length} zip files in the release`)
      const a = assets[0]
      if (!/^sha256:[0-9a-f]{64}$/.test(a.digest || "")) throw new Error(`${m[1]}: no checksum from GitHub`)
      files[pkg] = { file: a.name, url: a.url, sha256: a.digest.slice(7), size: a.size }
      console.log(channel, pkg, "→", a.name)
    }
    manifest.config.pluginFiles = files
}
const zipChannels = arg("--plugin-zips")
const publishChannels = arg("--publish")
const missing = zipChannels.filter((c) => publishChannels.length && !publishChannels.includes(c))
if (missing.length) throw new Error(`--plugin-zips ${missing.join(",")} without --publish for it: give both the same channels, or --plugin-zips alone`)
if (zipChannels.length && !publishChannels.length) {
  for (const channel of zipChannels) sign(channel, (manifest) => pluginZips(channel, manifest))
  process.exit(0)
}

if (arg("--sign").length) {
  for (const channel of arg("--sign")) sign(channel)
  process.exit(0)
}

// A zip with one file, the same bytes for the same file (fixed time, no extra fields).
const zipOne = (file, zip) => {
  const fixed = new Date("2020-01-01T00:00:00Z")
  utimesSync(file, fixed, fixed)
  rmSync(zip, { force: true })
  execFileSync("zip", ["-q", "-X", "-j", zip, file])
}
const sha = (file) => createHash("sha256").update(readFileSync(file)).digest("hex")

// The Windows .exe files of a part of the manifest, zipped and attached to the release
// "<tag>-v<version>" of this repository; the manifest then names the zip.
const wrapWindows = (channels, part, tagPrefix, title, notes) => {
  const work = path.join(out, part)
  mkdirSync(work, { recursive: true })
  const done = {}
  for (const channel of channels) {
    sign(channel, (manifest) => {
      const product = manifest[part]
      if (!product) throw new Error(`${channel}: no part "${part}"`)
      const tag = `${tagPrefix}-v${product.version}`
      for (const [platform, a] of Object.entries(product.files)) {
        if (!platform.startsWith("windows-") || !a.file.endsWith(".exe")) continue
        // PortableGit-….7z.exe → PortableGit-….zip
        const zipName = a.file.replace(/(\.7z)?\.exe$/, ".zip")
        if (!done[zipName]) {
          const exe = path.join(work, path.basename(new URL(a.url).pathname))
          if (!existsSync(exe) || sha(exe) !== a.sha256) {
            console.log("loading", a.url)
            execFileSync("curl", ["-fsSL", "-o", exe, a.url], { stdio: "inherit" })
          }
          if (sha(exe) !== a.sha256) throw new Error(`${a.url}: checksum differs from the manifest`)
          const zip = path.join(work, zipName)
          zipOne(exe, zip)
          const repo = "alexioklini/opencode4brain"
          try {
            execFileSync("gh", ["release", "view", tag, "--repo", repo], { stdio: "ignore" })
          } catch {
            execFileSync("gh", ["release", "create", tag, "--repo", repo, "--title", title(product.version), "--notes", notes], { stdio: "inherit" })
          }
          execFileSync("gh", ["release", "upload", tag, zip, "--clobber", "--repo", repo], { stdio: "inherit" })
          done[zipName] = {
            file: zipName,
            url: `https://github.com/${repo}/releases/download/${tag}/${zipName}`,
            sha256: sha(zip),
            size: readFileSync(zip).length,
          }
          console.log("wrapped", zipName, done[zipName].sha256)
        }
        product.files[platform] = done[zipName]
      }
    })
  }
}

// The opencode CLI of a release of opencode: one zip per platform, as GitHub lists it with its
// checksum. The zip holds only the program (opencode, opencode.exe); brain-setup takes it from
// GitHub directly like before (no wrapping: it is no .exe).
const OPENCODE_REPO = "anomalyco/opencode"
const OPENCODE_ASSETS = { "darwin-arm64": "opencode-darwin-arm64.zip", "darwin-x64": "opencode-darwin-x64.zip",
  "windows-x64": "opencode-windows-x64.zip", "windows-arm64": "opencode-windows-arm64.zip" }
// The opencode version Brain Agent ships (0.36.0: 2.6.4, without the desktop app).
const OPENCODE = "2.6.4"
const opencodePart = (v) => {
  const assets = JSON.parse(execFileSync("gh", ["release", "view", `v${v}`, "--repo", OPENCODE_REPO, "--json", "assets"]).toString()).assets
  const files = {}
  for (const [platform, name] of Object.entries(OPENCODE_ASSETS)) {
    const a = assets.find((x) => x.name === name)
    if (!a) throw new Error(`opencode ${v}: ${name} fehlt im Release`)
    if (!/^sha256:[0-9a-f]{64}$/.test(a.digest || "")) throw new Error(`opencode ${v}: ${name} ohne Prüfsumme von GitHub`)
    files[platform] = { file: `opencode-${v}-${platform}.zip`, url: `https://github.com/${OPENCODE_REPO}/releases/download/v${v}/${name}`, sha256: a.digest.slice(7), size: a.size }
  }
  return { version: v, policy: "exact", files }
}
if (process.argv.includes("--opencode-show")) {
  console.log(JSON.stringify(opencodePart(arg("--opencode-show")[0] || OPENCODE), null, 2))
  process.exit(0)
}
if (arg("--opencode").length && !arg("--publish").length) throw new Error("--opencode only together with --publish <channels>")
const opencodeVersion = arg("--opencode")[0] || OPENCODE
if (arg("--wrap-hex").length) {
  const feedBase = "https://anoma.ly"
  const feed = await (await fetch(`${feedBase}/release/hex/desktop/stable.json`)).json()
  const want = arg("--hex-version")[0] || feed.release.version
  if (feed.release.version !== want) throw new Error(`Hex ${want}: the feed offers ${feed.release.version}`)
  const t = feed.release.targets
  const work = path.join(out, "hex", want)
  mkdirSync(work, { recursive: true })
  const load = (target, name) => {
    const a = t[target]
    if (!a) throw new Error(`Hex ${want}: no ${target}`)
    const file = path.join(work, target, name)
    mkdirSync(path.dirname(file), { recursive: true })
    if (!existsSync(file) || sha(file) !== a.sha256) {
      console.log("loading", target)
      execFileSync("curl", ["-fsSL", "-o", file, feedBase + a.url], { stdio: "inherit" })
    }
    if (sha(file) !== a.sha256) throw new Error(`Hex ${target}: checksum differs from the feed`)
    return file
  }
  const fixed = new Date("2020-01-01T00:00:00Z")
  const zips = {}
  const mac = path.join(work, `Hex-${want}-macos-arm64.zip`)
  copyFileSync(load("macos-arm64", "Hex.zip"), mac)
  zips["darwin-arm64"] = mac
  for (const arch of ["x64", "arm64"]) {
    const exe = load(`windows-${arch}`, "hex.exe"), com = load(`windows-${arch}-cli`, "hex.com")
    for (const f of [exe, com]) utimesSync(f, fixed, fixed)
    const zip = path.join(work, `Hex-${want}-windows-${arch}.zip`)
    rmSync(zip, { force: true })
    execFileSync("zip", ["-q", "-X", "-j", zip, exe, com])
    zips[`windows-${arch}`] = zip
  }
  const repo = "alexioklini/opencode4brain", tag = `hex-v${want}`
  try {
    execFileSync("gh", ["release", "view", tag, "--repo", repo], { stdio: "ignore" })
  } catch {
    execFileSync("gh", ["release", "create", tag, "--repo", repo, "--title", `Hex ${want} (Spracherkennung für Besprechungen)`, "--notes",
      "Hex von anomalyco (https://github.com/anomalyco/hex, MIT) aus seinem Release-Feed, geprüft gegen dessen Prüfsummen: macOS (Apple silicon) unverändert, Windows hex.exe und hex.com je Architektur in einer ZIP-Datei. brain-setup legt Hex ohne Installer in seinen eigenen Ordner und startet es verborgen; die Prüfsummen stehen im signierten Manifest."], { stdio: "inherit" })
  }
  execFileSync("gh", ["release", "upload", tag, ...Object.values(zips), "--clobber", "--repo", repo], { stdio: "inherit" })
  const files = {}
  for (const [platform, zip] of Object.entries(zips)) {
    files[platform] = { file: path.basename(zip), url: `https://github.com/${repo}/releases/download/${tag}/${path.basename(zip)}`, sha256: sha(zip), size: readFileSync(zip).length }
  }
  for (const channel of arg("--wrap-hex")) sign(channel, (manifest) => { manifest.hex = { version: want, policy: "exact", files } })
  console.log("hex", want, Object.keys(files).join(", "))
  process.exit(0)
}
if (arg("--wrap-git").length) {
  wrapWindows(arg("--wrap-git"), "git", "git", (v) => `PortableGit ${v} für Windows (gezippt)`,
    "PortableGit von Git for Windows (https://github.com/git-for-windows/git) unverändert in einer ZIP-Datei, weil Firewalls .exe-Downloads sperren. brain-setup richtet damit Git Bash ein, wo ein Gerät keines hat; die Prüfsummen stehen im signierten Manifest.")
  process.exit(0)
}

// macOS: signed with our own certificate (signing/), else the build stops – before anything is built.
const signing = signingPlan({ publish: arg("--publish").length > 0 })
const ourLeaf = signingLeaf()
if (signing.mode === "adhoc") console.log("WARNUNG: BRAIN_SETUP_ADHOC – die macOS-App ist nur ad hoc signiert (nur zum Entwickeln)")
unlockSigning(signing)

go(["vet", "."], quiet)
go(["vet", "."], { GOOS: "windows", GOARCH: "amd64" })
go(["test", "."], quiet)
rmSync(out, { recursive: true, force: true })
mkdirSync(out, { recursive: true })
// The icon of the Windows programs (Explorer, taskbar): a resource object Go links in by
// itself, made by the program from its drawn icon (winres.go); removed after the build.
const syso = ["amd64", "arm64"].map((arch) => path.join(here, `rsrc_windows_${arch}.syso`))
for (const file of syso) go(["run", ".", "winicon", file, file.match(/_(amd64|arm64)\.syso$/)[1]], quiet)
process.on("exit", () => syso.forEach((file) => rmSync(file, { force: true })))
// The oldest macOS the programs start on. Without it cgo takes the SDK of the build Mac: built on
// macOS 27.3, the bundle said »minos 27.3«, and LaunchServices refused it on 27.2.1 (error
// -10825) – the app did not start anew after an update (beta 151, mac-test); the program itself
// still ran from the command line.
const MAC_MIN = "13.0"
const macTarget = { MACOSX_DEPLOYMENT_TARGET: MAC_MIN, CGO_CFLAGS: `-mmacosx-version-min=${MAC_MIN}`, CGO_LDFLAGS: `-mmacosx-version-min=${MAC_MIN}` }
function checkMinOS(file) {
  const out = execFileSync("vtool", ["-show-build", file], { encoding: "utf8" })
  const minos = (out.match(/minos (\S+)/) || [])[1]
  if (minos !== MAC_MIN) throw new Error(`${file}: minos ${minos}, erwartet ${MAC_MIN}`)
}
const files = {}
for (const t of targets) {
  const flags = `-s -w -X main.version=${version}` + (t.gui ? " -X main.guiBuild=1 -H=windowsgui" : "")
  const build = (to) =>
    // Without paths and version-control data the same source gives the same file.
    go(["build", "-trimpath", "-buildvcs=false", "-ldflags", flags, "-o", to, "."],
      { ...quiet, GOOS: t.GOOS, GOARCH: t.GOARCH, CGO_ENABLED: t.cgo ? "1" : "0", ...(t.GOOS === "darwin" ? macTarget : {}) })
  let name, file
  if (t.GOOS === "windows") {
    // brain-setup-cli-windows-x64.zip with brain-setup.exe, brain-setup-app-windows-x64.zip
    // with brain-setup-app.exe.
    const role = t.gui ? "app" : "cli"
    const arch = t.platform.replace(/^windows-/, "").replace(/-(cli|app)$/, "")
    const exe = path.join(out, `win-${role}-${arch}`, t.gui ? "brain-setup-app.exe" : "brain-setup.exe")
    build(exe)
    name = `brain-setup-${role}-windows-${arch}.zip`
    zipOne(exe, path.join(out, name))
    file = `brain-setup-${role}-${version}-windows-${arch}.zip`
  } else {
    name = `brain-setup-${t.platform}`
    build(path.join(out, name))
    checkMinOS(path.join(out, name))
    file = `brain-setup-${version}-${t.platform}`
  }
  files[t.platform] = { file, url: release + name }
}
const describe = (platform, name) => {
  const data = readFileSync(path.join(out, name))
  Object.assign(files[platform], { sha256: createHash("sha256").update(data).digest("hex"), size: data.length })
  console.log("built", name, files[platform].sha256)
}
for (const t of targets) if (t.GOOS === "windows") describe(t.platform, path.basename(new URL(files[t.platform].url).pathname))

// The app for a double click on macOS: "Brain Setup.app", zipped per processor. The program is
// signed inside the app, so its signature seals the app's Info.plist and icon; the update brings
// only the program, and brain-setup writes those files on the device byte for byte as here
// (signing_darwin.go). The program file of the release is the signed one out of the app.
for (const arch of ["arm64", "x64"]) {
  const raw = path.join(out, `brain-setup-darwin-${arch}`)
  const maker = path.join(out, "brain-setup-darwin-arm64")
  const bundle = path.join(out, `app-${arch}`, "Brain Setup.app")
  rmSync(path.dirname(bundle), { recursive: true, force: true })
  execFileSync(maker, ["makebundle", bundle, raw, "--version", version])
  execFileSync("codesign", codesignArgs(signing, bundle, ourLeaf), { stdio: ["ignore", "ignore", "inherit"] })
  copyFileSync(path.join(bundle, "Contents", "MacOS", "brain-setup"), raw)
  // As on a device: the app written around the release program by brain-setup itself.
  const probe = path.join(out, `probe-${arch}`, "Brain Setup.app")
  rmSync(path.dirname(probe), { recursive: true, force: true })
  execFileSync(maker, ["makebundle", probe, raw, "--version", version])
  if (signing.mode === "ours") {
    for (const target of [bundle, probe, raw]) {
      if (target !== raw) execFileSync("codesign", ["--verify", "--deep", "--strict", `-R=${signingRequirement(ourLeaf)}`, target])
      const dr = execFileSync("codesign", ["-d", "-r-", target], { stdio: ["ignore", "pipe", "pipe"] }).toString()
      if (!drOK(dr, ourLeaf)) throw new Error(`${target}: Signatur ohne unser Zertifikat: ${dr.trim()}`)
    }
  }
  rmSync(path.dirname(probe), { recursive: true, force: true })
  describe(`darwin-${arch}`, `brain-setup-darwin-${arch}`)
  const zip = path.join(out, `Brain-Setup-macOS-${arch}.zip`)
  rmSync(zip, { force: true })
  execFileSync("ditto", ["-c", "-k", "--keepParent", bundle, zip])
  console.log("built", path.basename(zip))
}

if (arg("--publish").length) {
  const ocPart = opencodePart(opencodeVersion)
  for (const channel of arg("--publish")) sign(channel, (manifest) => {
    if (zipChannels.includes(channel)) pluginZips(channel, manifest)
    manifest.setup = { version, files }
    manifest.opencode = ocPart
    delete manifest.desktop
  })
  // New installations follow stable: with only beta the scripts keep naming the tested version.
  if (arg("--publish").includes("stable")) stampInstall({ version, files })
}
