@echo off
rem Outlook (classic) started by a scheduled task (schtasks /it), so it outlives the OSMates job:
rem   ol.cmd /PIM Brain-Last      (once: creates the profile with a local data file)
rem   ol.cmd /profile Brain-Last  (measurement)    ol.cmd  (default profile, acceptance)
start "" "C:\Program Files\Microsoft Office\Root\Office16\OUTLOOK.EXE" %*
