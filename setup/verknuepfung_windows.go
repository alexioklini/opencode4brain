//go:build windows

package main

// Windows half of verknuepfung.go: the folders from the system (Known Folders: the desktop also
// where OneDrive moved it, the user's start menu »Programs«) and .lnk files through the shell's
// own COM object (IShellLinkW with IPersistFile) – no PowerShell, which constrained language mode
// (AppLocker) may refuse COM objects. If COM fails all the same, PowerShell's WScript.Shell is
// the fallback.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (e *env) shortcutsFor() *shortcutOps {
	return &shortcutOps{
		places: func() (string, string, error) {
			desktop, err := windows.KnownFolderPath(windows.FOLDERID_Desktop, 0)
			if err != nil {
				return "", "", err
			}
			programs, err := windows.KnownFolderPath(windows.FOLDERID_Programs, 0)
			if err != nil {
				return "", "", err
			}
			return desktop, programs, nil
		},
		read: func(paths ...string) map[string]shortcut {
			out := map[string]shortcut{}
			var missing []string
			for _, p := range paths {
				if !exists(p) {
					continue
				}
				if s, err := readShortcutCOM(p); err == nil {
					out[p] = s
				} else {
					missing = append(missing, p)
				}
			}
			if len(missing) > 0 {
				for p, s := range e.readShortcutsPS(missing) {
					out[p] = s
				}
			}
			return out
		},
		write: func(path string, s shortcut) error {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			err := writeShortcutCOM(path, s)
			if err == nil {
				return nil
			}
			e.logf("Verknüpfung über COM gescheitert (%v), versuche PowerShell", err)
			return e.writeShortcutPS(path, s)
		},
	}
}

// ---- COM ------------------------------------------------------------------------------------

var (
	procCoUninitialize = ole32.NewProc("CoUninitialize")

	clsidShellLink  = windows.GUID{Data1: 0x00021401, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIShellLinkW  = windows.GUID{Data1: 0x000214F9, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidIPersistFile = windows.GUID{Data1: 0x0000010B, Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

// vtable slots of IShellLinkW and IPersistFile (after IUnknown's QueryInterface 0, AddRef 1, Release 2)
const (
	slQueryInterface      = 0
	slRelease             = 2
	slGetPath             = 3
	slGetDescription      = 6
	slSetDescription      = 7
	slGetWorkingDirectory = 8
	slSetWorkingDirectory = 9
	slGetArguments        = 10
	slSetArguments        = 11
	slGetIconLocation     = 16
	slSetIconLocation     = 17
	slSetPath             = 20
	pfLoad                = 5
	pfSave                = 6
)

// lnkCall calls method slot of a COM object (comCall, choose_windows.go); an HRESULT below zero
// is an error.
func lnkCall(obj *comObj, slot int, args ...uintptr) error {
	if hr := comCall(obj, slot, args...); int32(hr) < 0 {
		return fmt.Errorf("COM-Fehler 0x%08x", uint32(hr))
	}
	return nil
}

// withShellLink runs fn with a new shell link object and its IPersistFile, on one thread with COM.
func withShellLink(fn func(link, file *comObj) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := procCoInitializeEx.Call(0, 0x2) // COINIT_APARTMENTTHREADED
	if int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	}
	var link *comObj
	hr, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidIShellLinkW)), uintptr(unsafe.Pointer(&link)))
	if int32(hr) < 0 || link == nil {
		return fmt.Errorf("ShellLink nicht verfügbar (0x%08x)", uint32(hr))
	}
	defer comCall(link, slRelease)
	var file *comObj
	if err := lnkCall(link, slQueryInterface, uintptr(unsafe.Pointer(&iidIPersistFile)), uintptr(unsafe.Pointer(&file))); err != nil || file == nil {
		return fmt.Errorf("IPersistFile nicht verfügbar: %v", err)
	}
	defer comCall(file, slRelease)
	return fn(link, file)
}

func wide(s string) (uintptr, error) {
	p, err := windows.UTF16PtrFromString(s)
	return uintptr(unsafe.Pointer(p)), err
}

