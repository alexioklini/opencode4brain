# Sets opencode up on Windows (asks for addresses and keys, installs CLI and desktop app).
# PowerShell 5.1 or newer, no administrator rights:
#   irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
# With arguments for "brain-setup install" (a local update server, the channel):
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1))) --source http://updates.example/brain --channel beta
# $env:BRAIN_SETUP_FROM names another place to load the program from (a local update server's files/ folder).
# The program comes zipped, because firewalls refuse .exe downloads.
$ErrorActionPreference = 'Stop'

$Version = '0.37.1'
$ShaX64 = '70fc83a2a091637350bc9c2840410dee65fc947a6b199516670c61ee78fb56fe'
$ShaArm64 = 'aa83ef4343ca76a306445fe60eca63a449b498190e38dc175b9105fd3dbec2af'

if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') {
  $platform = 'windows-arm64'; $sum = $ShaArm64
} else {
  $platform = 'windows-x64'; $sum = $ShaX64
}
if ($env:BRAIN_SETUP_FROM) {
  $url = $env:BRAIN_SETUP_FROM.TrimEnd('/') + "/brain-setup-cli-$Version-$platform.zip"
} else {
  $url = "https://github.com/alexioklini/opencode4brain/releases/download/setup-v$Version/brain-setup-cli-$platform.zip"
}

# Unpacked and started below the user's own .brain-setup, not in %TEMP%: under AppLocker the
# Temp folder may not start programs, .brain-setup is the folder the bank's rules allow
# (docs/applocker-anleitung.md). Only cmdlets, no .NET calls: with AppLocker script rules
# PowerShell runs in Constrained Language Mode, where [IO.Path] and the like are refused.
$base = Join-Path $env:USERPROFILE '.brain-setup'
$tmp = Join-Path (Join-Path $base 'downloads') ('install-' + $PID + '-' + (Get-Random))
New-Item -ItemType Directory -Path $tmp -Force | Out-Null
try {
  $zip = Join-Path $tmp 'brain-setup.zip'
  Write-Host "lade brain-setup $Version ($platform) ..."
  if ($ExecutionContext.SessionState.LanguageMode -eq 'FullLanguage') {
    # older Windows PowerShell may not offer TLS 1.2 by itself; not allowed (nor needed) in CLM
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  }
  $ProgressPreference = 'SilentlyContinue'
  Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing
  if ((Get-FileHash -Algorithm SHA256 $zip).Hash.ToLower() -ne $sum) {
    throw 'Die geladene Datei stimmt nicht mit der Pruefsumme ueberein - abgebrochen.'
  }
  Expand-Archive -Path $zip -DestinationPath $tmp -Force
  $file = Join-Path $tmp 'brain-setup.exe'
  & $file install @args
  if ($LASTEXITCODE -ne 0) { Write-Host "brain-setup install endete mit $LASTEXITCODE" }
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
