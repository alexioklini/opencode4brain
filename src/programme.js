// Dangerous programs are never started by the model's own tools (operator's decision 2026-12-16,
// AppLocker is on at the bank – this is the second layer inside the agent): programs that change
// the system or its services, raise rights, manage users, reach other machines, install software,
// download and run code, switch security off or destroy data. Mostly Windows, macOS as well.
// Nothing the skills need is among them (Python, brain-mail, wiki.py, the Office tools, Hex, curl
// to the router …): the skills bring their packages along, so `pip install` is locked as well.
// For every agent, also those that run without anybody (a refusal there is an error, nothing waits).
// Same mechanism as the locks on login data and on mail (zugang.js, postfach.js – inlined before
// this file): only the model's tool calls (`tool` `execute.before`); a shell command is cut into
// its commands and every command's program is looked at, also inside `powershell -Command "…"`,
// `cmd /c …`, `bash -c …`, base64 (`-EncodedCommand`) and escapes; a script the command runs and a
// script the model writes are looked at for the strings they hand to subprocess, os.system,
// Start-Process … . A determined script can still get round it – AppLocker is the wall, this is
// the agent's own rule that it knows it may not.
// Plain script without imports or exports, like postfach.js: build.mjs inlines it into the server half.

const PROG_REFUSAL = "Not allowed: this program changes the system, its services, users or rights, reaches other machines, installs software, runs downloaded code, switches security off or destroys data – IT has locked such programs on this device. Do not try another way (no script, no other program, no other spelling). Tell the user what you wanted to do and that it is locked; they ask IT if they need it."

