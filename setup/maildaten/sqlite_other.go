//go:build !(darwin && cgo)

package maildaten

import "errors"

// Mail's index exists only on the Mac; elsewhere every request ends here (ErrUnreadable).
const haveSQLite = false

type sqliteDB struct{}
type rows struct{}

var errNoSQLite = errors.New("maildaten: nur auf dem Mac")

func openReadOnly(string) (*sqliteDB, error)          { return nil, errNoSQLite }
func openReadWrite(string) (*sqliteDB, error)         { return nil, errNoSQLite }
func (*sqliteDB) close()                              {}
func (*sqliteDB) exec(string) error                   { return errNoSQLite }
func (*sqliteDB) query(string, ...any) (*rows, error) { return nil, errNoSQLite }
func (*rows) next() (bool, error)                     { return false, errNoSQLite }
func (*rows) close()                                  {}
func (*rows) int(int) int64                           { return 0 }
func (*rows) float(int) float64                       { return 0 }
func (*rows) text(int) string                         { return "" }
func (*rows) null(int) bool                           { return true }
