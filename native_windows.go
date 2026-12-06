package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var kernel32 = syscall.NewLazyDLL("kernel32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")

func api(d *syscall.LazyDLL, n string, a ...uintptr) uintptr {
	r, _, _ := d.NewProc(n).Call(a...)
	return r
}
func u(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return uintptr(unsafe.Pointer(p))
}
func msg(h uintptr, m uint32, w, l uintptr) uintptr {
	return api(user32, "SendMessageW", h, uintptr(m), w, l)
}
func txt(h uintptr) string {
	n := api(user32, "GetWindowTextLengthW", h)
	b := make([]uint16, n+1)
	api(user32, "GetWindowTextW", h, uintptr(unsafe.Pointer(&b[0])), n+1)
	return syscall.UTF16ToString(b)
}
func set(h uintptr, s string) { api(user32, "SetWindowTextW", h, u(s)) }
func alert(s string)          { api(user32, "MessageBoxW", mainWin, u(s), u("Apex CAD"), 0x30) }

const WS_CHILD = 0x40000000
const WS_VISIBLE = 0x10000000
const WS_TABSTOP = 0x10000
const WS_BORDER = 0x800000
const WS_VSCROLL = 0x200000
const WS_HSCROLL = 0x100000
const WM_COMMAND = 0x111
const WM_DESTROY = 2
const WM_CLOSE = 0x10
const LB_ADD = 0x180
const LB_RESET = 0x184
const LB_SEL = 0x188
const LB_SET = 0x186
const CB_ADD = 0x143
const CB_SEL = 0x147
const CB_SET = 0x14e

var app *App
var token, agency string
var snap M
var mainWin, inst, font uintptr
var windows = map[uintptr]*Win{}
var mainAgency uintptr
var profiles = []string{"Police", "Fire", "EMS", "Company Police", "Campus Police", "Private Security", "Enterprise", "Multi-agency"}

type WClass struct {
	Size, Style                                           uint32
	Proc                                                  uintptr
	ClsExtra, WndExtra                                    int32
	Instance, Icon, Cursor, Brush, Menu, Class, SmallIcon uintptr
}
type MSG struct {
	H       uintptr
	M       uint32
	W, L    uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}
type Win struct {
	h        uintptr
	actions  map[uintptr]func(uint16)
	children []uintptr
	refresh  func()
}

