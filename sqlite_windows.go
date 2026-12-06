package main

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

var sqlite = syscall.NewLazyDLL("winsqlite3.dll")
var sqliteOpen = sqlite.NewProc("sqlite3_open")
var cl = sqlite.NewProc("sqlite3_close")
var prep = sqlite.NewProc("sqlite3_prepare_v2")
var bind = sqlite.NewProc("sqlite3_bind_text")
var step = sqlite.NewProc("sqlite3_step")
var fin = sqlite.NewProc("sqlite3_finalize")
var count = sqlite.NewProc("sqlite3_column_count")
var name = sqlite.NewProc("sqlite3_column_name")
var val = sqlite.NewProc("sqlite3_column_text")
var errm = sqlite.NewProc("sqlite3_errmsg")

type DB struct{ p uintptr }

func cstr(p uintptr) string {
	if p == 0 {
		return ""
	}
	a := []byte{}
	for i := uintptr(0); ; i++ {
		b := *(*byte)(unsafe.Pointer(p + i))
		if b == 0 {
			break
		}
		a = append(a, b)
	}
	return string(a)
}
func openDB(path string) (*DB, error) {
	if e := sqlite.Load(); e != nil {
		return nil, e
	}
	d := &DB{}
	v := append([]byte(path), 0)
	r, _, _ := sqliteOpen.Call(uintptr(unsafe.Pointer(&v[0])), uintptr(unsafe.Pointer(&d.p)))
	runtime.KeepAlive(v)
	if r != 0 {
		return nil, fmt.Errorf("sqlite open: %d", r)
	}
	return d, nil
}
func (d *DB) close()       { cl.Call(d.p) }
func (d *DB) error() error { p, _, _ := errm.Call(d.p); return fmt.Errorf("sqlite: %s", cstr(p)) }
func (d *DB) run(sql string, args ...string) ([]Row, error) {
	q := append([]byte(sql), 0)
	var s uintptr
	r, _, _ := prep.Call(d.p, uintptr(unsafe.Pointer(&q[0])), ^uintptr(0), uintptr(unsafe.Pointer(&s)), 0)
	runtime.KeepAlive(q)
	if r != 0 {
		return nil, d.error()
	}
	defer fin.Call(s)
	for i, a := range args {
		v := append([]byte(a), 0)
		r, _, _ = bind.Call(s, uintptr(i+1), uintptr(unsafe.Pointer(&v[0])), uintptr(len(a)), ^uintptr(0))
		runtime.KeepAlive(v)
		if r != 0 {
			return nil, d.error()
		}
	}
	out := []Row{}
	for {
		r, _, _ = step.Call(s)
		if r == 101 {
			return out, nil
		}
		if r != 100 {
			return nil, d.error()
		}
		n, _, _ := count.Call(s)
		row := Row{}
		for i := uintptr(0); i < n; i++ {
			k, _, _ := name.Call(s, i)
			v, _, _ := val.Call(s, i)
			row[cstr(k)] = cstr(v)
		}
		out = append(out, row)
	}
}
