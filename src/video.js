// Explainer videos: the environment the make-it-click skill renders and voices with, and the skill.
//
// No tool is registered. Beside the office environment (office.js) the plugin sets up
// python-env/video: venv/ with Manim, Piper and ffmpeg, built from the office Python, and voice/
// with the German voice. Both parts carry their own version (video/packages.json, inlined by
// build.mjs as VIDEO_PACKAGES); only a part that is older than named, or whose Python changed, is
// fetched again. It runs in the background after the office setup, never in parallel with it.

// The skill and the modules the environment must import.
const VIDEO_SKILL = "make-it-click"
const VIDEO_MODULES = "manim, cairo, av, piper_tts, onnxruntime, imageio_ffmpeg, srt"

function videoDir(envDir) {
  return path.join(envDir, "video")
}

function videoNeeded(envDir, packages = VIDEO_PACKAGES, platform = process.platform) {
  const dir = videoDir(envDir)
  const installed = officeReadJSON(path.join(dir, "versions.json"))
  const python = officeReadJSON(path.join(envDir, "versions.json")).python
  const libs = !python || !fs.existsSync(officeVenvPython(path.join(dir, "venv"), platform)) || installed.python !== python
    || officeCompare(installed.libs, packages.libs.version) < 0
  const voice = !fs.existsSync(path.join(dir, "voice", packages.voice.model + ".onnx")) || officeCompare(installed.voice, packages.voice.version) < 0
  return { libs, voice, python, installed }
}

/** Copies the skill and writes this machine's paths into it; a copy from a newer plugin stays. */
function videoInstallSkill({ root, config = officeConfigDir(), envDir = officeEnvDir(), platform = process.platform, version = OFFICE_PLUGIN_VERSION, packages = VIDEO_PACKAGES } = {}) {
  const source = path.join(root, "skills", VIDEO_SKILL)
  if (!fs.existsSync(path.join(source, "SKILL.md"))) return { changed: false, missing: true }
  const target = path.join(config, "skills", VIDEO_SKILL)
  const marker = path.join(target, ".opencode4brain-version")
  let installed = []
  try { installed = fs.readFileSync(marker, "utf8").split("\n") } catch {}
  if (fs.existsSync(path.join(target, "SKILL.md")) && installed[1] === envDir && officeCompare(installed[0], version) >= 0) {
    return { changed: false, version: installed[0] }
  }
  fs.mkdirSync(target, { recursive: true })
  fs.cpSync(source, target, { recursive: true, force: true })
  const quote = (file) => (/\s/.test(file) ? `"${file}"` : file)
  const dir = videoDir(envDir)
  const fill = (text) => text
    .replaceAll("__PYTHON__", quote(officeVenvPython(path.join(dir, "venv"), platform)))
    .replaceAll("__SCRIPTS__", quote(path.join(target, "scripts")))
    .replaceAll("__VOICE__", quote(path.join(dir, "voice", packages.voice.model + ".onnx")))
    .replaceAll("__STATUS__", path.join(dir, "status.json"))
    .replaceAll("__SHELL__", platform === "win32"
      ? "The shell is PowerShell: join commands with `;`, not `&&`. A quoted path is called with `&` before it (`& \"…python.exe\" …`)."
      : "The shell is zsh or bash.")
  for (const file of ["SKILL.md", path.join("references", "explainer-videos.md")]) {
    const full = path.join(target, file)
    if (fs.existsSync(full)) fs.writeFileSync(full, fill(fs.readFileSync(full, "utf8")))
  }
  fs.writeFileSync(marker, version + "\n" + envDir + "\n")
  return { changed: true, version }
}

const VIDEO_RUNNING = (globalThis.__opencode4brainVideoSetup ??= new Map())

/** Like officeEnsure: sets up what is missing or older; resolves with the state, never throws. */
function videoEnsure(options = {}) {
  const envDir = options.envDir || officeEnvDir()
  const running = VIDEO_RUNNING.get(envDir)
  if (running) return running
  const work = videoEnsureOnce({ ...options, envDir }).finally(() => VIDEO_RUNNING.delete(envDir))
  VIDEO_RUNNING.set(envDir, work)
  return work
}

