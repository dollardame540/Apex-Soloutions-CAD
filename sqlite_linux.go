package main

/*
#cgo LDFLAGS: -lsqlite3
#include <sqlite3.h>
#include <stdlib.h>
static int bindtext(sqlite3_stmt *s,int i,const char *v){return sqlite3_bind_text(s,i,v,-1,SQLITE_TRANSIENT);}
*/
import "C"
import (
	"fmt"
	"unsafe"
)

type DB struct{ p *C.sqlite3 }

func openDB(path string) (*DB, error) {
	p := C.CString(path)
	defer C.free(unsafe.Pointer(p))
	d := &DB{}
	if C.sqlite3_open(p, &d.p) != 0 {
		return nil, fmt.Errorf("sqlite open: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	return d, nil
}
func (d *DB) close() { C.sqlite3_close(d.p) }
func (d *DB) run(sql string, args ...string) ([]Row, error) {
	q := C.CString(sql)
	defer C.free(unsafe.Pointer(q))
	var s *C.sqlite3_stmt
	if C.sqlite3_prepare_v2(d.p, q, -1, &s, nil) != 0 {
		return nil, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
	}
	defer C.sqlite3_finalize(s)
	for i, a := range args {
		v := C.CString(a)
		r := C.bindtext(s, C.int(i+1), v)
		C.free(unsafe.Pointer(v))
		if r != 0 {
			return nil, fmt.Errorf("bind %d", i)
		}
	}
	out := []Row{}
	for {
		r := C.sqlite3_step(s)
		if r == C.SQLITE_DONE {
			return out, nil
		}
		if r != C.SQLITE_ROW {
			return nil, fmt.Errorf("sqlite: %s", C.GoString(C.sqlite3_errmsg(d.p)))
		}
		row := Row{}
		for i := C.int(0); i < C.sqlite3_column_count(s); i++ {
			row[C.GoString(C.sqlite3_column_name(s, i))] = C.GoString((*C.char)(unsafe.Pointer(C.sqlite3_column_text(s, i))))
		}
		out = append(out, row)
	}
}