func readShortcutCOM(path string) (shortcut, error) {
	var s shortcut
	err := withShellLink(func(link, file *comObj) error {
		p, err := wide(path)
		if err != nil {
			return err
		}
		if err := lnkCall(file, pfLoad, p, 0); err != nil { // STGM_READ
			return err
		}
		get := func(slot int, extra ...uintptr) (string, error) {
			buf := make([]uint16, 2048)
			args := append([]uintptr{uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf))}, extra...)
			if err := lnkCall(link, slot, args...); err != nil {
				return "", err
			}
			return windows.UTF16ToString(buf), nil
		}
		if s.Target, err = get(slGetPath, 0, 0x4); err != nil { // no find data, SLGP_RAWPATH
			return err
		}
		s.Args, _ = get(slGetArguments)
		s.Dir, _ = get(slGetWorkingDirectory)
		s.Description, _ = get(slGetDescription)
		var index int32
		if icon, err := get(slGetIconLocation, uintptr(unsafe.Pointer(&index))); err == nil && icon != "" {
			s.Icon = icon + "," + strconv.Itoa(int(index))
		}
		return nil
	})
	return s, err
}

func writeShortcutCOM(path string, s shortcut) error {
	return withShellLink(func(link, file *comObj) error {
		iconPath, index := splitIconLocation(s.Icon)
		for _, set := range []struct {
			slot  int
			value string
			extra []uintptr
		}{
			{slSetPath, s.Target, nil},
			{slSetArguments, s.Args, nil},
			{slSetWorkingDirectory, s.Dir, nil},
			{slSetDescription, s.Description, nil},
			{slSetIconLocation, iconPath, []uintptr{uintptr(index)}},
		} {
			p, err := wide(set.value)
			if err != nil {
				return err
			}
			if err := lnkCall(link, set.slot, append([]uintptr{p}, set.extra...)...); err != nil {
				return err
			}
		}
		p, err := wide(path)
		if err != nil {
			return err
		}
		return lnkCall(file, pfSave, p, 1)
	})
}

// ---- PowerShell (fallback) ------------------------------------------------------------------

const psReadShortcuts = `[Console]::OutputEncoding=[Text.Encoding]::UTF8
$sh=New-Object -ComObject WScript.Shell; $out=@{}
foreach($p in @(ConvertFrom-Json $env:BRAIN_LNK)){ if(Test-Path -LiteralPath $p){ try{ $l=$sh.CreateShortcut($p)
$out[$p]=@{target=$l.TargetPath;args=$l.Arguments;dir=$l.WorkingDirectory;icon=$l.IconLocation;description=$l.Description} }catch{} } }
$out | ConvertTo-Json -Compress`

const psWriteShortcut = `$d=ConvertFrom-Json $env:BRAIN_LNK
$l=(New-Object -ComObject WScript.Shell).CreateShortcut($d.path)
$l.TargetPath=$d.target; $l.Arguments=$d.args; $l.WorkingDirectory=$d.dir; $l.IconLocation=$d.icon; $l.Description=$d.description
$l.Save()`

func (e *env) readShortcutsPS(paths []string) map[string]shortcut {
	out := map[string]shortcut{}
	list, _ := json.Marshal(paths)
	text, err := e.runEnv(time.Minute, []string{"BRAIN_LNK=" + string(list)}, "powershell", "-NoProfile", "-NonInteractive", "-Command", psReadShortcuts)
	if err != nil {
		return out
	}
	json.Unmarshal([]byte(strings.TrimSpace(text)), &out)
	return out
}

func (e *env) writeShortcutPS(path string, s shortcut) error {
	data, _ := json.Marshal(map[string]string{"path": path, "target": s.Target, "args": s.Args, "dir": s.Dir, "icon": s.Icon, "description": s.Description})
	_, err := e.runEnv(time.Minute, []string{"BRAIN_LNK=" + string(data)}, "powershell", "-NoProfile", "-NonInteractive", "-Command", psWriteShortcut)
	return err
}
