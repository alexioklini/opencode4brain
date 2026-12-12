# Load data for the brain-mail measurement in Outlook (classic), through its object model (COM).
# Works ONLY in the separate Outlook profile »Brain-Last« whose default store is a local data file
# (.pst, no account): nothing is synced to any server, and the acceptance profile »Brain-Abnahme«
# with its counts stays untouched. The script refuses any other profile or store.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File outlook-last.ps1 -Aktion pruefen|mails|termine|zaehlen|leeren -Daten <folder with last-*.tsv> [-Von N] [-Bis M]
#
# mails: creates the mails of last-mails.tsv lines Von..Bis (1-based) in the folder »Brain-Last«
# of the default store as received mails (sender, received time and read flag as MAPI properties
# before the first save, as outlook.ps1 does). A broken run: the folder count says where it stopped,
# start again with -Von <count+1>. termine: the appointments and series of last-termine.tsv in the default
# calendar (no attendees, no reminder). leeren: removes all of it for good (a clean restart). Output: JSON lines (progress, then the result).
param(
  [Parameter(Mandatory = $true)][ValidateSet('pruefen', 'mails', 'termine', 'zaehlen', 'leeren')][string]$Aktion,
  [string]$Daten = 'C:\Users\Public\abn-last',
  [int]$Von = 1,
  [int]$Bis = 0
)
$ErrorActionPreference = 'Stop'
try { [Console]::OutputEncoding = [Text.Encoding]::UTF8 } catch {}
function Say($obj) { [Console]::Out.WriteLine(($obj | ConvertTo-Json -Compress -Depth 4)) }

$PROFILE_NAME = 'Brain-Last'
$FOLDER = 'Brain-Last'
$MARK = 'ABN-MK'
$PR = 'http://schemas.microsoft.com/mapi/proptag/'
$inv = [Globalization.CultureInfo]::InvariantCulture

try {
  $ol = New-Object -ComObject Outlook.Application
  $ns = $ol.GetNamespace('MAPI')
} catch { Say @{ ok = $false; fehler = 'Outlook nicht erreichbar: ' + $_.Exception.Message }; exit 1 }

# the guard: only the profile Brain-Last with a .pst as default store
$store = $ns.DefaultStore
$info = @{ profil = $ns.CurrentProfileName; store = $store.DisplayName; pst = ([string]$store.FilePath).ToLower().EndsWith('.pst');
  konten = $ns.Accounts.Count; exchange = $store.ExchangeStoreType }
if ($info.profil -ne $PROFILE_NAME -or -not $info.pst -or $info.konten -ne 0) {
  Say (@{ ok = $false; fehler = 'nicht das Profil Brain-Last mit Outlook-Datendatei (abgebrochen)' } + $info); exit 1
}
$inbox = $ns.GetDefaultFolder(6)
$root = $inbox.Parent
$calendar = $ns.GetDefaultFolder(9)
$f = $null
foreach ($x in $root.Folders) { if ($x.Name -eq $FOLDER) { $f = $x } }

