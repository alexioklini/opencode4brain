# Invented test data of the acceptance area mail-kalender in Outlook (classic), through its object
# model (COM) – in the signed-in session of the user, like brain-mail. Nothing is sent: a mail is made
# as an item, given an invented sender and a received time (MAPI properties before its first save,
# so it counts as received, not as a draft) and moved into the folder; an appointment is saved in
# the default calendar without invitations and without a reminder, a weekly series (»serien«) as one
# item with its recurrence pattern (counted once in »termine«). Only items whose subject has the
# marker are ever touched; nothing else of the mailbox is read (only counts of marked items).
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File outlook.ps1 -Aktion anlegen|entfernen|zaehlen -Daten testdaten.json
#   … -Aktion posteingang -Kennung <marker of one case> [-Warten 180]
#
# Output: one JSON line, {"ok":true,"aktion":…,"ordner":true|false,"mails":n,"ungelesen":n,"termine":n}
# or {"ok":false,"fehler":"…"}. Exit code 0 or 1. »posteingang« (the direct send to the allow-listed
# test mailbox, faelle.py p_direkt) waits until a mail whose subject has the case's own marker is in
# the inbox and answers {"ok":true,"gefunden":…,"gesendet":…,"anhaenge":[{"name","groesse","sha256"}]}
# – nothing of the mail but that; »entfernen« removes it again with the other marked items.
param(
  [Parameter(Mandatory = $true)][ValidateSet('anlegen', 'entfernen', 'zaehlen', 'posteingang')][string]$Aktion,
  [Parameter(Mandatory = $true)][string]$Daten,
  [string]$Kennung = '',
  [int]$Warten = 180
)
$ErrorActionPreference = 'Stop'
try { [Console]::OutputEncoding = [Text.Encoding]::UTF8 } catch {}

function Say($obj) { [Console]::Out.WriteLine(($obj | ConvertTo-Json -Compress -Depth 4)) }

$PR = 'http://schemas.microsoft.com/mapi/proptag/'
$data = Get-Content -Raw -Encoding UTF8 -Path $Daten | ConvertFrom-Json
$mark = [string]$data.marke
$folderName = [string]$data.ordner
if (-not $mark -or -not $folderName) { Say @{ ok = $false; fehler = 'Testdaten ohne Marke oder Ordner' }; exit 1 }

try {
  $ol = New-Object -ComObject Outlook.Application
  $ns = $ol.GetNamespace('MAPI')
  $inbox = $ns.GetDefaultFolder(6)      # olFolderInbox
  $root = $inbox.Parent                  # the mailbox, where brain-mail looks for a folder by name
  $calendar = $ns.GetDefaultFolder(9)   # olFolderCalendar
  $deleted = $ns.GetDefaultFolder(3)    # olFolderDeletedItems
  $sent = $ns.GetDefaultFolder(5)       # olFolderSentMail
} catch {
  Say @{ ok = $false; fehler = 'Outlook nicht erreichbar: ' + $_.Exception.Message }
  exit 1
}

function Find-Folder($parent, $name) {
  foreach ($f in $parent.Folders) { if ($f.Name -eq $name) { return $f } }
  return $null
}

# marked items of a folder (DASL on the subject; the marker has no quote or percent sign)
function Marked($folder) {
  $out = @()
  $filter = '@SQL="urn:schemas:httpmail:subject" LIKE ''%' + $mark + '%'''
  try { foreach ($it in $folder.Items.Restrict($filter)) { $out += $it } } catch {}
  return $out
}

function Count-All {
  $f = Find-Folder $root $folderName
  $mails = 0; $unread = 0
  if ($f) {
    foreach ($it in (Marked $f)) { $mails++; if ($it.UnRead) { $unread++ } }
  }
  $events = @(Marked $calendar).Count
  return @{ ordner = [bool]$f; mails = $mails; ungelesen = $unread; termine = $events }
}