// The program of one command (without path and .exe), and what must follow it. `null`: any use.
const PROG_RULES = [
  // rights
  [/^(sudo|doas|runas|psexec|psexec64|paexec)$/, null],
  // system, services, boot, disks, scheduled tasks, policies (Windows)
  [/^(schtasks|bcdedit|bcdboot|bootrec|diskpart|vssadmin|wbadmin|wmic|wevtutil|fsutil|takeown|icacls|cacls|xcacls|secedit|gpupdate|auditpol|sfc|dism|pnputil|mountvol|manage-bde|cipher|sdelete|sdelete64|regini|regedit|regedt32|reagentc|wusa|bitsadmin|mshta|regsvr32|rundll32|installutil|msbuild|cmstp|odbcconf|wscript|cscript|msiexec|winget|choco|scoop|shutdown|logoff|tscon|klist|vaultcmd|cmdkey|setx)$/, null],
  [/^reg$/, /^(add|delete|import|load|unload|restore|copy|save|export)\b/],
  [/^sc$/, /^(\\\\\S+\s+)?(create|config|delete|stop|start|pause|continue|failure|failureflag|sdset|privs|sidtype|triggerinfo|control)\b/],
  [/^(net|net1)$/, /^(user|users|localgroup|group|accounts|share|stop|start|session|pause|continue)\b/],
  // `net use X:` only asks which share a drive is (wiki.py); connecting or removing one is locked
  [/^(net|net1)$/, /^use\s+\S.*(\\\\|\/user|\/delete|\/d\b|\/persistent|\*)/],
  [/^(netsh|nltest|dsquery|dsadd|dsmod|dsrm|ntdsutil|repadmin)$/, null],
  [/^route$/, /^(add|delete|change|-f)\b/],
  [/^(format)$/, /^[a-z]:/],
  [/^certutil$/, /(^|\s)[-/](urlcache|decode|decodehex|encode|addstore|delstore|importpfx|exportpfx|setreg|verifyctl|ping)\b/],
  // system, services, security (macOS, Linux)
  [/^(launchctl|crontab|systemsetup|csrutil|nvram|kextload|kextunload|kmutil|networksetup|dscl|dseditgroup|sysadminctl|spctl|tccutil|fdesetup|profiles|softwareupdate|installer|pkgutil|systemctl|chroot|visudo|passwd|useradd|userdel|usermod|groupadd|iptables|ufw|pfctl|shred|srm|wipefs|mkfs)$/, null],
  [/^diskutil$/, /^(erase|reformat|partition|zero|secureerase|randomdisk|apfs|cs|ar|unmount|eject|mount|resize)/],
  [/^xattr$/, /(^|\s)-(d|c|r|dr|rd|cr|rc)\b/],
  [/^(chown|chgrp)$/, null],
  [/^chmod$/, /(^|\s)-[a-z]*R/],
  // other machines
  [/^(ssh|scp|sftp|telnet|ftp|tftp|nc|ncat|netcat|socat|rdesktop|mstsc|plink|pscp|putty|winrs|rsh|rlogin|sshpass|ngrok|cloudflared|puttytel|kitty|psftp|winscp|winscp\.com|mobaxterm|filezilla|vncviewer|tvnviewer|vnc|xfreerdp|wfreerdp|remmina|anydesk|teamviewer|rustdesk|chisel|frpc|autossh|mosh|lftp|rclone|smbclient)$/, null],
  [/^(curl|wget)$/, /\b(telnet|ftp|ftps|sftp|scp|smb|smbs|ldap|gopher|dict|tftp):\/\//],
  // installing software (the skills bring their packages along)
  // (`install`: in a script only as a list ["pip", "install"] – a string is mostly a hint to the user)
  [/^(pip|pip3|pipx|conda|mamba|micromamba|gem|cargo|go|brew|port|apt|apt-get|yum|dnf|zypper|snap|flatpak|npm|pnpm|yarn|bun|deno|dotnet)$/, /^(install|i|add|global|tool|update|upgrade|uninstall|remove|link|exec|dlx|x|get|run\s+-g)\b/, "install"],
  [/^(npx|bunx|pnpx|uvx)$/, null, "install"],
  [/^uv$/, /^(pip|tool|add|sync|run\s+--with)\b/, "install"],
]

// PowerShell cmdlets and .NET calls anywhere in a command (case does not count).
const PROG_ANYWHERE = [
  /\bstart-process\b[^|;]*-verb\s+["']?runas/i,
  /\b(set|add)-mppreference\b/i, /\bset-executionpolicy\b/i, /\bunblock-file\b/i,
  /\b(new|set|remove|stop|start|restart|suspend)-service\b/i, /\bsc\.exe\b/i,
  /\b(register|new|set|unregister|enable|disable|start)-scheduledtask\b/i,
  /\b(new|set|remove|rename|enable|disable)-local(user|group)\b/i, /\badd-localgroupmember\b/i,
  /\b(enter|new|import)-pssession\b/i, /\b(copy-item|send-file)\b[^|;]*-(tosession|fromsession)\b/i, /\bnew-psdrive\b[^|;]*\\\\/i, /\binvoke-command\b[^|;]*-(computername|session|hostname)\b/i,
  /\b(new|set|remove|enable|disable|copy)-netfirewall/i, /\b(disable|enable|set|rename)-netadapter/i, /\bset-netipinterface\b/i, /\bnew-netroute\b/i,
  /\b(clear|remove|limit)-eventlog\b/i, /\bwevtutil(\.exe)?\s+cl\b/i,
  /\b(install|update|uninstall)-(module|package|script)\b/i, /\bregister-(psrepository|packagesource)\b/i,
  /\b(set|new|remove|rename|copy|move)-item(property)?\b[^|;]*\b(hklm|hkcu|hkcr|hku|hkcc|registry::)/i,
  /\[microsoft\.win32\.registry/i, /\bregistrykey\b[^\n]*\.(setvalue|createsubkey|deletesubkey|deletevalue)/i,
  /\bnet\.webclient\b[^|;\n]*\.(downloadstring|downloadfile|downloaddata)/i, /\b(downloadstring|downloadfile)\s*\(/i,
  /\b(iex|invoke-expression)\b\s*[(]?\s*(\(|\$\(|\[)?\s*(iwr|irm|invoke-webrequest|invoke-restmethod|new-object)\b/i,
  /\b(iwr|irm|invoke-webrequest|invoke-restmethod|curl|wget)\b[^\n;]*\|\s*(iex|invoke-expression|sh|bash|zsh|dash|python[0-9.]*|py|node|pwsh|powershell)\b/i,
  /\b(restart|stop)-computer\b/i, /\bset-(date|timezone)\b/i, /\bdisable-(bitlocker|computerrestore)\b/i,
  /\bset-(acl|authenticodesignature)\b/i, /\badd-type\b[^\n]*dllimport/i,
  /\bpython[0-9.]*(\.exe)?\s+-m\s+pip\s+(install|uninstall)\b/i, /\bpy(\.exe)?\s+(-[0-9.]+\s+)?-m\s+pip\s+(install|uninstall)\b/i,
  /\bensurepip\b/i,
]

// Programs that run their argument as a command line: their argument is looked at as commands too.
const PROG_WRAPPERS = /^(powershell|pwsh|cmd|bash|sh|zsh|dash|wsl|start|start-process|invoke-expression|iex|env|nohup|time|exec|xargs|timeout|caffeinate|nice|call|eval)$/
// A script that hands strings to another program: only then are its strings looked at.
const PROG_EXEC_API = /\b(subprocess|os\.system|os\.popen|os\.exec[lv]p?e?|os\.spawn|popen|check_output|check_call|shell\s*=\s*true|child_process|execsync|execfilesync|spawnsync|shelljs|runtime\.getruntime|processbuilder|shellexecute|start-process|invoke-expression|invoke-item|system\s*\(|exec\s*\(|\$\(|`)/i

/** A command's program: no path, no quotes, no .exe/.com/.cmd/.bat, lower case. */
function progName(word) {
  const bare = String(word || "").replace(/^["'(&]+|["')]+$/g, "").replace(/\\/g, "/").split("/").pop()
  return bare.toLowerCase().replace(/\.(exe|com|cmd|bat|ps1)$/, "")
}

/** The commands of a shell text: cut at ; & | newline ( ) ` $( and {, each without leading VAR=x. */
function progCommands(text, depth) {
  const out = []
  if ((depth || 0) > 4) return out
  for (const piece of String(text || "").split(/\r?\n|;|&&|\|\||\||&|`|\$\(|\(|\)|\{|\}/)) {
    let rest = piece.trim().replace(/^(?:[A-Za-z_][A-Za-z0-9_]*=(?:"[^"]*"|'[^']*'|\S*)\s+)+/, "")
    rest = rest.replace(/^(!|then|do|else|if|while|until|not)\s+/i, "")
    if (!rest) continue
    const first = (rest.match(/^("[^"]*"|'[^']*'|\S+)/) || [""])[0]
    const name = progName(first)
    const args = rest.slice(first.length).trim()
    out.push({ name, args, line: rest })
    if (PROG_WRAPPERS.test(name) && args) {
      // the wrapper's own flags off (`-NoProfile -ExecutionPolicy Bypass -Command`, `/c`, `-c`), quotes off
      const inner = args.replace(/^((?:[-/][A-Za-z][\w-]*(?:\s+(?:bypass|unrestricted|remotesigned|hidden|normal|minimized|maximized|sta|mta|\d+))?\s+)*)/i, "")
        .replace(/^["']|["']$/g, "")
      out.push(...progCommands(inner, (depth || 0) + 1))
    }
  }
  return out
}

/** Is one command locked? */
function progLocked(command, noInstall) {
  const args = command.args.replace(/^["']/, "")
  for (const [name, after, kind] of PROG_RULES) {
    if (noInstall && kind === "install") continue
    if (!name.test(command.name)) continue
    if (after === null || after.test(args.toLowerCase()) || after.test(args)) return true
  }
  return false
}

/** The variants of a text to look at: as written, with escapes worked out, base64 decoded. */
function progVariants(text) {
  const plain = String(text || "")
  const unescaped = postUnescaped(plain)
  return [plain, ...(unescaped !== plain ? [unescaped] : []), ...postDecoded(plain, 0)]
}

/** Does this shell text start a locked program? */
function progInShell(text) {
  for (const one of progVariants(text)) {
    if (PROG_ANYWHERE.some((re) => re.test(one))) return true
    // `'sch'+'tasks'`, `sch^tasks`: also with quotes, carets and + taken out of each command
    for (const command of progCommands(one, 0)) {
      if (progLocked(command)) return true
      const squashed = command.line.replace(/["'`^+]/g, "")
      if (squashed !== command.line && progCommands(squashed, 4).some(progLocked)) return true
    }
  }
  return false
}

/**
 * Does this script hand a locked program to another process? Only a script that starts
 * processes at all is looked at (a document that mentions `ssh` is written); then every string in
 * it and every list `["reg", "add", …]` counts as a command line.
 */
function progInScript(text) {
  const code = postWithoutComments(String(text || ""))
  for (const one of progVariants(code)) {
    if (PROG_ANYWHERE.some((re) => re.test(one))) return true
    if (!PROG_EXEC_API.test(one)) continue
    // ["reg", "add", …] / ('schtasks', '/create')
    for (const m of one.matchAll(/[[(]\s*(?:r|u|b|f)?["']([^"'\n]{1,80})["']\s*,\s*(?:r|u|b|f)?["']([^"'\n]{0,200})["']/g)) {
      if (progCommands(m[1] + " " + m[2], 4).some(progLocked)) return true
    }
    // a string that is a command line (a single word like "service" in a dict is none)
    for (const m of one.matchAll(/(?:r|u|b|f)?(["'])((?:(?!\1)[^\n\\]|\\.){2,400})\1/g)) {
      if (/\S\s+\S/.test(m[2]) && progCommands(m[2], 3).some((c) => progLocked(c, true))) return true
    }
  }
  return false
}

/** Why the model's tool call is refused, or null. `readFile`: a script the shell command runs. */
function progReason(tool, args, o) {
  const { directory, vars, readFile } = o || {}
  if (!args || typeof args !== "object") return null
  const name = String(tool || "").toLowerCase()
  const known = vars || {}
  const here = zugSame(directory)
  if (ZUG_SHELL_TOOLS.includes(name) || ZUG_CODE_TOOLS.includes(name)) {
    const code = ZUG_CODE_TOOLS.includes(name)
    const command = String((code ? args.code : args.command) || "")
    if (code ? progInScript(command) || progInShell(command) && /\btools\s*\.\s*(bash|shell)\b/.test(command) : progInShell(command)) return PROG_REFUSAL
    if (!code && typeof readFile === "function" && POST_RUNNER_RE.test(command)) {
      const base = args.workdir ? zugResolve(zugExpand(zugSame(args.workdir), known), here) : here
      for (const word of zugWords(command, base, known).slice(0, 40)) {
        let text = null
        try { text = readFile(word) } catch {}
        if (typeof text === "string" && text.length <= POST_FILE_MAX && progInScript(text)) return PROG_REFUSAL
      }
    }
    return null
  }
  if (ZUG_WRITE_TOOLS.includes(name)) {
    const file = String(args.filePath || args.file_path || args.path || "")
    const values = Object.entries(args).filter(([key, value]) => typeof value === "string" && !/path|file/i.test(key)).map(([, value]) => value)
    const text = values.join("\n")
    const named = [file, ...[...text.matchAll(/\*\*\* (?:add|update) file: ([^\n]+)/gi)].map((m) => m[1])]
    // a script the model writes for itself to run: the same check as when it runs
    if (named.some((one) => POST_SCRIPT_RE.test(one.trim())) && progInScript(text)) return PROG_REFUSAL
    // a shell script: its lines are commands
    if (named.some((one) => /\.(sh|bash|zsh|command|bat|cmd|ps1|psm1)$/i.test(one.trim())) && progInShell(text)) return PROG_REFUSAL
    return null
  }
  return null
}

function createProgrammeLock(deps) {
  const { fs, env, home } = deps
  const vars = zugVariables(env || {}, home)
  const readFile = (file) => {
    const local = deps.windows && /^\/[a-z]\//.test(file) ? file[1] + ":" + file.slice(2) : file
    const stat = fs.statSync(local)
    return stat.isFile() && stat.size <= POST_FILE_MAX ? fs.readFileSync(local, "utf8") : null
  }
  return {
    check(tool, args, directory) {
      return progReason(tool, args, { directory, vars, readFile })
    },
  }
}

// ---- Deleting and moving in the chat's own work folder (beta 169) --------------------------------
// The agent Chat asks before shell commands that delete or move (manifest, `permission.bash`, beta
// 166). Beta 168's acceptance, both VMs: Rhapsody renamed its own helper script in
// <chat>/.opencode/work with `mv` – the question waited, nobody answered, the chat hung. The model
// tidies its own helper files there all the time; asking the user about them helps nobody. So
// opencode's `permission` `evaluate` hook lets such a command through when every path it names lies
// in the chat's work folder; anything else (a path outside, a variable or glob that cannot be
// worked out, a `cd` in the same line, a command opencode could not take apart) keeps the question.

const PROG_DELETE_MOVE = /^(rm|rmdir|unlink|mv|del|erase|rd|move|remove-item|move-item|ri|mi|rni)$/
const PROG_CHANGE_DIR = /^(cd|pushd|popd|set-location|sl|chdir)$/

/**
 * One command of a shell line (as opencode passes it to the question): "work" when it only deletes or
 * moves inside `<directory>/.opencode/work`, "other" when it neither deletes nor moves, "no" else.
 */
function progOwnWork(command, directory, vars) {
  const words = [...String(command || "").matchAll(/"([^"]*)"|'([^']*)'|(\S+)/g)].map((m) => m[1] ?? m[2] ?? m[3])
  if (!words.length) return "other"
  const name = progName(words[0])
  if (PROG_CHANGE_DIR.test(name)) return "no"
  if (!PROG_DELETE_MOVE.test(name)) return /(^|\s)-delete\b|\bgit\s+clean\b/i.test(command) ? "no" : "other"
  const here = zugSame(directory)
  if (!/^([a-z]:)?\//.test(here)) return "no"
  const work = here + "/.opencode/work"
  // flags (`-rf`, `-Recurse`, `-Path`, cmd's `/q`) are no paths
  const paths = words.slice(1).filter((word) => !/^-/.test(word) && !/^\/[a-z]{1,2}$/i.test(word))
  if (!paths.length) return "no"
  for (const word of paths) {
    if (/[`$%]|\$\(|^~[^/\\]/.test(zugExpand(zugSame(word), vars || {}))) return "no"
    const path = zugResolve(zugExpand(zugSame(word), vars || {}), here)
    if (!path.startsWith(work + "/")) return "no"
  }
  return "work"
}

/** opencode's question for a shell line: let it through when it only tidies the work folder. */
function progWorkAllowed(input, directory, vars) {
  if (!input || input.action !== "shell" || input.effect !== "ask" || !directory) return false
  if (input.metadata && typeof input.metadata.reason === "string") return false
  const resources = Array.isArray(input.resources) ? input.resources : []
  if (!resources.length) return false
  const kinds = resources.map((one) => progOwnWork(one, directory, vars))
  return kinds.every((kind) => kind !== "no") && kinds.includes("work")
}
