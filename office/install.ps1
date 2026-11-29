# Sets up the Python environment of the office-files skill by hand (Windows x64), from the two
# packages of a release, without the plugin fetching anything:
#
#   powershell -ExecutionPolicy Bypass -File office-install.ps1 [-From <folder>]
#
# <folder> holds office-python-<v>-win_amd64.zip and office-libs-<v>-win_amd64.zip (default: the
# folder of this script). Result: %APPDATA%\opencode\python-env with python\ (a standalone
# Python), venv\ (the libraries) and versions.json. The plugin finds it there and fetches nothing
# that is already set up.
param([string]$From = $PSScriptRoot)
$ErrorActionPreference = "Stop"
$Platform = "win_amd64"
$EnvDir = if ($env:OPENCODE_PYTHON_ENV) { $env:OPENCODE_PYTHON_ENV }
          elseif ($env:XDG_CONFIG_HOME) { Join-Path $env:XDG_CONFIG_HOME "opencode\python-env" }
          else { Join-Path $env:APPDATA "opencode\python-env" }

function Newest([string]$Part) {
  $pattern = "^office-$Part-(.+)-$Platform\.zip$"
  Get-ChildItem -Path $From -Filter "office-$Part-*-$Platform.zip" -ErrorAction SilentlyContinue |
    Sort-Object { [version](($_.Name -replace $pattern, '$1') -replace '[^0-9.].*$', '') } | Select-Object -Last 1
}
function VersionOf($File, [string]$Part) { $File.Name -replace "^office-$Part-(.+)-$Platform\.zip$", '$1' }
function Run([string]$Program, [string[]]$Arguments) {
  & $Program @Arguments
  if ($LASTEXITCODE -ne 0) { throw "$Program endete mit $LASTEXITCODE" }
}

$PythonZip = Newest "python"; $LibsZip = Newest "libs"
if (-not $PythonZip -or -not $LibsZip) {
  throw "In $From fehlen office-python-<Version>-$Platform.zip und office-libs-<Version>-$Platform.zip."
}

$Sums = Join-Path $From "SHA256SUMS"
if (Test-Path $Sums) {
  foreach ($file in @($PythonZip, $LibsZip)) {
    $line = Get-Content $Sums | Where-Object { ($_ -split '\s+', 2)[1] -eq $file.Name } | Select-Object -First 1
    $want = if ($line) { ($line -split '\s+')[0] } else { "" }
    $have = (Get-FileHash -Algorithm SHA256 $file.FullName).Hash.ToLower()
    if ($want -ne $have) { throw "Prüfsumme stimmt nicht: $($file.Name)" }
  }
  Write-Host "Prüfsummen stimmen."
} else {
  Write-Host "Keine SHA256SUMS neben den Paketen: Prüfsummen nicht geprüft."
}

# bsdtar of Windows unpacks zip much faster than Expand-Archive; a tar from Git for Windows cannot.
$Tar = Join-Path $env:SystemRoot "System32\tar.exe"
function Unpack([string]$Zip, [string]$Target) {
  if (Test-Path $Target) { Remove-Item -Recurse -Force $Target }
  New-Item -ItemType Directory -Force $Target | Out-Null
  if (Test-Path $Tar) { Run $Tar @("-xf", $Zip, "-C", $Target) } else { Expand-Archive -Path $Zip -DestinationPath $Target -Force }
}

New-Item -ItemType Directory -Force $EnvDir | Out-Null
foreach ($old in @("venv", "versions.json")) {
  $path = Join-Path $EnvDir $old
  if (Test-Path $path) { Remove-Item -Recurse -Force $path }
}
Write-Host "Python $(VersionOf $PythonZip 'python') ..."
Unpack $PythonZip.FullName (Join-Path $EnvDir "python")
Write-Host "Bibliotheken $(VersionOf $LibsZip 'libs') ..."
$Wheels = Join-Path $EnvDir "libs.new"
Unpack $LibsZip.FullName $Wheels
Run (Join-Path $EnvDir "python\python.exe") @("-m", "venv", (Join-Path $EnvDir "venv"))
$Python = Join-Path $EnvDir "venv\Scripts\python.exe"
Run $Python @("-m", "pip", "install", "--quiet", "--disable-pip-version-check", "--no-index",
  "--find-links", (Join-Path $Wheels "wheels"), "-r", (Join-Path $Wheels "requirements.txt"))
Run $Python @("-c", "import markitdown, docx, openpyxl, xlsxwriter, pptx, pypdf, pdfplumber, reportlab, extract_msg, striprtf")
Remove-Item -Recurse -Force $Wheels
$versions = '{"python": "' + (VersionOf $PythonZip 'python') + '", "libs": "' + (VersionOf $LibsZip 'libs') + '"}'
[System.IO.File]::WriteAllText((Join-Path $EnvDir "versions.json"), $versions + "`n")
$status = Join-Path $EnvDir "status.json"
if (Test-Path $status) { Remove-Item -Force $status }
Write-Host "Fertig: $Python"
