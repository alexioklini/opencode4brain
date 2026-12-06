# Installs opencode-konnektoren from this folder (release zip or checkout) as a plugin folder under
# %USERPROFILE%\.config\opencode\plugins\. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path.
param([string]$PluginDir = $PSScriptRoot)
$ErrorActionPreference = "Stop"
$Config = if ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode" } else { Join-Path $env:USERPROFILE ".config\opencode" }
$Target = Join-Path $Config "plugins\opencode-konnektoren"

if ((Resolve-Path $PluginDir).Path -ne $Target) {
  New-Item -ItemType Directory -Force -Path (Join-Path $Config "plugins") | Out-Null
  if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }
  New-Item -ItemType Directory -Path $Target | Out-Null
  foreach ($item in "server.js", "tui.js", "gui-experimental.cjs", "package.json", "README.md", "install.sh", "install.ps1") {
    Copy-Item -Recurse -Force (Join-Path $PluginDir $item) $Target
  }
  Write-Host "Plugin kopiert nach $Target"
}

Write-Host ""
Write-Host "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)." -ForegroundColor Green
Write-Host "Danach im Chat: /skills und /konnektoren"
