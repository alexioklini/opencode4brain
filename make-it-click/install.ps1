# Installs opencode-make-it-click from this folder (release zip or checkout) as a plugin folder
# under %USERPROFILE%\.config\opencode\plugins\. opencode loads a folder there on its own;
# `opencode plugin add` takes no local path. Skill and video environment are set up by the plugin
# when opencode starts.
param([string]$PluginDir = $PSScriptRoot)
$ErrorActionPreference = "Stop"
$Config = if ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode" } else { Join-Path $env:USERPROFILE ".config\opencode" }
$Target = Join-Path $Config "plugins\opencode-make-it-click"

if ((Resolve-Path $PluginDir).Path -ne $Target) {
  New-Item -ItemType Directory -Force -Path (Join-Path $Config "plugins") | Out-Null
  if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }
  New-Item -ItemType Directory -Path (Join-Path $Target "video") | Out-Null
  foreach ($item in "server.js", "package.json", "README.md", "skills", "install.sh", "install.ps1") {
    Copy-Item -Recurse -Force (Join-Path $PluginDir $item) $Target
  }
  Copy-Item -Force (Join-Path $PluginDir "video\packages.json") (Join-Path $Target "video")
  Write-Host "Plugin kopiert nach $Target"
}

$EnvDir = if ($env:OPENCODE_PYTHON_ENV) { $env:OPENCODE_PYTHON_ENV }
  elseif ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode\python-env" }
  else { Join-Path $env:APPDATA "opencode\python-env" }
if (-not (Test-Path (Join-Path $EnvDir "python\python.exe"))) {
  Write-Warning "Die Python-Umgebung von opencode4brain ($EnvDir) fehlt noch. Erklärvideos brauchen sie; sie kommt mit dem Plugin opencode4brain (ab 0.8.0)."
}

Write-Host ""
Write-Host "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)." -ForegroundColor Green