async function videoEnsureOnce({ packages = VIDEO_PACKAGES, envDir = officeEnvDir(), platform = process.platform, arch = process.arch,
  source = "", fetchImpl = fetch, env = process.env } = {}) {
  const key = officePlatform(platform, arch)
  if (!key || !packages.libs.files || !packages.libs.files[key] || !packages.voice.files || !packages.voice.files.all) return { state: "unsupported" }
  const dir = videoDir(envDir)
  let need = videoNeeded(envDir, packages, platform)
  if (!need.libs && !need.voice) return { state: "ready", changed: false, versions: need.installed }
  const statusFile = path.join(dir, "status.json")
  if (!need.python || !fs.existsSync(officeBasePython(envDir, platform))) {
    // The office Python comes first; the next start of opencode tries again.
    return { state: "waiting" }
  }
  let unlock = null
  try {
    fs.mkdirSync(dir, { recursive: true })
    unlock = officeLock(dir)
    if (!unlock) return { state: "busy" }
    need = videoNeeded(envDir, packages, platform)
    if (!need.libs && !need.voice) return { state: "ready", changed: false, versions: need.installed }
    const started = new Date().toISOString()
    const step = (text) => officeWriteJSON(statusFile, { state: "installing", step: text, started })
    const versions = { python: need.installed.python, libs: need.installed.libs, voice: need.installed.voice }
    const obtain = (part, entry, version) => officeObtain(part, entry, version, { source, envDir: dir, fetchImpl, env, tag: `video-${part}-v${version}` })
    const save = () => officeWriteJSON(path.join(dir, "versions.json"), versions)

    if (need.voice) {
      step("Stimme wird geholt")
      const zip = await obtain("voice", packages.voice.files.all, packages.voice.version)
      step("Stimme wird entpackt")
      const fresh = path.join(dir, `voice.new.${process.pid}`)
      await officeUnpack(zip, fresh, platform)
      if (!fs.existsSync(path.join(fresh, packages.voice.model + ".onnx"))) throw new Error("Die Stimme fehlt im Paket")
      fs.rmSync(path.join(dir, "voice"), OFFICE_REMOVE)
      await officeRename(fresh, path.join(dir, "voice"))
      versions.voice = packages.voice.version
      save()
    }
    if (need.libs) {
      step("Video-Bibliotheken werden geholt")
      const zip = await obtain("libs", packages.libs.files[key], packages.libs.version)
      step("Video-Bibliotheken werden installiert")
      officeTidy(dir)
      const mark = `${process.pid}.${Date.now().toString(36)}`
      const wheels = path.join(dir, "libs.new." + mark)
      const fresh = path.join(dir, "venv.new." + mark)
      const venv = path.join(dir, "venv")
      const old = path.join(dir, "venv.old." + mark)
      const imports = ["-c", "import " + VIDEO_MODULES]
      await officeUnpack(zip, wheels, platform)
      await officeRun(officeBasePython(envDir, platform), ["-m", "venv", fresh])
      await officeRun(officeVenvPython(fresh, platform), ["-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--no-index",
        "--find-links", path.join(wheels, "wheels"), "-r", path.join(wheels, "requirements.txt")])
      await officeRun(officeVenvPython(fresh, platform), imports, { timeoutMs: 180000 })
      step("Video-Bibliotheken werden eingesetzt")
      const had = fs.existsSync(venv)
      if (had) await officeRename(venv, old)
      try {
        await officeRename(fresh, venv)
        await officeRun(officeVenvPython(venv, platform), imports, { timeoutMs: 180000 })
      } catch (error) {
        try {
          fs.rmSync(venv, OFFICE_REMOVE)
          if (had) fs.renameSync(old, venv)
        } catch {}
        throw error
      }
      versions.libs = packages.libs.version
      versions.python = need.python
      save()
      for (const folder of [wheels, old]) {
        try { fs.rmSync(folder, OFFICE_REMOVE) } catch {}
      }
    }
    officeWriteJSON(statusFile, { state: "ready", ...versions, at: new Date().toISOString() })
    try { fs.rmSync(path.join(dir, "downloads"), OFFICE_REMOVE) } catch {}
    return { state: "ready", changed: true, versions }
  } catch (error) {
    const message = String((error && error.message) || error)
    try {
      officeWriteJSON(statusFile, { state: "failed", error: message, at: new Date().toISOString(),
        hint: "Beim nächsten Start von opencode wird es erneut versucht." })
    } catch {}
    return { state: "failed", error: message }
  } finally {
    if (unlock) unlock()
  }
}

/**
 * Called once when the plugin loads, with the office setup's promise: the skill is copied at once,
 * the environment is set up after the office one. Plugin option `video: false` (or
 * OPENCODE4BRAIN_VIDEO=off) switches both off; `video: { "source": "<folder or URL>" }` (or
 * OPENCODE4BRAIN_VIDEO_SOURCE) names where the packages lie instead of GitHub.
 */
function videoStart(option, officeDone, env = process.env) {
  if (option === false || /^(off|0|false)$/i.test(env.OPENCODE4BRAIN_VIDEO || "")) return null
  if (!officePlatform()) return null
  const root = path.dirname(fileURLToPath(import.meta.url))
  const envDir = officeEnvDir(env)
  try {
    videoInstallSkill({ root, config: officeConfigDir(env), envDir })
  } catch {}
  const source = (option && typeof option === "object" && typeof option.source === "string" && option.source) || env.OPENCODE4BRAIN_VIDEO_SOURCE || ""
  return Promise.resolve(officeDone).catch(() => null).then(() => videoEnsure({ envDir, source, env })).catch(() => null)
}

export const video = { needed: videoNeeded, installSkill: videoInstallSkill, ensure: videoEnsure, packages: VIDEO_PACKAGES }