func wndProc(h uintptr, m uint32, w, l uintptr) uintptr {
	if m == WM_COMMAND {
		if win := windows[h]; win != nil {
			if f := win.actions[l]; f != nil {
				func() {
					defer func() {
						if e := recover(); e != nil {
							alert(fmt.Sprint(e))
						}
					}()
					f(uint16(w >> 16))
				}()
				return 0
			}
		}
	}
	if m == WM_CLOSE {
		api(user32, "DestroyWindow", h)
		return 0
	}
	if m == WM_DESTROY {
		delete(windows, h)
		if h == mainWin {
			api(user32, "PostQuitMessage", 0)
		}
		return 0
	}
	return api(user32, "DefWindowProcW", h, uintptr(m), w, l)
}
func newWin(title string, w, h int, owner uintptr) *Win {
	v := &Win{actions: map[uintptr]func(uint16){}}
	v.h = api(user32, "CreateWindowExW", 0, u("ApexNativeWindow"), u(title), 0x00CF0000, 0x80000000, 0x80000000, uintptr(w), uintptr(h), owner, 0, inst, 0)
	if v.h == 0 {
		panic("Cannot create native window")
	}
	windows[v.h] = v
	return v
}
func (w *Win) show() { api(user32, "ShowWindow", w.h, 5); api(user32, "UpdateWindow", w.h) }
func (w *Win) clear() {
	for _, h := range w.children {
		api(user32, "DestroyWindow", h)
	}
	w.children = nil
	w.actions = map[uintptr]func(uint16){}
}
func (w *Win) ctrl(class, s string, x, y, a, b int, style uint32) uintptr {
	h := api(user32, "CreateWindowExW", 0, u(class), u(s), uintptr(WS_CHILD|WS_VISIBLE|style), uintptr(x), uintptr(y), uintptr(a), uintptr(b), w.h, 0, inst, 0)
	if h == 0 {
		panic("Cannot create " + class)
	}
	w.children = append(w.children, h)
	msg(h, 0x30, font, 1)
	return h
}
func (w *Win) label(s string, x, y, a, b int) uintptr { return w.ctrl("STATIC", s, x, y, a, b, 0) }
func (w *Win) edit(s string, x, y, a, b int, style uint32) uintptr {
	return w.ctrl("EDIT", s, x, y, a, b, WS_TABSTOP|WS_BORDER|style)
}
func (w *Win) button(s string, x, y, a, b int, f func()) uintptr {
	h := w.ctrl("BUTTON", s, x, y, a, b, WS_TABSTOP)
	w.actions[h] = func(n uint16) {
		if n == 0 {
			f()
		}
	}
	return h
}
func (w *Win) list(x, y, a, b int) uintptr {
	h := w.ctrl("LISTBOX", "", x, y, a, b, WS_BORDER|WS_VSCROLL|WS_HSCROLL|WS_TABSTOP|1|0x100)
	msg(h, 0x194, 1500, 0)
	return h
}
func rows(k string) []Row { r, _ := snap[k].([]Row); return r }
func current(k string) []Row {
	out := []Row{}
	for _, r := range rows(k) {
		if r["agency"] == agency {
			out = append(out, r)
		}
	}
	return out
}
func cfg(k string) []Row {
	out := []Row{}
	for _, r := range current("config") {
		if r["kind"] == k && r["active"] == "1" {
			out = append(out, r)
		}
	}
	return out
}
func lookup(k, code string) Row {
	for _, r := range cfg(k) {
		if strings.EqualFold(r["code"], code) || strings.EqualFold(r["name"], code) || strings.EqualFold(r["code"]+" - "+r["name"], code) {
			return r
		}
	}
	return nil
}
func user() Row { r, _ := snap["user"].(Row); return r }
func fetch() bool {
	r, e := app.call(&token, "snapshot", M{})
	if e != nil {
		alert(e.Error())
		return false
	}
	snap = r.(M)
	return true
}
func update() {
	if !fetch() {
		return
	}
	for _, w := range windows {
		if w.refresh != nil {
			w.refresh()
		}
	}
}
func call(path string, m M) bool {
	if _, e := app.call(&token, path, m); e != nil {
		alert(e.Error())
		return false
	}
	update()
	return true
}
func op(m M) bool { m["agency"] = agency; return call("ops", m) }
func combo(w *Win, opts []string, selected string, x, y, a int, editable bool) uintptr {
	style := uint32(3)
	if editable {
		style = 2
	}
	h := w.ctrl("COMBOBOX", "", x, y, a, 300, WS_TABSTOP|WS_VSCROLL|style|0x40)
	for i, s := range opts {
		msg(h, CB_ADD, 0, u(s))
		if s == selected {
			msg(h, CB_SET, uintptr(i), 0)
		}
	}
	if editable {
		set(h, selected)
	}
	return h
}
func options(rs []Row, k string) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, r[k])
	}
	return out
}
func codeOpts(k string) []string {
	out := []string{}
	for _, r := range cfg(k) {
		out = append(out, r["code"]+" - "+r["name"])
	}
	return out
}
func codeVal(k, s string) string {
	if r := lookup(k, s); r != nil {
		return r["code"]
	}
	return s
}
func displayCode(k, s string) string {
	if r := lookup(k, s); r != nil {
		return r["code"] + " - " + r["name"]
	}
	return s
}

type Field struct {
	key, label, value string
	opts              []string
	style             uint32
	h                 uintptr
	editable          bool
}
type Form struct {
	w      *Win
	fields []*Field
	save   func(M) bool
}

