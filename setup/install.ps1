# Sets opencode up on Windows (asks for addresses and keys, installs CLI and desktop app).
# PowerShell 5.1 or newer, no administrator rights:
#   irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
# With arguments for "brain-setup install" (a local update server, the channel):
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1))) --source http://updates.example/brain --channel beta
# $env:BRAIN_SETUP_FROM names another place to load the program from (a local update server's files/ folder).
# The program comes zipped, because firewalls refuse .exe downloads.
$ErrorActionPreference = 'Stop'

$Version = '0.12.1'
$ShaX64 = '2e4a21d44d49012e2cb74fa943320d07eece52b299b7bb1638b5a376d832831d'
$ShaArm64 = 'ef212a59975097ea9a0ea096f631f1515b84445a9318a0d2996f93b5e2c0e74b'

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

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("brain-setup-" + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  $zip = Join-Path $tmp 'brain-setup.zip'
  Write-Host "lade brain-setup $Version ($platform) ..."
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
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