# Delete one item or folder, a few times: Outlook refuses »Dieser Ordner kann nicht gelöscht werden«
# while it still syncs or shows the folder (win-test, Beta 113). What stays is left for the next run.
function Try-Delete($thing) {
  for ($i = 0; $i -lt 3; $i++) {
    try { $thing.Delete(); return $true } catch { Start-Sleep -Milliseconds 700 }
  }
  return $false
}

# the window must not show the folder that is to go
function Leave-Folder($f) {
  try {
    $ex = $ol.ActiveExplorer()
    if ($ex -and $ex.CurrentFolder.EntryID -eq $f.EntryID) { $ex.CurrentFolder = $inbox }
  } catch {}
}

# Removes the marked items. The folder goes only with -Ordner (entfernen); before »anlegen« an
# existing folder is emptied and used again, so a folder Outlook will not delete stops nothing.
function Remove-All([switch]$Ordner) {
  $f = Find-Folder $root $folderName
  if ($f) {
    foreach ($it in (Marked $f)) { [void](Try-Delete $it) }
    if ($Ordner -and $f.Items.Count -eq 0 -and $f.Folders.Count -eq 0) {
      Leave-Folder $f
      [void](Try-Delete $f)
    }
  }
  foreach ($it in (Marked $calendar)) { [void](Try-Delete $it) }
  # what the direct send of a case put into the inbox and »Gesendete Elemente« (p_direkt)
  foreach ($it in (Marked $inbox)) { [void](Try-Delete $it) }
  foreach ($it in (Marked $sent)) { [void](Try-Delete $it) }
  # deleted items and the deleted folder go to »Gelöschte Elemente«: from there too, for good
  $gone = Find-Folder $deleted $folderName
  if ($gone) {
    foreach ($it in (Marked $gone)) { [void](Try-Delete $it) }
    if ($gone.Items.Count -eq 0 -and $gone.Folders.Count -eq 0) { [void](Try-Delete $gone) }
  }
  foreach ($it in (Marked $deleted)) { [void](Try-Delete $it) }
}