func F(k, l, v string) *Field { return &Field{key: k, label: l, value: v} }
func C(k, l, v string, opts []string) *Field {
	return &Field{key: k, label: l, value: v, opts: opts, editable: true}
}
func form(title string, fields []*Field, save func(M) bool) *Form {
	cols := 1
	if len(fields) > 7 {
		cols = 2
	}
	n := (len(fields) + cols - 1) / cols
	w := newWin(title, cols*395+35, n*61+115, mainWin)
	f := &Form{w: w, fields: fields, save: save}
	for i, v := range fields {
		x := 14 + (i/n)*395
		y := 12 + (i%n)*61
		w.label(v.label, x, y, 365, 20)
		if v.opts != nil {
			v.h = combo(w, v.opts, v.value, x, y+20, 365, v.editable)
		} else {
			v.h = w.edit(v.value, x, y+20, 365, 26, v.style|0x80)
		}
	}
	w.button("Save / Apply", 14, n*61+18, 130, 32, func() {
		m := M{}
		for _, v := range fields {
			m[v.key] = txt(v.h)
		}
		if save(m) {
			api(user32, "DestroyWindow", w.h)
		}
	})
	w.button("Cancel", 155, n*61+18, 100, 32, func() { api(user32, "DestroyWindow", w.h) })
	w.show()
	if len(fields) > 0 {
		api(user32, "SetFocus", fields[0].h)
	}
	return f
}
func formMap(f *Form, k string) uintptr {
	for _, v := range f.fields {
		if v.key == k {
			return v.h
		}
	}
	return 0
}
func auth() {
	w := windows[mainWin]
	w.clear()
	w.refresh = nil
	res, _ := app.call(&token, "session", M{})
	setup := res.(M)["setup"].(bool)
	w.label("APEX CAD  |  Native Windows Workstation", 25, 22, 650, 28)
	w.label("Local evaluation database  •  use fictional records only", 25, 54, 650, 24)
	fields := []*Field{F("username", "Username", ""), F("password", "Password (12+ characters for setup)", "")}
	fields[1].style = 0x20
	if setup {
		fields = append([]*Field{F("name", "Administrator full name", ""), F("agency", "Agency / organization name", ""), C("profile", "Operating profile", "Company Police", profiles)}, fields...)
		confirm := F("confirm", "Confirm password", "")
		confirm.style = 0x20
		fields = append(fields, confirm)
	}
	for i, f := range fields {
		y := 90 + i*61
		w.label(f.label, 25, y, 420, 20)
		if f.opts != nil {
			f.h = combo(w, f.opts, f.value, 25, y+20, 380, true)
		} else {
			f.h = w.edit("", 25, y+20, 380, 26, f.style|0x80)
		}
	}
	w.button(map[bool]string{true: "Create administrator", false: "Sign in"}[setup], 25, 105+len(fields)*61, 190, 35, func() {
		m := M{}
		for _, f := range fields {
			m[f.key] = txt(f.h)
		}
		path := "login"
		if setup {
			path = "setup"
			if m["password"] != m["confirm"] {
				alert("Passwords do not match")
				return
			}
		}
		if _, e := app.call(&token, path, m); e != nil {
			alert(e.Error())
			return
		}
		if fetch() {
			if len(rows("agencies")) > 0 {
				agency = rows("agencies")[0]["id"]
			}
			dashboard()
		}
	})
	w.show()
	api(user32, "SetFocus", fields[0].h)
}
func selected(h uintptr, rs []Row) Row {
	i := int(msg(h, LB_SEL, 0, 0))
	if i < 0 || i >= len(rs) {
		return nil
	}
	return rs[i]
}
func fill(h uintptr, rs []Row, fmtrow func(Row) string) {
	old := msg(h, LB_SEL, 0, 0)
	msg(h, LB_RESET, 0, 0)
	for _, r := range rs {
		msg(h, LB_ADD, 0, u(fmtrow(r)))
	}
	if old < uintptr(len(rs)) {
		msg(h, LB_SET, old, 0)
	}
}
func incidentLine(r Row) string {
	return fmt.Sprintf("%s   P%s   %-12s   %s   |   %s", r["number"], r["priority"], r["state"], r["nature"], r["address"])
}
func unitLine(r Row) string {
	return fmt.Sprintf("%s   |   %s   |   %s   |   %s", r["callsign"], r["status"], r["personnel"], r["location"])
}
func board(w *Win, kind string, x, y, width, height int) {
	h := w.list(x, y, width, height)
	var rs []Row
	refresh := func() {
		rs = nil
		for _, r := range current(kind) {
			if kind == "incidents" && r["state"] == "closed" {
				continue
			}
			if kind == "units" && r["active"] != "1" {
				continue
			}
			rs = append(rs, r)
		}
		if kind == "units" {
			fill(h, rs, unitLine)
		} else {
			fill(h, rs, incidentLine)
		}
	}
	prev := w.refresh
	w.refresh = func() {
		if prev != nil {
			prev()
		}
		refresh()
	}
	refresh()
	open := func() {
		r := selected(h, rs)
		if r == nil {
			alert("Select a row first")
			return
		}
		if kind == "units" {
			unitDetail(r)
		} else {
			incidentDetail(r)
		}
	}
	w.actions[h] = func(n uint16) {
		if n == 2 {
			open()
		}
	}
	w.button("Open selected", x, y+height+4, 135, 29, open)
}
func dashboard() {
	w := windows[mainWin]
	w.clear()
	w.refresh = nil
	w.label("APEX CAD  |  Dispatch workstation", 15, 10, 550, 25)
	w.label(user()["name"]+"  /  "+user()["role"], 600, 10, 450, 25)
	w.label("Agency", 15, 44, 65, 22)
	ags := rows("agencies")
	names := options(ags, "name")
	sel := ""
	for _, a := range ags {
		if a["id"] == agency {
			sel = a["name"]
		}
	}
	mainAgency = combo(w, names, sel, 80, 39, 280, false)
	w.actions[mainAgency] = func(n uint16) {
		if n == 1 {
			i := int(msg(mainAgency, CB_SEL, 0, 0))
			if i >= 0 && i < len(ags) {
				agency = ags[i]["id"]
				for h, v := range windows {
					if h != mainWin && v != nil {
						api(user32, "DestroyWindow", h)
					}
				}
				dashboard()
			}
		}
	}
	w.button("New call", 375, 39, 100, 29, func() { eventForm("CFS") })
	w.button("Officer event", 480, 39, 110, 29, func() { eventForm("OI") })
	w.button("Administration", 595, 39, 140, 29, adminWindow)
	w.button("Search", 740, 39, 85, 29, searchWindow)
	w.button("Sign out", 830, 39, 85, 29, func() {
		for h := range windows {
			if h != mainWin {
				api(user32, "DestroyWindow", h)
			}
		}
		app.call(&token, "logout", M{})
		snap = nil
		auth()
	})
	w.button("Refresh", 920, 39, 90, 29, update)
	w.label("OPEN INCIDENTS / WORK AREAS", 15, 84, 600, 22)
	w.label("UNIT STATUS", 650, 84, 360, 22)
	board(w, "incidents", 15, 108, 620, 450)
	board(w, "units", 650, 108, 360, 450)
	w.button("Pop out incidents", 160, 562, 150, 29, func() { popBoard("incidents") })
	w.button("Pop out units", 795, 562, 145, 29, func() { popBoard("units") })
	w.label("Command (comma-separated arguments)", 15, 602, 340, 20)
	cmd := w.edit("", 15, 625, 690, 29, 0x80)
	w.button("Execute", 715, 625, 100, 29, func() { command(txt(cmd)); set(cmd, "") })
	w.button("Commands", 825, 625, 100, 29, func() {
		var lines []string
		for _, r := range cfg("command") {
			lines = append(lines, r["code"]+" : "+r["name"]+" | "+get(decode(r["data"]), "hint"))
		}
		textWin("Configured commands", strings.Join(lines, "\r\n"))
	})
	w.show()
}
func popBoard(kind string) {
	w := newWin("APEX | "+kind, 850, 600, 0)
	board(w, kind, 12, 12, 806, 490)
	w.show()
}
func textWin(title, s string) {
	w := newWin(title, 800, 500, mainWin)
	w.edit(s, 12, 12, 755, 400, 0x4|0x800|WS_VSCROLL|0x40)
	w.show()
}
func command(s string) {
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) == 0 {
		return
	}
	r := lookup("command", parts[0])
	if r == nil {
		alert("Unknown command")
		return
	}
	act := get(decode(r["data"]), "action")
	switch act {
	case "new":
		eventForm("CFS")
	case "officer":
		eventForm("OI")
	case "business":
		directory()
	case "search":
		searchWindow()
	case "dispatch", "close", "note":
		if len(parts) < 3 {
			alert("Missing command arguments")
			return
		}
		key := map[string]string{"dispatch": "unit", "close": "disposition", "note": "text"}[act]
		op(M{"action": act, "incident": parts[1], key: strings.Join(parts[2:], ",")})
	default:
		if len(parts) < 2 {
			alert("Unit required")
			return
		}
		op(M{"action": act, "unit": parts[1]})
	}
}
func directory() {
	var s []string
	for _, b := range current("businesses") {
		s = append(s, b["name"]+" | "+b["address"]+" | "+b["notes"])
		for _, c := range rows("contacts") {
			if c["business"] == b["id"] {
				s = append(s, "    "+c["name"]+" | "+c["role"]+" | "+c["phone"])
			}
		}
	}
	textWin("Business directory", strings.Join(s, "\r\n"))
}
func eventForm(event string) {
	if !has(user(), "owner", "dispatcher", "supervisor") {
		alert("Dispatch permission required")
		return
	}
	bs := current("businesses")
	bn := []string{}
	for _, b := range bs {
		if b["active"] == "1" {
			bn = append(bn, b["name"])
		}
	}
	fields := []*Field{C("nature", "Call nature (type or select)", "", codeOpts("nature")), C("business", "Business / common place", "", bn), F("address", "Incident address", ""), C("priority", "Priority (blank uses default)", "", []string{"1", "2", "3", "4", "5"}), C("eventtype", "Event type", displayCode("event_type", event), codeOpts("event_type")), F("zone", "Zone", ""), F("location", "Building / room / location", ""), F("caller", "Caller", ""), F("phone", "Phone", ""), F("source", "Source / method", ""), F("narrative", "Initial narrative", ""), F("scheduled", "Scheduled UTC (RFC3339, if applicable)", ""), C("draft", "Save as draft", "false", []string{"false", "true"}), C("restricted", "Restricted incident", "false", []string{"false", "true"})}
	for _, r := range cfg("field") {
		fields = append(fields, F("extra_"+r["code"], r["name"], ""))
	}
	if len(fields) > 20 {
		alert("Too many fields for this evaluation form")
		return
	}
	f := form("New incident / work area", fields, func(m M) bool {
		m["action"] = "create"
		m["nature"] = codeVal("nature", get(m, "nature"))
		m["eventtype"] = codeVal("event_type", get(m, "eventtype"))
		bname := get(m, "business")
		m["business"] = ""
		for _, b := range bs {
			if b["active"] == "1" && strings.EqualFold(bname, b["name"]) {
				m["business"] = b["id"]
				if get(m, "address") == "" {
					m["address"] = b["address"]
				}
				break
			}
		}
		if bname != "" && get(m, "business") == "" {
			alert("Select a matching business or leave the business blank")
			return false
		}
		extra := map[string]any{}
		for k, v := range m {
			if strings.HasPrefix(k, "extra_") {
				extra[strings.TrimPrefix(k, "extra_")] = v
				delete(m, k)
			}
		}
		m["extra"] = extra
		return op(m)
	})
	bh := formMap(f, "business")
	nh := formMap(f, "nature")
	f.w.actions[bh] = func(n uint16) {
		if n == 1 || n == 6 || n == 5 {
			v := txt(bh)
			if n == 1 {
				idx := int(msg(bh, CB_SEL, 0, 0))
				if idx >= 0 && idx < len(bn) {
					v = bn[idx]
				}
			}
			for _, b := range bs {
				if b["active"] == "1" && strings.EqualFold(b["name"], v) {
					set(formMap(f, "address"), b["address"])
					set(formMap(f, "zone"), b["zone"])
					break
				}
			}
		}
	}
	f.w.actions[nh] = func(n uint16) {
		if n == 1 || n == 5 || n == 6 {
			v := txt(nh)
			if n == 1 {
				idx := int(msg(nh, CB_SEL, 0, 0))
				o := codeOpts("nature")
				if idx >= 0 && idx < len(o) {
					v = o[idx]
				}
			}
			if r := lookup("nature", v); r != nil {
				set(formMap(f, "priority"), get(decode(r["data"]), "priority"))
			}
		}
	}
}
func searchWindow() {
	w := newWin("Incident history", 900, 620, mainWin)
	w.label("Search incident number, address, nature or narrative", 12, 12, 800, 20)
	q := w.edit("", 12, 35, 830, 27, 0x80)
	h := w.list(12, 75, 850, 450)
	var rs []Row
	refresh := func() {
		rs = nil
		needle := strings.ToLower(txt(q))
		for _, r := range current("incidents") {
			if strings.Contains(strings.ToLower(r["number"]+" "+r["address"]+" "+r["nature"]+" "+r["narrative"]), needle) {
				rs = append(rs, r)
			}
		}
		fill(h, rs, incidentLine)
	}
	w.refresh = refresh
	w.actions[q] = func(n uint16) {
		if n == 0x300 {
			refresh()
		}
	}
	open := func() {
		if r := selected(h, rs); r != nil {
			incidentDetail(r)
		}
	}
	w.actions[h] = func(n uint16) {
		if n == 2 {
			open()
		}
	}
	w.button("Open incident", 12, 530, 150, 32, open)
	refresh()
	w.show()
}
func incidentDetail(r Row) {
	key := r["id"]
	w := newWin("Incident "+r["number"], 900, 690, mainWin)
	head := w.label("", 14, 12, 850, 24)
	details := w.edit("", 14, 40, 850, 130, 0x4|0x800|WS_VSCROLL|0x40)
	history := w.list(14, 200, 850, 305)
	w.label("Activity history", 14, 176, 800, 20)
	var cur Row
	refresh := func() {
		cur = nil
		for _, v := range current("incidents") {
			if v["id"] == key {
				cur = v
				break
			}
		}
		if cur == nil {
			set(head, "Incident unavailable")
			return
		}
		set(head, incidentLine(cur))
		set(details, "Location: "+cur["location"]+" | Zone: "+cur["zone"]+"\r\nCaller: "+cur["caller"]+" | "+cur["phone"]+"\r\nNarrative: "+cur["narrative"]+"\r\nDisposition: "+cur["disposition"])
		v, e := app.call(&token, "history", M{"id": key})
		if e == nil {
			fill(history, v.([]Row), func(x Row) string { return x["at"] + " | " + x["actor"] + " | " + x["action"] + " | " + x["detail"] })
		}
	}
	w.refresh = refresh
	refresh()
	run := func(action string) { op(M{"action": action, "incident": key}) }
	w.button("Dispatch unit", 14, 515, 120, 32, func() {
		form("Assign unit", []*Field{C("unit", "Unit call sign", "", options(current("units"), "callsign"))}, func(m M) bool { m["action"] = "dispatch"; m["incident"] = key; return op(m) })
	})
	w.button("Add note", 140, 515, 100, 32, func() {
		form("Incident note", []*Field{F("text", "Note", "")}, func(m M) bool { m["action"] = "note"; m["incident"] = key; return op(m) })
	})
	w.button("Edit", 246, 515, 85, 32, func() {
		if cur == nil {
			return
		}
		old := cur
		fields := []*Field{C("nature", "Nature", displayCode("nature", old["nature"]), codeOpts("nature")), C("priority", "Priority", old["priority"], []string{"1", "2", "3", "4", "5"})}
		for _, k := range []string{"address", "location", "zone", "caller", "phone", "narrative"} {
			fields = append(fields, F(k, strings.Title(k), old[k]))
		}
		form("Edit incident", fields, func(m M) bool {
			m["action"] = "edit"
			m["incident"] = key
			m["updated"] = old["updated"]
			m["nature"] = codeVal("nature", get(m, "nature"))
			return op(m)
		})
	})
	w.button("Send / activate", 337, 515, 130, 32, func() { run("send") })
	w.button("Close incident", 473, 515, 125, 32, func() {
		form("Close incident", []*Field{C("disposition", "Disposition", "", codeOpts("disposition"))}, func(m M) bool {
			m["action"] = "close"
			m["incident"] = key
			m["disposition"] = codeVal("disposition", get(m, "disposition"))
			return op(m)
		})
	})
	w.button("Reopen", 604, 515, 95, 32, func() { run("reopen") })
	w.button("Assigned units", 14, 555, 145, 32, func() {
		var lines []string
		for _, a := range rows("assignments") {
			if a["incident"] == key {
				for _, u := range current("units") {
					if u["id"] == a["unit"] {
						lines = append(lines, unitLine(u)+" | Assigned: "+a["assigned"]+" | Cleared: "+a["cleared"])
					}
				}
			}
		}
		textWin("Incident assignments", strings.Join(lines, "\r\n"))
	})
	w.show()
}
func unitDetail(r Row) {
	key := r["id"]
	w := newWin("Unit "+r["callsign"], 590, 300, mainWin)
	head := w.label("", 12, 12, 550, 30)
	w.refresh = func() {
		for _, v := range current("units") {
			if v["id"] == key {
				set(head, unitLine(v))
				return
			}
		}
	}
	w.refresh()
	for i, a := range []string{"available", "off", "enroute", "onscene", "clear"} {
		act := a
		w.button(strings.Title(a), 12+(i%3)*175, 55+(i/3)*42, 165, 34, func() { op(M{"action": act, "unit": key}) })
	}
	w.button("Custom status", 12, 145, 165, 34, func() {
		form("Change unit status", []*Field{C("status", "Status", "", codeOpts("status"))}, func(m M) bool {
			m["action"] = "status"
			m["unit"] = key
			m["status"] = codeVal("status", get(m, "status"))
			return op(m)
		})
	})
	w.show()
}

