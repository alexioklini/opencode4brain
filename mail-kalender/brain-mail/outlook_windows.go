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
)

func init() {
	runtime.LockOSThread()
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
	val := v.Value()
	_ = v.Clear()
	return val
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