try {
  if ($Aktion -eq 'zaehlen') { Say ((Count-All) + @{ ok = $true; aktion = $Aktion }); exit 0 }
  if ($Aktion -eq 'entfernen') { Remove-All -Ordner; Say ((Count-All) + @{ ok = $true; aktion = $Aktion }); exit 0 }
  if ($Aktion -eq 'posteingang') {
    # only a marker of this run: the test marker plus the case's own code, no quote or percent sign
    if (-not $Kennung.Contains($mark) -or $Kennung -match '[''"%]') { Say @{ ok = $false; fehler = 'Kennung ohne Marke' }; exit 1 }
    $filter = '@SQL="urn:schemas:httpmail:subject" LIKE ''%' + $Kennung + '%'''
    $end = (Get-Date).AddSeconds($Warten)
    $hit = $null
    while (-not $hit -and (Get-Date) -lt $end) {
      try { $ns.SendAndReceive($false) } catch {}
      try { foreach ($it in $inbox.Items.Restrict($filter)) { $hit = $it; break } } catch {}
      if (-not $hit) { Start-Sleep -Seconds 5 }
    }
    $wasSent = $false
    try { foreach ($it in $sent.Items.Restrict($filter)) { $wasSent = $true; break } } catch {}
    $atts = @()
    if ($hit) {
      $tmp = Join-Path ([IO.Path]::GetTempPath()) ('abn-direkt-' + [guid]::NewGuid().ToString('N'))
      [void](New-Item -ItemType Directory -Path $tmp)
      try {
        foreach ($a in $hit.Attachments) {
          $p = Join-Path $tmp ([string]$a.FileName)
          $a.SaveAsFile($p)
          $atts += @{ name = [string]$a.FileName; groesse = (Get-Item $p).Length; sha256 = (Get-FileHash -Algorithm SHA256 -Path $p).Hash.ToLower() }
        }
      } finally { Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue }
    }
    Say @{ ok = $true; aktion = $Aktion; gefunden = [bool]$hit; gesendet = $wasSent; anhaenge = $atts }
    exit 0
  }

  Remove-All  # a run that broke off left something: start clean (the folder itself stays)
  $f = Find-Folder $root $folderName
  if (-not $f) { $f = $root.Folders.Add($folderName, 6) }  # a mail folder
  foreach ($m in $data.mails) {
    $item = $ol.CreateItem(0)  # olMailItem
    $item.Subject = [string]$m.betreff
    $item.Body = [string]$m.text
    # the invented attachments (make_anhaenge.py), from daten/anhaenge beside testdaten.json
    foreach ($n in @($m.anhaenge)) { if ($n) { [void]$item.Attachments.Add((Join-Path (Join-Path (Split-Path -Parent (Resolve-Path $Daten)) 'anhaenge') ([string]$n))) } }
    [void]$item.Recipients.Add([string]$data.an.adresse)
    $pa = $item.PropertyAccessor
    $when = $pa.LocalTimeToUTC((Get-Date).AddHours(-[double]$m.vor_stunden))
    foreach ($p in @(
        @('0x0C1A001F', [string]$m.von_name), @('0x0C1F001F', [string]$m.von_adresse), @('0x0C1E001F', 'SMTP'),
        @('0x0042001F', [string]$m.von_name), @('0x0065001F', [string]$m.von_adresse), @('0x0064001F', 'SMTP'),
        @('0x0E060040', $when), @('0x00390040', $when))) {
      try { $pa.SetProperty($PR + $p[0], $p[1]) } catch {}
    }
    # PR_MESSAGE_FLAGS before the first save: received (not »unsent«), read or not
    $flags = 1
    if ($m.ungelesen) { $flags = 0 }
    try { $pa.SetProperty($PR + '0x0E070003', $flags) } catch {}
    $item.Save()
    $moved = $item.Move($f)
    $moved.UnRead = [bool]$m.ungelesen
    $moved.Save()
  }
  foreach ($t in $data.termine) {
    $a = $calendar.Items.Add(1)  # olAppointmentItem, without attendees: no invitation
    $a.Subject = [string]$t.betreff
    $a.Start = [datetime]::ParseExact([string]$t.beginn, 'yyyy-MM-ddTHH:mm', [Globalization.CultureInfo]::InvariantCulture)
    $a.End = [datetime]::ParseExact([string]$t.ende, 'yyyy-MM-ddTHH:mm', [Globalization.CultureInfo]::InvariantCulture)
    $a.Location = [string]$t.ort
    foreach ($n in @($t.anhaenge_windows)) { if ($n) { [void]$a.Attachments.Add((Join-Path (Join-Path (Split-Path -Parent (Resolve-Path $Daten)) 'anhaenge') ([string]$n))) } }
    $a.BusyStatus = 2  # olBusy
    $a.ReminderSet = $false
    $a.Save()
  }
  # a weekly series (Thursdays outside the days of the single appointments): one item, its
  # occurrences come from the pattern – brain-mail must list each of them (IncludeRecurrences)
  foreach ($s in @($data.serien)) {
    if (-not $s) { continue }
    $a = $calendar.Items.Add(1)
    $a.Subject = [string]$s.betreff
    $a.Start = [datetime]::ParseExact([string]$s.beginn, 'yyyy-MM-ddTHH:mm', [Globalization.CultureInfo]::InvariantCulture)
    $a.End = [datetime]::ParseExact([string]$s.ende, 'yyyy-MM-ddTHH:mm', [Globalization.CultureInfo]::InvariantCulture)
    $a.Location = [string]$s.ort
    $a.BusyStatus = 2
    $a.ReminderSet = $false
    $rp = $a.GetRecurrencePattern()
    $rp.RecurrenceType = 1                                  # olRecursWeekly
    $rp.Interval = 1
    $rp.DayOfWeekMask = [int][math]::Pow(2, [int]$a.Start.DayOfWeek)  # olSunday = 1 … olSaturday = 64
    $rp.Occurrences = [int]$s.woechentlich
    $a.Save()
  }
  Say ((Count-All) + @{ ok = $true; aktion = $Aktion })
  exit 0
} catch {
  $why = $_.Exception.Message
  try { Remove-All } catch {}
  Say @{ ok = $false; fehler = $why }
  exit 1
}
