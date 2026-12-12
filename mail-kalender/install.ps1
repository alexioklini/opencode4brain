# Installs opencode-mail-kalender from this folder (release zip or checkout) as a plugin folder under
# %USERPROFILE%\.config\opencode\plugins\. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path. Skill and program are put in place by the plugin at the next start.
param([string]$PluginDir = $PSScriptRoot)
$ErrorActionPreference = "Stop"
$Config = if ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode" } else { Join-Path $env:USERPROFILE ".config\opencode" }
$Target = Join-Path $Config "plugins\opencode-mail-kalender"

if ((Resolve-Path $PluginDir).Path -ne $Target) {
  New-Item -ItemType Directory -Force -Path (Join-Path $Config "plugins") | Out-Null
  if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }
  New-Item -ItemType Directory -Path $Target | Out-Null
  foreach ($item in "server.js", "programm.js", "packages.json", "package.json", "README.md", "skills", "install.sh", "install.ps1") {
    Copy-Item -Recurse -Force (Join-Path $PluginDir $item) $Target
  }
  Write-Host "Plugin kopiert nach $Target"
}

Write-Host "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)."
Write-Host ("Prüfen:  " + (Join-Path $Config "mail-kalender\bin\brain-mail.exe") + " pruefen")
