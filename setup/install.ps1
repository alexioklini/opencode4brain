# Sets opencode up on Windows (asks for addresses and keys, installs CLI and desktop app).
# PowerShell 5.1 or newer, no administrator rights:
#   irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1 | iex
# With arguments for "brain-setup install" (a local update server, the channel):
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/alexioklini/opencode4brain/main/setup/install.ps1))) --source http://updates.example/brain --channel beta
# $env:BRAIN_SETUP_FROM names another place to load the program from (a local update server's files/ folder).
# The program comes zipped, because firewalls refuse .exe downloads.
$ErrorActionPreference = 'Stop'

$Version = '0.3.2'
$ShaX64 = 'e4b0976da61c2a77f488b2be32a967977fa0f0eb0fe95fb7f125c0d2c0a26d4d'
$ShaArm64 = '2bce9624389efdc5155218a198afd56b3be995994f139933eab07b9dc08c96f8'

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
