package sqlite

/*
#cgo pkg-config: sqlite3
#include <sqlite3.h>
#include <stdlib.h>

static int ez_bind_text(sqlite3_stmt *stmt, int idx, const char *val, int n) {
    return sqlite3_bind_text(stmt, idx, val, n, SQLITE_TRANSIENT);
}

static int ez_bind_blob(sqlite3_stmt *stmt, int idx, const void *val, int n) {
    return sqlite3_bind_blob(stmt, idx, val, n, SQLITE_TRANSIENT);
}

static int ez_open_v2(const char *path, sqlite3 **db) {
    return sqlite3_open_v2(path, db, SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_FULLMUTEX, NULL);
}
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"unsafe"
)

// ErrNoRows is returned by QueryRow when a statement produces no rows.
var ErrNoRows = errors.New("sqlite: no rows in result set")

// DB wraps a single SQLite3 handle guarded by a mutex for safe concurrent access.
type DB struct {
	mu     sync.Mutex
	handle *C.sqlite3
}

// Row represents a single queried SQLite row indexed by column position or name.
type Row struct {
	columns []string
	values  []any
}

// Open opens or creates a SQLite3 database file (use ":memory:" for in-memory DBs).
func Open(path string) (*DB, error) {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))

	var handle *C.sqlite3
	rc := C.ez_open_v2(cPath, &handle)
	if rc != C.SQLITE_OK {
		msg := "failed to open sqlite database"
		if handle != nil {
			msg = C.GoString(C.sqlite3_errmsg(handle))
			C.sqlite3_close(handle)
		}
		return nil, fmt.Errorf("sqlite open %q: %s", path, msg)
	}

	C.sqlite3_busy_timeout(handle, 5000)

	db := &DB{handle: handle}
	for _, pragma := range []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA journal_mode = WAL;",
		"PRAGMA synchronous = NORMAL;",
	} {
		if err := db.Exec(pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("sqlite init pragma %q: %w", pragma, err)
		}
	}
	return db, nil
}

// Close closes the underlying SQLite3 handle.
func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.handle == nil {
		return nil
	}
	rc := C.sqlite3_close(db.handle)
	db.handle = nil
	if rc != C.SQLITE_OK {
		return fmt.Errorf("sqlite close: code %d", int(rc))
	}
	return nil
}

// Exec runs a SQL statement with optional bound parameters.
func (db *DB) Exec(query string, args ...any) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.handle == nil {
		return errors.New("sqlite: database is closed")
	}
	if len(args) == 0 {
		return db.execRawLocked(query)
	}
	stmt, err := db.prepareLocked(query)
	if err != nil {
		return err
	}
	defer C.sqlite3_finalize(stmt)

	if err := db.bindLocked(stmt, args); err != nil {
		return err
	}
	rc := C.sqlite3_step(stmt)
	if rc != C.SQLITE_DONE && rc != C.SQLITE_ROW {
		return db.errLocked(query)
	}
	return nil
}

// ExecInsert runs an INSERT statement and returns the last inserted rowid.
func (db *DB) ExecInsert(query string, args ...any) (int64, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.handle == nil {
		return 0, errors.New("sqlite: database is closed")
	}
	stmt, err := db.prepareLocked(query)
	if err != nil {
		return 0, err
	}
	defer C.sqlite3_finalize(stmt)

	if err := db.bindLocked(stmt, args); err != nil {
		return 0, err
	}
	rc := C.sqlite3_step(stmt)
	if rc != C.SQLITE_DONE && rc != C.SQLITE_ROW {
		return 0, db.errLocked(query)
	}
	return int64(C.sqlite3_last_insert_rowid(db.handle)), nil
}

// Query executes a SELECT statement and returns all resulting rows.
func (db *DB) Query(query string, args ...any) ([]Row, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.handle == nil {
		return nil, errors.New("sqlite: database is closed")
	}
	return db.queryLocked(query, args...)
}

// QueryRow executes a statement expecting a single row.
func (db *DB) QueryRow(query string, args ...any) (Row, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return Row{}, err
	}
	if len(rows) == 0 {
		return Row{}, ErrNoRows
	}
	return rows[0], nil
}

// WithTx runs fn inside an IMMEDIATE SQLite transaction.
func (db *DB) WithTx(fn func(tx *Tx) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.handle == nil {
		return errors.New("sqlite: database is closed")
	}
	if err := db.execRawLocked("BEGIN IMMEDIATE;"); err != nil {
		return err
	}
	tx := &Tx{db: db}
	if err := fn(tx); err != nil {
		_ = db.execRawLocked("ROLLBACK;")
		return err
	}
	if err := db.execRawLocked("COMMIT;"); err != nil {
		_ = db.execRawLocked("ROLLBACK;")
		return err
	}
	return nil
}

// Tx represents an active transaction; callers must only use it inside WithTx.
type Tx struct {
	db *DB
}

func (t *Tx) Exec(query string, args ...any) error {
	if len(args) == 0 {
		return t.db.execRawLocked(query)
	}
	stmt, err := t.db.prepareLocked(query)
	if err != nil {
		return err
	}
	defer C.sqlite3_finalize(stmt)

	if err := t.db.bindLocked(stmt, args); err != nil {
		return err
	}
	rc := C.sqlite3_step(stmt)
	if rc != C.SQLITE_DONE && rc != C.SQLITE_ROW {
		return t.db.errLocked(query)
	}
	return nil
}

func (t *Tx) Query(query string, args ...any) ([]Row, error) {
	return t.db.queryLocked(query, args...)
}

func (t *Tx) QueryRow(query string, args ...any) (Row, error) {
	rows, err := t.db.queryLocked(query, args...)
	if err != nil {
		return Row{}, err
	}
	if len(rows) == 0 {
		return Row{}, ErrNoRows
	}
	return rows[0], nil
}

func (db *DB) execRawLocked(query string) error {
	cSQL := C.CString(query)
	defer C.free(unsafe.Pointer(cSQL))
	var errMsg *C.char
	rc := C.sqlite3_exec(db.handle, cSQL, nil, nil, &errMsg)
	if rc != C.SQLITE_OK {
		msg := "unknown error"
		if errMsg != nil {
			msg = C.GoString(errMsg)
			C.sqlite3_free(unsafe.Pointer(errMsg))
		}
		return fmt.Errorf("sqlite exec: %s", msg)
	}
	return nil
}

func (db *DB) prepareLocked(query string) (*C.sqlite3_stmt, error) {
	cSQL := C.CString(query)
	defer C.free(unsafe.Pointer(cSQL))
	var stmt *C.sqlite3_stmt
	rc := C.sqlite3_prepare_v2(db.handle, cSQL, -1, &stmt, nil)
	if rc != C.SQLITE_OK {
		return nil, db.errLocked(query)
	}
	return stmt, nil
}

func (db *DB) bindLocked(stmt *C.sqlite3_stmt, args []any) error {
	for i, arg := range args {
		idx := C.int(i + 1)
		var rc C.int
		switch v := arg.(type) {
		case nil:
			rc = C.sqlite3_bind_null(stmt, idx)
		case string:
			cStr := C.CString(v)
			rc = C.ez_bind_text(stmt, idx, cStr, C.int(len(v)))
			C.free(unsafe.Pointer(cStr))
		case []byte:
			if len(v) == 0 {
				rc = C.sqlite3_bind_zeroblob(stmt, idx, 0)
			} else {
				p := C.CBytes(v)
				rc = C.ez_bind_blob(stmt, idx, p, C.int(len(v)))
				C.free(p)
			}
		case int:
			rc = C.sqlite3_bind_int64(stmt, idx, C.sqlite3_int64(v))
		case int32:
			rc = C.sqlite3_bind_int64(stmt, idx, C.sqlite3_int64(v))
		case int64:
			rc = C.sqlite3_bind_int64(stmt, idx, C.sqlite3_int64(v))
		case uint64:
			rc = C.sqlite3_bind_int64(stmt, idx, C.sqlite3_int64(v))
		case bool:
			val := C.sqlite3_int64(0)
			if v {
				val = 1
			}
			rc = C.sqlite3_bind_int64(stmt, idx, val)
		case float64:
			rc = C.sqlite3_bind_double(stmt, idx, C.double(v))
		default:
			return fmt.Errorf("sqlite bind: unsupported arg type %T at index %d", arg, i+1)
		}
		if rc != C.SQLITE_OK {
			return db.errLocked("bind")
		}
	}
	return nil
}

func (db *DB) queryLocked(query string, args ...any) ([]Row, error) {
	stmt, err := db.prepareLocked(query)
	if err != nil {
		return nil, err
	}
	defer C.sqlite3_finalize(stmt)

	if err := db.bindLocked(stmt, args); err != nil {
		return nil, err
	}

	colCount := int(C.sqlite3_column_count(stmt))
	cols := make([]string, colCount)
	for i := 0; i < colCount; i++ {
		cols[i] = C.GoString(C.sqlite3_column_name(stmt, C.int(i)))
	}

	var rows []Row
	for {
		rc := C.sqlite3_step(stmt)
		if rc == C.SQLITE_DONE {
			break
		}
		if rc != C.SQLITE_ROW {
			return nil, db.errLocked(query)
		}
		vals := make([]any, colCount)
		for i := 0; i < colCount; i++ {
			ci := C.int(i)
			switch C.sqlite3_column_type(stmt, ci) {
			case C.SQLITE_NULL:
				vals[i] = nil
			case C.SQLITE_INTEGER:
				vals[i] = int64(C.sqlite3_column_int64(stmt, ci))
			case C.SQLITE_FLOAT:
				vals[i] = float64(C.sqlite3_column_double(stmt, ci))
			case C.SQLITE_TEXT:
				ptr := C.sqlite3_column_text(stmt, ci)
				n := C.sqlite3_column_bytes(stmt, ci)
				if ptr == nil {
					vals[i] = ""
				} else {
					vals[i] = C.GoStringN((*C.char)(unsafe.Pointer(ptr)), n)
				}
			case C.SQLITE_BLOB:
				ptr := C.sqlite3_column_blob(stmt, ci)
				n := C.sqlite3_column_bytes(stmt, ci)
				if ptr == nil || n == 0 {
					vals[i] = []byte{}
				} else {
					vals[i] = C.GoBytes(ptr, n)
				}
			}
		}
		rows = append(rows, Row{columns: cols, values: vals})
	}
	return rows, nil
}

func (db *DB) errLocked(context string) error {
	code := int(C.sqlite3_errcode(db.handle))
	msg := C.GoString(C.sqlite3_errmsg(db.handle))
	return fmt.Errorf("sqlite error (%s, code %d): %s", context, code, msg)
}

func (r Row) String(idx int) string {
	if idx < 0 || idx >= len(r.values) || r.values[idx] == nil {
		return ""
	}
	switch v := r.values[idx].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}

func (r Row) Int64(idx int) int64 {
	if idx < 0 || idx >= len(r.values) || r.values[idx] == nil {
		return 0
	}
	switch v := r.values[idx].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	default:
		return 0
	}
}

func (r Row) Bool(idx int) bool {
	return r.Int64(idx) != 0
}