var kinds = []string{"agency", "user", "nature", "status", "unit_type", "unit", "business", "contact", "command", "event_type", "disposition", "zone", "field", "response_plan", "notification", "view", "audit"}

func adminWindow() {
	if !has(user(), "owner", "admin") {
		alert("Administration permission required")
		return
	}
	w := newWin("APEX Administration | Provisioning", 1000, 680, mainWin)
	w.label("Configuration module", 12, 12, 220, 22)
	k := combo(w, kinds, "nature", 12, 36, 230, false)
	h := w.list(255, 12, 710, 540)
	var rs []Row
	refresh := func() {
		kind := txt(k)
		rs = nil
		switch kind {
		case "agency":
			rs = rows("agencies")
		case "user":
			rs = rows("users")
		case "unit":
			rs = current("units")
		case "business":
			rs = current("businesses")
		case "contact":
			for _, c := range rows("contacts") {
				for _, b := range current("businesses") {
					if c["business"] == b["id"] {
						rs = append(rs, c)
					}
				}
			}
		case "audit":
			rs = rows("audit")
		default:
			for _, r := range current("config") {
				if r["kind"] == kind {
					rs = append(rs, r)
				}
			}
		}
		fill(h, rs, func(r Row) string {
			if kind == "audit" {
				return r["at"] + " | " + r["actor"] + " | " + r["action"] + " | " + r["entity"]
			}
			if kind == "unit" {
				return unitLine(r)
			}
			return r["code"] + "  " + r["name"] + "  " + r["username"] + "  " + r["address"] + "  " + r["data"]
		})
	}
	w.refresh = refresh
	w.actions[k] = func(n uint16) {
		if n == 1 {
			refresh()
		}
	}
	open := func() {
		if txt(k) == "audit" {
			return
		}
		r := selected(h, rs)
		if r == nil {
			alert("Select a record")
			return
		}
		editAdmin(txt(k), r)
	}
	w.actions[h] = func(n uint16) {
		if n == 2 {
			open()
		}
	}
	w.button("Add record", 12, 83, 220, 33, func() {
		if txt(k) != "audit" {
			editAdmin(txt(k), Row{})
		}
	})
	w.button("Edit selected", 12, 125, 220, 33, open)
	w.button("Refresh", 12, 167, 220, 33, update)
	w.label("Changes are saved directly\r\nto the local database.\r\nResponse plans, views and\r\nnotifications are stored\r\nconfiguration only in this build.", 12, 220, 230, 160)
	refresh()
	w.show()
}
func editAdmin(k string, r Row) {
	d := decode(r["data"])
	var f []*Field
	add := func(keys ...string) {
		for _, s := range keys {
			f = append(f, F(s, strings.Title(strings.ReplaceAll(s, "_", " ")), r[s]))
		}
	}
	dc := func(key, label, def string, opts []string) {
		v := get(d, key)
		if v == "" {
			v = def
		}
		if opts == nil {
			f = append(f, F("d_"+key, label, v))
		} else {
			f = append(f, C("d_"+key, label, v, opts))
		}
	}
	switch k {
	case "agency":
		add("name")
		p := r["profile"]
		if p == "" {
			p = "Multi-agency"
		}
		f = append(f, C("profile", "Profile", p, profiles))
	case "user":
		add("name", "username")
		role := r["role"]
		if role == "" {
			role = "dispatcher"
		}
		f = append(f, C("role", "Role", role, []string{"owner", "admin", "dispatcher", "supervisor", "field"}))
		var aopts = []string{"*"}
		as := r["agency"]
		for _, a := range rows("agencies") {
			aopts = append(aopts, a["name"])
			if a["id"] == as {
				as = a["name"]
			}
		}
		if as == "" {
			as = "*"
		}
		f = append(f, C("scope", "Agency scope", as, aopts))
		p := F("password", "Password (blank keeps existing)", "")
		p.style = 0x20
		f = append(f, p)
	case "unit":
		add("callsign")
		f = append(f, C("type", "Unit type", displayCode("unit_type", r["type"]), codeOpts("unit_type")))
		add("personnel", "location")
	case "business":
		add("name", "address", "aliases", "zone", "notes")
	case "contact":
		bn := ""
		for _, b := range current("businesses") {
			if b["id"] == r["business"] {
				bn = b["name"]
			}
		}
		f = append(f, C("business", "Business", bn, options(current("businesses"), "name")))
		add("name", "role", "phone", "email")
	default:
		add("code", "name")
		switch k {
		case "nature":
			dc("priority", "Default priority", "3", []string{"1", "2", "3", "4", "5"})
			dc("reminder", "Reminder minutes", "", nil)
			dc("instructions", "Instructions", "", nil)
		case "status":
			dc("phase", "Operational phase", "available", []string{"available", "off", "assigned", "enroute", "onscene", "unavailable"})
			dc("color", "Color hex", "#43b58b", nil)
		case "command":
			dc("action", "Procedure", "new", []string{"new", "officer", "dispatch", "enroute", "onscene", "clear", "business", "search", "close", "note", "available", "off"})
			dc("hint", "Argument hint", "", nil)
		case "event_type":
			dc("mode", "Mode", "dispatch", []string{"dispatch", "info", "scheduled"})
		case "field":
			dc("type", "Field type", "text", []string{"text", "number", "date", "checkbox"})
			dc("required", "Required", "false", []string{"false", "true"})
		case "response_plan":
			dc("nature", "Nature code", "", nil)
			dc("zone", "Zone code", "", nil)
			dc("unit_type", "Unit type code", "", nil)
			dc("quantity", "Quantity", "1", nil)
		case "notification", "view":
			dc("description", "Description", "", nil)
		}
	}
	if k != "contact" {
		a := r["active"]
		if a == "" {
			a = "1"
		}
		f = append(f, C("active", "Active (1=yes, 0=no)", a, []string{"1", "0"}))
	}
	form("Configure "+k, f, func(m M) bool {
		m["kind"] = k
		m["id"] = r["id"]
		m["agency"] = agency
		data := map[string]any{}
		for key, v := range m {
			if strings.HasPrefix(key, "d_") {
				data[strings.TrimPrefix(key, "d_")] = v
				delete(m, key)
			}
		}
		m["data"] = data
		if k == "unit" {
			m["type"] = codeVal("unit_type", get(m, "type"))
		}
		if k == "user" {
			s := get(m, "scope")
			m["agency"] = s
			for _, a := range rows("agencies") {
				if a["name"] == s {
					m["agency"] = a["id"]
				}
			}
		}
		if k == "contact" {
			s := get(m, "business")
			for _, b := range current("businesses") {
				if b["name"] == s {
					m["business"] = b["id"]
				}
			}
		}
		return call("admin", m)
	})
}
func main() {
	runtime.LockOSThread()
	defer func() {
		if p := recover(); p != nil {
			alert(fmt.Sprint(p))
		}
	}()
	base, e := os.UserConfigDir()
	if e != nil {
		alert(e.Error())
		return
	}
	dir := filepath.Join(base, "ApexCAD-Native")
	if len(os.Args) > 1 {
		dir = os.Args[1]
	}
	app, e = openApp(dir)
	if e != nil {
		alert(e.Error())
		return
	}
	defer app.db.close()
	inst = api(kernel32, "GetModuleHandleW", 0)
	font = api(gdi, "GetStockObject", 17)
	wc := WClass{Size: uint32(unsafe.Sizeof(WClass{})), Proc: syscall.NewCallback(wndProc), Instance: inst, Cursor: api(user32, "LoadCursorW", 0, 32512), Brush: 16, Class: u("ApexNativeWindow")}
	if api(user32, "RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		alert("Cannot register window class")
		return
	}
	w := newWin("APEX CAD | Native desktop evaluation", 1055, 735, 0)
	mainWin = w.h
	auth()
	var m MSG
	for {
		r := api(user32, "GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		root := api(user32, "GetAncestor", m.H, 2)
		if root != 0 && api(user32, "IsDialogMessageW", root, uintptr(unsafe.Pointer(&m))) != 0 {
			continue
		}
		api(user32, "TranslateMessage", uintptr(unsafe.Pointer(&m)))
		api(user32, "DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}
