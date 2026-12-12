//go:build darwin && cgo

package maildaten

// The SQLite of macOS itself (/usr/lib/libsqlite3.dylib, through cgo – brain-setup is built with
// cgo on the Mac anyway): the same library Mail writes its index with, so WAL and every feature
// of the file are understood, and the program grows by a few kilobytes instead of the 6–10 MB of
// a SQLite translated to Go (modernc.org/sqlite). Only what a read needs: open read-only, prepare,
// bind, step, read columns.

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int bm_bind_text(sqlite3_stmt *s, int i, const char *v, int n) {
	return sqlite3_bind_text(s, i, v, n, SQLITE_TRANSIENT);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"unsafe"
)

const haveSQLite = true

type sqliteDB struct{ p *C.sqlite3 }

// openReadOnly: the file read-only (SQLITE_OPEN_READONLY, PRAGMA query_only): nothing is ever
// written to Mail's index. Not immutable=1 – Mail writes while it is read, and SQLite documents
// that an immutable file that changes gives wrong answers or errors; a reader in WAL mode does
// not block Mail. busy_timeout: Mail holds a lock for a moment while it writes.
func openReadOnly(path string) (*sqliteDB, error) {
	return open(path, C.SQLITE_OPEN_READONLY, true)
}

// openReadWrite: only for the tests' synthetic indexes (index_test.go) – no production path calls it.
func openReadWrite(path string) (*sqliteDB, error) {
	return open(path, C.SQLITE_OPEN_READWRITE|C.SQLITE_OPEN_CREATE, false)
}

func open(path string, flags C.int, readOnly bool) (*sqliteDB, error) {
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var p *C.sqlite3
	rc := C.sqlite3_open_v2(cpath, &p, flags|C.SQLITE_OPEN_NOMUTEX, nil)
	if rc != C.SQLITE_OK {
		msg := "sqlite: open failed"
		if p != nil {
			msg = C.GoString(C.sqlite3_errmsg(p))
			C.sqlite3_close_v2(p)
		}
		return nil, fmt.Errorf("%s (%d)", msg, int(rc))
	}
	C.sqlite3_busy_timeout(p, 5000)
	db := &sqliteDB{p}
	if readOnly {
		if err := db.exec("PRAGMA query_only=1"); err != nil {
			db.close()
			return nil, err
		}
	}
	return db, nil
}

func (db *sqliteDB) close() {
	if db != nil && db.p != nil {
		C.sqlite3_close_v2(db.p)
		db.p = nil
	}
}

func (db *sqliteDB) err() error { return errors.New(C.GoString(C.sqlite3_errmsg(db.p))) }

func (db *sqliteDB) exec(sql string) error {
	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))
	var msg *C.char
	if C.sqlite3_exec(db.p, csql, nil, nil, &msg) != C.SQLITE_OK {
		defer C.sqlite3_free(unsafe.Pointer(msg))
		return errors.New(C.GoString(msg))
	}
	return nil
}

// rows: one prepared statement, stepped by next.
type rows struct {
	db *sqliteDB
	s  *C.sqlite3_stmt
}

// query prepares sql with args (int, int64, float64, string, nil).
func (db *sqliteDB) query(sql string, args ...any) (*rows, error) {
	csql := C.CString(sql)
	defer C.free(unsafe.Pointer(csql))
	var s *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(db.p, csql, -1, &s, nil) != C.SQLITE_OK {
		return nil, fmt.Errorf("%v: %s", db.err(), sql)
	}
	for i, a := range args {
		n := C.int(i + 1)
		var rc C.int
		switch v := a.(type) {
		case nil:
			rc = C.sqlite3_bind_null(s, n)
		case int:
			rc = C.sqlite3_bind_int64(s, n, C.sqlite3_int64(v))
		case int64:
			rc = C.sqlite3_bind_int64(s, n, C.sqlite3_int64(v))
		case float64:
			rc = C.sqlite3_bind_double(s, n, C.double(v))
		case string:
			cs := C.CString(v)
			rc = C.bm_bind_text(s, n, cs, C.int(len(v)))
			C.free(unsafe.Pointer(cs))
		default:
			C.sqlite3_finalize(s)
			return nil, fmt.Errorf("sqlite: argument %d of type %T", i+1, a)
		}
		if rc != C.SQLITE_OK {
			C.sqlite3_finalize(s)
			return nil, db.err()
		}
	}
	return &rows{db, s}, nil
}

// next: true while there is a row; err tells why it ended otherwise.
func (r *rows) next() (bool, error) {
	switch C.sqlite3_step(r.s) {
	case C.SQLITE_ROW:
		return true, nil
	case C.SQLITE_DONE:
		return false, nil
	}
	return false, r.db.err()
}

func (r *rows) close() {
	if r.s != nil {
		C.sqlite3_finalize(r.s)
		r.s = nil
	}
}

func (r *rows) int(i int) int64 { return int64(C.sqlite3_column_int64(r.s, C.int(i))) }

func (r *rows) float(i int) float64 { return float64(C.sqlite3_column_double(r.s, C.int(i))) }

func (r *rows) text(i int) string {
	p := C.sqlite3_column_text(r.s, C.int(i))
	if p == nil {
		return ""
	}
	return C.GoStringN((*C.char)(unsafe.Pointer(p)), C.sqlite3_column_bytes(r.s, C.int(i)))
}

func (r *rows) null(i int) bool { return C.sqlite3_column_type(r.s, C.int(i)) == C.SQLITE_NULL }
