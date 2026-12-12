//go:build windows

package main

// go-ole behind the `dispatch` interface of outlook.go. Pure Go (no cgo): the exe builds on a
// Mac with GOOS=windows. COM wants one thread: main locks it (init below) before anything else.

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	ole "github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
	"golang.org/x/sys/windows"
)

func init() {
	runtime.LockOSThread()
	userDateLayout = windowsDateLayout
}

const (
	localeShortDate = 0x1F // LOCALE_SSHORTDATE
	localeShortTime = 0x79 // LOCALE_SSHORTTIME
)

var getLocaleInfoEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetLocaleInfoEx")

// localeText: a setting of the user's regional format (NULL locale = LOCALE_NAME_USER_DEFAULT).
func localeText(kind uint32) string {
	if getLocaleInfoEx.Find() != nil {
		return ""
	}
	buf := make([]uint16, 128)
	n, _, _ := getLocaleInfoEx.Call(0, uintptr(kind), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// windowsDateLayout: the user's short date and short time as a Go layout, as Outlook reads a
// date in a Jet filter ("" when Windows does not say or the pattern has no numeric form).
func windowsDateLayout() string {
	d, t := winDateLayout(localeText(localeShortDate)), winDateLayout(localeText(localeShortTime))
	if d == "" || t == "" {
		return ""
	}
	return d + " " + t
}

type oleObject struct {
	d *ole.IDispatch
}

func wrap(v *ole.VARIANT) any {
	if v == nil {
		return nil
	}
	if v.VT == ole.VT_DISPATCH {
		if d := v.ToIDispatch(); d != nil {
			return &oleObject{d: d}
		}
		return nil
	}
	if v.VT == ole.VT_DATE {
		return oleDate(*(*float64)(unsafe.Pointer(&v.Val)))
	}
	if v.VT&ole.VT_ARRAY != 0 {
		out := arrayOf(v)
		_ = v.Clear()
		return out
	}
	val := v.Value()
	_ = v.Clear()
	return val
}

// The SAFEARRAY calls straight from oleaut32: go-ole's SafeArray struct has a 32-bit data pointer
// and its element access knows only one dimension, Table.GetArray gives two.
var (
	oleaut32           = windows.NewLazySystemDLL("oleaut32.dll")
	procArrayGetDim    = oleaut32.NewProc("SafeArrayGetDim")
	procArrayLBound    = oleaut32.NewProc("SafeArrayGetLBound")
	procArrayUBound    = oleaut32.NewProc("SafeArrayGetUBound")
	procArrayGetVt     = oleaut32.NewProc("SafeArrayGetVartype")
	procArrayGetElemnt = oleaut32.NewProc("SafeArrayGetElement")
)

func arrayBounds(psa uintptr, dim uint32) (lo, hi int32, ok bool) {
	if r, _, _ := procArrayLBound.Call(psa, uintptr(dim), uintptr(unsafe.Pointer(&lo))); r != 0 {
		return 0, 0, false
	}
	if r, _, _ := procArrayUBound.Call(psa, uintptr(dim), uintptr(unsafe.Pointer(&hi))); r != 0 {
		return 0, 0, false
	}
	return lo, hi, true
}

// arrayOf: a SAFEARRAY of VARIANTs as Go values – two dimensions (Table.GetArray: rows, then
// columns) as [][]any, one as []any; nil for anything else (binary values are not asked for).
// The indices go to SafeArrayGetElement in dimension order (first dimension first), as
// comtypes and pywin32 pass them.
func arrayOf(v *ole.VARIANT) any {
	p := *(*unsafe.Pointer)(unsafe.Pointer(&v.Val)) // parray, or with VT_BYREF a pointer to it
	if v.VT&ole.VT_BYREF != 0 && p != nil {
		p = *(*unsafe.Pointer)(p)
	}
	if p == nil || procArrayGetDim.Find() != nil {
		return nil
	}
	psa := uintptr(p)
	var vt uint16
	if r, _, _ := procArrayGetVt.Call(psa, uintptr(unsafe.Pointer(&vt))); r != 0 || ole.VT(vt) != ole.VT_VARIANT {
		return nil
	}
	element := func(idx []int32) any {
		var e ole.VARIANT
		if r, _, _ := procArrayGetElemnt.Call(psa, uintptr(unsafe.Pointer(&idx[0])), uintptr(unsafe.Pointer(&e))); r != 0 {
			return nil
		}
		return wrap(&e) // a copy: wrap clears it (or hands an object over)
	}
	dims, _, _ := procArrayGetDim.Call(psa)
	switch dims {
	case 1:
		lo, hi, ok := arrayBounds(psa, 1)
		if !ok {
			return nil
		}
		out := make([]any, 0, max(0, int(hi-lo+1)))
		for i := lo; i <= hi; i++ {
			out = append(out, element([]int32{i}))
		}
		return out
	case 2:
		rlo, rhi, ok1 := arrayBounds(psa, 1)
		clo, chi, ok2 := arrayBounds(psa, 2)
		if !ok1 || !ok2 {
			return nil
		}
		out := make([][]any, 0, max(0, int(rhi-rlo+1)))
		for r := rlo; r <= rhi; r++ {
			row := make([]any, 0, max(0, int(chi-clo+1)))
			for c := clo; c <= chi; c++ {
				row = append(row, element([]int32{r, c}))
			}
			out = append(out, row)
		}
		return out
	}
	return nil
}

func comError(name string, err error) error {
	if e, ok := err.(*ole.OleError); ok {
		return fmt.Errorf("%s: 0x%08x %s", name, uint32(e.Code()), e.String())
	}
	return fmt.Errorf("%s: %v", name, err)
}

func (o *oleObject) Get(name string, args ...any) (any, error) {
	v, err := oleutil.GetProperty(o.d, name, args...)
	if err != nil {
		return nil, comError(name, err)
	}
	return wrap(v), nil
}

func (o *oleObject) Call(name string, args ...any) (any, error) {
	v, err := oleutil.CallMethod(o.d, name, args...)
	if err != nil {
		return nil, comError(name, err)
	}
	return wrap(v), nil
}

func (o *oleObject) Set(name string, value any) error {
	_, err := oleutil.PutProperty(o.d, name, value)
	if err != nil {
		return comError(name, err)
	}
	return nil
}

func (o *oleObject) Release() {
	if o != nil && o.d != nil {
		o.d.Release()
		o.d = nil
	}
}

// newOutlook: the running Outlook; if none runs, Outlook is started without a window
// (MAIL_OUTLOOK_STARTEN=0 forbids that) and logs on with the default profile.
func newOutlook() (Source, error) {
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		if e, ok := err.(*ole.OleError); !ok || (e.Code() != 1 && e.Code() != 0) { // S_FALSE: already initialised
			return nil, outlookFailure(comError("CoInitializeEx", err))
		}
	}
	var app *ole.IDispatch
	if unknown, err := oleutil.GetActiveObject("Outlook.Application"); err == nil {
		app, err = unknown.QueryInterface(ole.IID_IDispatch)
		unknown.Release()
		if err != nil {
			return nil, outlookFailure(comError("Outlook", err))
		}
	} else {
		if os.Getenv("MAIL_OUTLOOK_STARTEN") == "0" {
			return nil, fail("nicht-erreichbar", "Outlook läuft nicht. Bitte Outlook öffnen und es noch einmal versuchen.")
		}
		unknown, err := oleutil.CreateObject("Outlook.Application")
		if err != nil {
			return nil, outlookFailure(comError("Outlook.Application", err))
		}
		app, err = unknown.QueryInterface(ole.IID_IDispatch)
		unknown.Release()
		if err != nil {
			return nil, outlookFailure(comError("Outlook", err))
		}
	}
	a := &oleObject{d: app}
	ns, err := call(a, "GetNamespace", "MAPI")
	if err != nil {
		return nil, outlookFailure(err)
	}
	// Logon is a no-op when Outlook already runs; otherwise the default profile, without a dialog.
	_, _ = ns.Call("Logon", "", "", false, false)
	return &outlook{ns: ns}, nil
}