function Unesc([string]$s) { return $s.Replace('\n', "`n").Replace('\\', '\') }
function At([string]$s) { return [datetime]::ParseExact($s, 'yyyy-MM-ddTHH:mm:ss', $inv) }

function Count-All {
  $mails = 0; $unread = 0
  if ($f) { $mails = $f.Items.Count; $unread = $f.UnReadItemCount }
  $series = 0
  try { $series = @($calendar.Items.Restrict('[IsRecurring] = True')).Count } catch {}
  return @{ ordner = [bool]$f; mails = $mails; ungelesen = $unread; termine = $calendar.Items.Count; serien = $series;
    pst_mb = [int]((Get-Item ([string]$store.FilePath)).Length / 1MB) }
}

if ($Aktion -eq 'pruefen' -or $Aktion -eq 'zaehlen') { Say ((Count-All) + $info + @{ ok = $true; aktion = $Aktion }); exit 0 }

$t0 = Get-Date
# leeren: the folder Brain-Last and every appointment of the calendar, for good (only in this profile)
if ($Aktion -eq 'leeren') {
  $deleted = $ns.GetDefaultFolder(3)
  if ($f) { $f.Delete(); foreach ($x in $deleted.Folders) { if ($x.Name -eq $FOLDER) { $x.Delete() } } ; $f = $null }
  $items = $calendar.Items
  for ($i = $items.Count; $i -ge 1; $i--) { $items.Item($i).Delete() }
  for ($i = $deleted.Items.Count; $i -ge 1; $i--) { $deleted.Items.Item($i).Delete() }
  Say ((Count-All) + @{ ok = $true; aktion = $Aktion; s = [int]((Get-Date) - $t0).TotalSeconds }); exit 0
}
if ($Aktion -eq 'mails') {
  if (-not $f) { $f = $root.Folders.Add($FOLDER, 6) }
  $lines = [IO.File]::ReadAllLines((Join-Path $Daten 'last-mails.tsv'), [Text.Encoding]::UTF8)
  if ($Bis -le 0 -or $Bis -gt $lines.Length) { $Bis = $lines.Length }
  $names = [object[]]@(($PR + '0x0C1A001F'), ($PR + '0x0C1F001F'), ($PR + '0x0C1E001F'), ($PR + '0x0042001F'),
    ($PR + '0x0065001F'), ($PR + '0x0064001F'), ($PR + '0x0E060040'), ($PR + '0x00390040'), ($PR + '0x0E070003'))
  # marked mails a broken run left in »Entwürfe« go to the folder first
  $drafts = $ns.GetDefaultFolder(16)
  foreach ($m in @($drafts.Items.Restrict('@SQL="urn:schemas:httpmail:subject" LIKE ''%' + $MARK + '%'''))) { [void]$m.Move($f) }
  $made = 0
  for ($i = $Von; $i -le $Bis; $i++) {
    $p = $lines[$i - 1].Split("`t")
    # nr, when, von_name, von_adresse, betreff, ungelesen, text
    $item = $f.Items.Add(0)
    $item.Subject = Unesc $p[4]
    $item.Body = Unesc $p[6]
    $item.To = 'Abnahme Last <abnahme.last@example.com>'
    $pa = $item.PropertyAccessor
    $when = $pa.LocalTimeToUTC((At $p[1]))
    $flags = 1; if ($p[5] -eq '1') { $flags = 0 }
    $vals = [object[]]@((Unesc $p[2]), $p[3], 'SMTP', (Unesc $p[2]), $p[3], 'SMTP', $when, $when, $flags)
    try { [void]$pa.SetProperties($names, $vals) } catch {}
    $item.Save()  # Outlook saves a new mail item in »Entwürfe«, whatever folder made it
    $moved = $item.Move($f)
    if ($p[5] -eq '1') { $moved.UnRead = $true; $moved.Save() }  # the flag alone does not survive the move
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($moved)
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($pa)
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($item)
    $made++
    if ($made % 1000 -eq 0) { Say @{ fortschritt = $i; s = [int]((Get-Date) - $t0).TotalSeconds } }
  }
  Say ((Count-All) + @{ ok = $true; aktion = $Aktion; angelegt = $made; s = [int]((Get-Date) - $t0).TotalSeconds }); exit 0
}

if ($Aktion -eq 'termine') {
  $made = 0
  foreach ($line in [IO.File]::ReadAllLines((Join-Path $Daten 'last-termine.tsv'), [Text.Encoding]::UTF8)) {
    # art, nr, beginn, ende, ganztags, betreff, ort, frequenz, intervall, anzahl
    $p = $line.Split("`t")
    $a = $calendar.Items.Add(1)
    $a.Subject = Unesc $p[5]
    $a.Location = Unesc $p[6]
    if ($p[4] -eq '1') { $a.AllDayEvent = $true }
    $a.Start = At $p[2]
    $a.End = At $p[3]
    $a.BusyStatus = 2
    $a.ReminderSet = $false
    if ($p[0] -eq 'S') {
      $rp = $a.GetRecurrencePattern()
      $start = At $p[2]
      switch ($p[7]) {
        'tag' { $rp.RecurrenceType = 0 }
        'woche' { $rp.RecurrenceType = 1; $rp.DayOfWeekMask = [int][math]::Pow(2, [int]$start.DayOfWeek) }
        'monat' { $rp.RecurrenceType = 2; $rp.DayOfMonth = $start.Day }
        'jahr' { $rp.RecurrenceType = 5; $rp.DayOfMonth = $start.Day; $rp.MonthOfYear = $start.Month }
      }
      if ([int]$p[8] -gt 1) { $rp.Interval = [int]$p[8] }
      if ([int]$p[9] -gt 0) { $rp.Occurrences = [int]$p[9] } else { $rp.NoEndDate = $true }
    }
    $a.Save()
    [void][Runtime.InteropServices.Marshal]::ReleaseComObject($a)
    $made++
    if ($made % 500 -eq 0) { Say @{ fortschritt = $made; s = [int]((Get-Date) - $t0).TotalSeconds } }
  }
  Say ((Count-All) + @{ ok = $true; aktion = $Aktion; angelegt = $made; s = [int]((Get-Date) - $t0).TotalSeconds }); exit 0
}
