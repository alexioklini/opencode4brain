//go:build windows

package main

// The folder or file dialog of the window itself (IFileOpenDialog with the window as owner).
// The service's PowerShell dialog belongs to a background process: Windows keeps it behind
// the window until the user switches to it. Runs on the window's UI thread, where the page's
// bindings are called; the dialog is modal and keeps the messages going.

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32                       = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx          = ole32.NewProc("CoInitializeEx")
	procCoCreateInstance        = ole32.NewProc("CoCreateInstance")
	procCoTaskMemFree           = ole32.NewProc("CoTaskMemFree")
	shell32                     = windows.NewLazySystemDLL("shell32.dll")
	procSHCreateItemFromParsing = shell32.NewProc("SHCreateItemFromParsingName")

	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog   = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem        = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosPathMustExist   = 0x800
	fosFileMustExist   = 0x1000
	sigdnFileSysPath   = 0x80058000
	hrCancelled        = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
)

// Slots in the vtables (IUnknown 0–2, IModalWindow.Show 3, IFileDialog from 4).
const (
	vtRelease        = 2
	vtShow           = 3
	vtSetOptions     = 9
	vtSetFolder      = 12
	vtSetTitle       = 17
	vtGetResult      = 20
	vtGetDisplayName = 5 // IShellItem
)

// comObj is a COM interface pointer: its first word is the table of its methods.
type comObj struct{ vtbl *[32]uintptr }

func comCall(obj *comObj, slot int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(obj.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)...)
	return r
}

// chooseInWindow shows the dialog owned by hwnd; "" when cancelled.
func chooseInWindow(hwnd uintptr, folder bool) (string, error) {
	procCoInitializeEx.Call(0, 0x2) // STA; already initialised on the UI thread is fine
	var dlg *comObj
	if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, 1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dlg))); hr != 0 {
		return "", errors.New("der Auswahldialog ließ sich nicht öffnen")
	}
	defer comCall(dlg, vtRelease)

	opts, title, start := uintptr(fosForceFileSystem|fosPathMustExist), "Datei für Brain-Agent wählen", "Documents"
	if folder {
		opts, title, start = opts|fosPickFolders, "Ordner für Brain-Agent wählen", ""
	} else {
		opts |= fosFileMustExist
	}
	comCall(dlg, vtSetOptions, opts)
	t, _ := windows.UTF16PtrFromString(title)
	comCall(dlg, vtSetTitle, uintptr(unsafe.Pointer(t)))
	if home, err := os.UserHomeDir(); err == nil {
		p, _ := windows.UTF16PtrFromString(filepath.Join(home, start))
		var item *comObj
		if hr, _, _ := procSHCreateItemFromParsing.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&item))); hr == 0 {
			comCall(dlg, vtSetFolder, uintptr(unsafe.Pointer(item)))
			comCall(item, vtRelease)
		}
	}

	focusWindow(hwnd)
	hr := comCall(dlg, vtShow, hwnd)
	if uint32(hr) == hrCancelled {
		return "", nil
	}
	if hr != 0 {
		return "", errors.New("der Auswahldialog ist gescheitert")
	}
	var item *comObj
	if comCall(dlg, vtGetResult, uintptr(unsafe.Pointer(&item))) != 0 {
		return "", nil
	}
	defer comCall(item, vtRelease)
	var name *uint16
	if comCall(item, vtGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))) != 0 {
		return "", errors.New("der gewählte Eintrag ist kein Ordner oder keine Datei auf dem Gerät")
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(name)))
	return windows.UTF16PtrToString(name), nil
}
