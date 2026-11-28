# Installs opencode-wiki from this folder (release zip or checkout):
# markitdown through uv, then the plugin folder under %USERPROFILE%\.config\opencode\plugins\.
# opencode loads a folder there on its own; `opencode plugin add` takes no local path.
param([string]$PluginDir = $PSScriptRoot)
$ErrorActionPreference = "Stop"
$Config = if ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode" } else { Join-Path $env:USERPROFILE ".config\opencode" }
$Target = Join-Path $Config "plugins\opencode-wiki"

if (Get-Command uv -ErrorAction SilentlyContinue) {
  try { uv tool install "markitdown[all]" --with "lxml<6" | Out-Null }
  catch { Write-Warning "markitdown konnte nicht installiert werden; PDF/Office-Import fehlt bis dahin." }
} else {
  Write-Warning "uv fehlt: https://docs.astral.sh/uv/getting-started/installation/ (nötig für PDF/Office-Import)"
}

if ((Resolve-Path $PluginDir).Path -ne $Target) {
  New-Item -ItemType Directory -Force -Path (Join-Path $Config "plugins") | Out-Null
  if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }
  New-Item -ItemType Directory -Path $Target | Out-Null
  foreach ($item in "server.js", "gui-experimental.cjs", "package.json", "README.md", "skills", "commands", "install.sh", "install.ps1") {
    Copy-Item -Recurse -Force (Join-Path $PluginDir $item) $Target
  }
  Write-Host "Plugin kopiert nach $Target"
}

$Python = $null
foreach ($candidate in @(@("python"), @("py", "-3"), @("python3"))) {
  if (Get-Command $candidate[0] -ErrorAction SilentlyContinue) {
    $rest = @($candidate | Select-Object -Skip 1) + @("-c", "import sys; raise SystemExit(0 if sys.version_info >= (3, 10) else 1)")
    & $candidate[0] @rest 2>$null
    if ($LASTEXITCODE -eq 0) { $Python = $candidate -join " "; break }
  }
}
if ($Python) { Write-Host "Python: $Python" }
else { Write-Warning "Python 3.10+ fehlt. Danach opencode neu starten; Skill und /wiki richtet das Plugin selbst ein." }

Write-Host ""
Write-Host "Fertig. opencode neu starten (CLI: opencode service restart; Desktop: Fenster neu laden), dann '+ -> Wiki'." -ForegroundColor Green
$Shown = if ($Python) { $Python } else { "python" }
Write-Host "Persönliches Wiki anlegen:  $Shown $Config\skills\llm-wiki\scripts\wiki.py init --global"
