# Installs opencode-ansichten from this folder (release zip or checkout) as a plugin folder under
# %USERPROFILE%\.config\opencode\plugins\. opencode loads a folder there on its own; `opencode plugin add`
# takes no local path. The skill brain-ansichten is copied by the plugin at the next start.
param([string]$PluginDir = $PSScriptRoot)
$ErrorActionPreference = "Stop"
$Config = if ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode" } else { Join-Path $env:USERPROFILE ".config\opencode" }
$Target = Join-Path $Config "plugins\opencode-ansichten"

if ((Resolve-Path $PluginDir).Path -ne $Target) {
  New-Item -ItemType Directory -Force -Path (Join-Path $Config "plugins") | Out-Null
  if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }
  New-Item -ItemType Directory -Path $Target | Out-Null
  foreach ($item in "server.js", "package.json", "README.md", "skills", "install.sh", "install.ps1") {
    Copy-Item -Recurse -Force (Join-Path $PluginDir $item) $Target
  }
  Write-Host "Plugin kopiert nach $Target"
}

$Python = $null
$Candidates = @()
if ($env:APPDATA) {
  $Shared = Join-Path $env:APPDATA "opencode\python-env\venv\Scripts\python.exe"
  if (Test-Path $Shared) { $Candidates += ,@($Shared) }
}
$Candidates += ,@("python")
$Candidates += ,@("py", "-3")
$Candidates += ,@("python3")
foreach ($candidate in $Candidates) {
  if (Get-Command $candidate[0] -ErrorAction SilentlyContinue) {
    $rest = @($candidate | Select-Object -Skip 1) + @("-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)")
    & $candidate[0] @rest 2>$null
    if ($LASTEXITCODE -eq 0) { $Python = $candidate -join " "; break }
  }
}
if ($Python) { Write-Host "Python: $Python" }
else { Write-Warning "Python 3.10+ fehlt. Danach opencode neu starten; den Skill richtet das Plugin selbst ein." }

Write-Host ""
Write-Host "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden)." -ForegroundColor Green
$Shown = if ($Python) { $Python } else { "python" }
Write-Host "Prüfen:  $Shown $Config\skills\brain-ansichten\scripts\ansichten.py schema"
