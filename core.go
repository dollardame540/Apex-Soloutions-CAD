package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Row map[string]string
type M map[string]any
type Session struct {
	User    string
	Expires time.Time
}
type App struct {
	db       *DB
	mu       sync.Mutex
	sessions map[string]Session
	attempts map[string]int
	blocked  map[string]time.Time
	data     string
}

func id() string {
	b := make([]byte, 16)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func hash(p, s string) string {
	key := []byte(p)
	salt, _ := hex.DecodeString(s)
	mac := hmac.New(sha256.New, key)
	mac.Write(append(salt, 0, 0, 0, 1))
	u := mac.Sum(nil)
	out := append([]byte{}, u...)
	for i := 1; i < 210000; i++ {
		mac.Reset()
		mac.Write(u)
		u = mac.Sum(u[:0])
		for j := range out {
			out[j] ^= u[j]
		}
	}
	return hex.EncodeToString(out)
}
func (a *App) q(sql string, args ...string) []Row {
	r, e := a.db.run(sql, args...)
	if e != nil {
		panic(e)
	}
	return r
}
func (a *App) one(sql string, args ...string) Row {
	r := a.q(sql, args...)
	if len(r) == 0 {
		return nil
	}
	return r[0]
}
func (a *App) x(sql string, args ...string) { a.q(sql, args...) }
func (a *App) audit(u, act, entity, ref, detail string) {
	a.x("INSERT INTO audit VALUES(?,?,?,?,?,?)", now(), u, act, entity, ref, detail)
}
func fail(s string) { panic(userError(s)) }

type userError string

func get(m M, k string) string {
	if v, ok := m[k]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return ""
}
func req(m M, k string) string {
	v := get(m, k)
	if v == "" {
		fail(k + " is required")
	}
	return v
}
func encode(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return string(b)
}
func decode(s string) M { m := M{}; _ = json.Unmarshal([]byte(s), &m); return m }
func (a *App) init() {
	for _, s := range []string{
		"PRAGMA foreign_keys=ON", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=FULL", "PRAGMA busy_timeout=5000",
		"CREATE TABLE IF NOT EXISTS settings(key TEXT PRIMARY KEY,value TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS agencies(id TEXT PRIMARY KEY,name TEXT NOT NULL,profile TEXT NOT NULL,active TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS users(id TEXT PRIMARY KEY,username TEXT UNIQUE COLLATE NOCASE,name TEXT NOT NULL,role TEXT NOT NULL,agency TEXT NOT NULL,salt TEXT NOT NULL,hash TEXT NOT NULL,active TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS config(id TEXT PRIMARY KEY,kind TEXT NOT NULL,agency TEXT NOT NULL,code TEXT NOT NULL COLLATE NOCASE,name TEXT NOT NULL,active TEXT NOT NULL,data TEXT NOT NULL,UNIQUE(kind,agency,code))",
		"CREATE TABLE IF NOT EXISTS businesses(id TEXT PRIMARY KEY,agency TEXT REFERENCES agencies(id),name TEXT NOT NULL,address TEXT NOT NULL,aliases TEXT,zone TEXT,notes TEXT,active TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS contacts(id TEXT PRIMARY KEY,business TEXT REFERENCES businesses(id),name TEXT NOT NULL,role TEXT,phone TEXT,email TEXT)",
		"CREATE TABLE IF NOT EXISTS units(id TEXT PRIMARY KEY,agency TEXT REFERENCES agencies(id),callsign TEXT NOT NULL COLLATE NOCASE,type TEXT NOT NULL,personnel TEXT,location TEXT,status TEXT NOT NULL,updated TEXT NOT NULL,active TEXT NOT NULL,UNIQUE(agency,callsign))",
		"CREATE TABLE IF NOT EXISTS incidents(id TEXT PRIMARY KEY,number TEXT UNIQUE NOT NULL,agency TEXT REFERENCES agencies(id),nature TEXT NOT NULL,priority TEXT NOT NULL,eventtype TEXT NOT NULL,business TEXT,address TEXT NOT NULL,location TEXT,zone TEXT,caller TEXT,phone TEXT,source TEXT,narrative TEXT,state TEXT NOT NULL,disposition TEXT,created TEXT NOT NULL,updated TEXT NOT NULL,createdby TEXT,extra TEXT NOT NULL,scheduled TEXT,restricted TEXT NOT NULL DEFAULT '0')",
		"CREATE TABLE IF NOT EXISTS assignments(id TEXT PRIMARY KEY,incident TEXT REFERENCES incidents(id),unit TEXT REFERENCES units(id),assigned TEXT NOT NULL,cleared TEXT NOT NULL,primaryunit TEXT NOT NULL)",
		"CREATE UNIQUE INDEX IF NOT EXISTS one_active_assignment ON assignments(unit) WHERE cleared=''",
		"CREATE TABLE IF NOT EXISTS history(id INTEGER PRIMARY KEY AUTOINCREMENT,incident TEXT REFERENCES incidents(id),unit TEXT,at TEXT NOT NULL,actor TEXT NOT NULL,action TEXT NOT NULL,detail TEXT NOT NULL)",
		"CREATE TABLE IF NOT EXISTS audit(at TEXT NOT NULL,actor TEXT NOT NULL,action TEXT NOT NULL,entity TEXT NOT NULL,ref TEXT NOT NULL,detail TEXT NOT NULL)",
		"CREATE INDEX IF NOT EXISTS incident_agency ON incidents(agency,state)", "CREATE INDEX IF NOT EXISTS history_incident ON history(incident,id)"} {
		a.x(s)
	}
}
func (a *App) seed(agency, profile string) {
	for _, c := range []struct {
		k, c, n string
		d       M
	}{
		{"nature", "ALARM", "Commercial alarm", M{"priority": "2", "reminder": "15"}}, {"nature", "DIST", "Disturbance", M{"priority": "2"}}, {"nature", "PROP", "Property check", M{"priority": "4"}}, {"nature", "MED", "Medical emergency", M{"priority": "1"}}, {"nature", "FIRE", "Fire alarm", M{"priority": "1"}}, {"nature", "ESC", "Safety escort", M{"priority": "3"}},
		{"status", "AV", "Available", M{"phase": "available", "color": "#43b58b"}}, {"status", "OD", "Off duty", M{"phase": "off", "color": "#8190a2"}}, {"status", "D", "Dispatched", M{"phase": "assigned", "color": "#e0aa50"}}, {"status", "ER", "En route", M{"phase": "enroute", "color": "#5b9feb"}}, {"status", "OS", "On scene", M{"phase": "onscene", "color": "#a88ae5"}}, {"status", "OOS", "Out of service", M{"phase": "unavailable", "color": "#d67878"}},
		{"unit_type", "PATROL", "Patrol", M{}}, {"unit_type", "SEC", "Security", M{}}, {"unit_type", "ENG", "Engine", M{}}, {"unit_type", "AMB", "Ambulance", M{}}, {"unit_type", "SUP", "Supervisor", M{}},
		{"disposition", "COMP", "Completed", M{}}, {"disposition", "CANC", "Cancelled", M{}}, {"disposition", "REF", "Referred", M{}}, {"disposition", "UNF", "Unfounded", M{}},
		{"event_type", "CFS", "Call for service", M{}}, {"event_type", "OI", "Officer initiated", M{}}, {"event_type", "INFO", "Information only", M{"mode": "info"}}, {"event_type", "ADMIN", "Administrative", M{}}, {"event_type", "SCHED", "Scheduled", M{"mode": "scheduled"}},
		{"command", "NE", "New event", M{"action": "new", "hint": "NE"}}, {"command", "DU", "Dispatch unit", M{"action": "dispatch", "hint": "DU, incident, unit"}}, {"command", "17", "En route", M{"action": "enroute", "hint": "17, unit"}}, {"command", "23", "Arrive", M{"action": "onscene", "hint": "23, unit"}}, {"command", "24", "Clear unit", M{"action": "clear", "hint": "24, unit"}}, {"command", "BD", "Business directory", M{"action": "business", "hint": "BD"}}, {"command", "AH", "Address history", M{"action": "search", "hint": "AH, address"}}, {"command", "OI", "Officer initiated", M{"action": "officer", "hint": "OI"}}, {"command", "CL", "Close event", M{"action": "close", "hint": "CL, incident, disposition"}}, {"command", "NOTE", "Add note", M{"action": "note", "hint": "NOTE, incident, text"}}, {"command", "AV", "Available", M{"action": "available", "hint": "AV, unit"}}, {"command", "OD", "Off duty", M{"action": "off", "hint": "OD, unit"}},
	} {
		a.x("INSERT INTO config VALUES(?,?,?,?,?,?,?)", id(), c.k, agency, c.c, c.n, "1", encode(c.d))
	}
	type starter struct{ code, name, priority string }
	var extra []starter
	switch profile {
	case "Fire":
		extra = []starter{{"STRUCT", "Structure fire", "1"}, {"SMOKE", "Smoke investigation", "2"}, {"RESCUE", "Rescue", "1"}, {"HAZ", "Hazardous condition", "2"}}
	case "EMS":
		extra = []starter{{"TRAN", "Scheduled transport", "4"}, {"INJ", "Injury", "2"}, {"SICK", "Sick person", "2"}, {"STBY", "Medical standby", "3"}}
	case "Police", "Company Police":
		extra = []starter{{"TRES", "Trespass", "2"}, {"STOP", "Traffic stop", "3"}, {"THEFT", "Theft", "3"}, {"WELF", "Welfare check", "2"}}
	case "Campus Police":
		extra = []starter{{"LOCK", "Lockout", "4"}, {"PARK", "Parking complaint", "4"}, {"WELF", "Welfare check", "2"}, {"LOST", "Lost property", "4"}}
	case "Private Security", "Enterprise":
		extra = []starter{{"TOUR", "Patrol tour", "4"}, {"ACCESS", "Access control", "3"}, {"TRES", "Trespass", "2"}, {"MAINT", "Maintenance referral", "4"}}
	}
	for _, v := range extra {
		a.x("INSERT INTO config VALUES(?,?,?,?,?,?,?)", id(), "nature", agency, v.code, v.name, "1", encode(M{"priority": v.priority}))
	}
}
func (a *App) user(token string) Row {
	s, ok := a.sessions[token]
	if !ok || time.Now().After(s.Expires) {
		delete(a.sessions, token)
		return nil
	}
	return a.one("SELECT id,username,name,role,agency,active FROM users WHERE id=? AND active='1'", s.User)
}
func has(u Row, roles ...string) bool {
	for _, r := range roles {
		if u["role"] == r {
			return true
		}
	}
	return false
}
func check(u Row, roles ...string) {
	if !has(u, roles...) {
		fail("Permission denied")
	}
}
func scope(u Row, agency string) {
	if u["agency"] != "*" && u["agency"] != agency {
		fail("Agency access denied")
	}
}
func (a *App) agency(u Row, m M) string {
	v := req(m, "agency")
	scope(u, v)
	if a.one("SELECT id FROM agencies WHERE id=? AND active='1'", v) == nil {
		fail("Agency is not active")
	}
	return v
}
func (a *App) config(agency, kind, code string) Row {
	r := a.one("SELECT * FROM config WHERE agency=? AND kind=? AND code=? AND active='1'", agency, kind, code)
	if r == nil {
		fail("Unknown active " + kind + ": " + code)
	}
	return r
}
func (a *App) configPhase(agency, phase string) string {
	for _, r := range a.q("SELECT * FROM config WHERE agency=? AND kind='status' AND active='1' ORDER BY code", agency) {
		if get(decode(r["data"]), "phase") == phase {
			return r["code"]
		}
	}
	fail("Configure an active status for " + phase)
	return ""
}
func (a *App) incident(u Row, ref string) Row {
	r := a.one("SELECT * FROM incidents WHERE id=? OR number=?", ref, ref)
	if r == nil {
		fail("Incident not found")
	}
	scope(u, r["agency"])
	if r["restricted"] == "1" && !has(u, "owner", "supervisor") {
		fail("Restricted incident")
	}
	return r
}
func (a *App) unit(u Row, agency, ref string) Row {
	r := a.one("SELECT * FROM units WHERE agency=? AND (id=? OR callsign=?) AND active='1'", agency, ref, ref)
	if r == nil {
		fail("Active unit not found")
	}
	scope(u, r["agency"])
	return r
}
func (a *App) hist(u Row, i, unit, act, detail string) {
	a.x("INSERT INTO history(incident,unit,at,actor,action,detail) VALUES(?,?,?,?,?,?)", i, unit, now(), u["username"], act, detail)
	a.x("UPDATE incidents SET updated=? WHERE id=?", now(), i)
	a.audit(u["username"], act, "incident", i, detail)
}
func (a *App) ops(u Row, m M) any {
	check(u, "owner", "dispatcher", "supervisor", "field")
	act := req(m, "action")
	if has(u, "field") && act != "note" {
		fail("Field role may add notes only")
	}
	if act == "create" {
		ag := a.agency(u, m)
		n := a.config(ag, "nature", req(m, "nature"))
		et := a.config(ag, "event_type", req(m, "eventtype"))
		priority := get(m, "priority")
		if priority == "" {
			priority = get(decode(n["data"]), "priority")
		}
		if !strings.Contains("12345", priority) || len(priority) != 1 {
			fail("Priority must be 1–5")
		}
		addr := req(m, "address")
		b := get(m, "business")
		if b != "" && a.one("SELECT id FROM businesses WHERE id=? AND agency=? AND active='1'", b, ag) == nil {
			fail("Invalid business")
		}
		st := "pending"
		mode := get(decode(et["data"]), "mode")
		if mode == "scheduled" {
			st = "scheduled"
			if _, e := time.Parse(time.RFC3339, req(m, "scheduled")); e != nil {
				fail("Invalid scheduled date")
			}
		}
		if mode == "info" {
			st = "closed"
		}
		if get(m, "draft") == "true" {
			st = "draft"
		}
		restricted := "0"
		if get(m, "restricted") == "true" {
			check(u, "owner", "supervisor")
			restricted = "1"
		}
		key := id()
		seq := a.one("SELECT value FROM settings WHERE key='sequence'")
		v := 0
		if seq != nil {
			v, _ = strconv.Atoi(seq["value"])
		}
		v++
		a.x("INSERT INTO settings VALUES('sequence',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", strconv.Itoa(v))
		num := fmt.Sprintf("%s-%06d", time.Now().Format("06"), v)
		extra, _ := m["extra"].(map[string]any)
		if extra == nil {
			extra = M{}
		}
		for _, f := range a.q("SELECT * FROM config WHERE agency=? AND kind='field' AND active='1'", ag) {
			d := decode(f["data"])
			v, exists := extra[f["code"]]
			if get(d, "required") == "true" && (!exists || v == nil || strings.TrimSpace(fmt.Sprint(v)) == "" || (get(d, "type") == "checkbox" && v == false)) {
				fail("Required field: " + f["name"])
			}
			if exists && get(d, "type") == "number" && fmt.Sprint(v) != "" {
				if _, err := strconv.ParseFloat(fmt.Sprint(v), 64); err != nil {
					fail("Invalid numeric field: " + f["name"])
				}
			}
		}
		a.x("INSERT INTO incidents VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)", key, num, ag, n["code"], priority, et["code"], b, addr, get(m, "location"), get(m, "zone"), get(m, "caller"), get(m, "phone"), get(m, "source"), get(m, "narrative"), st, "", now(), now(), u["username"], encode(extra), get(m, "scheduled"), restricted)
		a.hist(u, key, "", "Created", st)
		return M{"id": key, "number": num}
	}
	if act == "status" || act == "clear" || act == "enroute" || act == "onscene" || act == "available" || act == "off" {
		ag := a.agency(u, m)
		unit := a.unit(u, ag, req(m, "unit"))
		as := a.one("SELECT * FROM assignments WHERE unit=? AND cleared=''", unit["id"])
		if as != nil {
			a.incident(u, as["incident"])
		}
		code := get(m, "status")
		if act != "status" {
			phase := act
			if act == "clear" {
				phase = "available"
			}
			code = a.configPhase(ag, phase)
		}
		phase := get(decode(a.config(ag, "status", code)["data"]), "phase")
		if act == "clear" {
			if as == nil {
				fail("Unit has no active assignment")
			}
			a.x("UPDATE assignments SET cleared=? WHERE id=?", now(), as["id"])
			a.hist(u, as["incident"], unit["id"], "Unit cleared", unit["callsign"])
			if a.one("SELECT id FROM assignments WHERE incident=? AND cleared=''", as["incident"]) == nil {
				a.x("UPDATE incidents SET state='cleared' WHERE id=?", as["incident"])
			}
		} else {
			if as != nil && (phase == "available" || phase == "off" || phase == "unavailable") {
				fail("Clear unit from the incident first")
			}
			if as == nil && (phase == "assigned" || phase == "enroute" || phase == "onscene") {
				fail("Dispatch unit to an incident first")
			}
			if as != nil {
				a.hist(u, as["incident"], unit["id"], "Unit status", unit["callsign"]+" / "+code)
				if phase == "onscene" || phase == "enroute" {
					a.x("UPDATE incidents SET state='active' WHERE id=?", as["incident"])
				}
			}
		}
		a.x("UPDATE units SET status=?,updated=? WHERE id=?", code, now(), unit["id"])
		a.audit(u["username"], "Status", "unit", unit["id"], code)
		return M{"ok": true}
	}
	i := a.incident(u, req(m, "incident"))
	key := i["id"]
	if act != "reopen" && i["state"] == "closed" {
		fail("Reopen incident before editing")
	}
	switch act {
	case "dispatch":
		if i["state"] == "draft" || i["state"] == "scheduled" {
			fail("Send or activate the event first")
		}
		unit := a.unit(u, i["agency"], req(m, "unit"))
		if a.one("SELECT id FROM assignments WHERE unit=? AND cleared=''", unit["id"]) != nil {
			fail("Unit already assigned")
		}
		if get(decode(a.config(i["agency"], "status", unit["status"])["data"]), "phase") != "available" {
			fail("Unit is not available")
		}
		p := "0"
		if a.one("SELECT id FROM assignments WHERE incident=? AND cleared=''", key) == nil {
			p = "1"
		}
		a.x("INSERT INTO assignments VALUES(?,?,?,?,?,?)", id(), key, unit["id"], now(), "", p)
		a.x("UPDATE units SET status=?,updated=? WHERE id=?", a.configPhase(i["agency"], "assigned"), now(), unit["id"])
		if i["state"] != "active" {
			a.x("UPDATE incidents SET state='dispatched' WHERE id=?", key)
		}
		a.hist(u, key, unit["id"], "Dispatched", unit["callsign"])
	case "note":
		a.hist(u, key, "", "Note", req(m, "text"))
	case "send":
		if i["state"] != "draft" && i["state"] != "scheduled" {
			fail("Only draft or scheduled incidents can be sent")
		}
		a.x("UPDATE incidents SET state='pending' WHERE id=?", key)
		a.hist(u, key, "", "Sent", "Pending dispatch")
	case "close":
		if a.one("SELECT id FROM assignments WHERE incident=? AND cleared=''", key) != nil {
			fail("Clear all assigned units first")
		}
		d := a.config(i["agency"], "disposition", req(m, "disposition"))
		a.x("UPDATE incidents SET state='closed',disposition=? WHERE id=?", d["code"], key)
		a.hist(u, key, "", "Closed", d["name"])
	case "reopen":
		if i["state"] != "closed" {
			fail("Only closed incidents can be reopened")
		}
		a.x("UPDATE incidents SET state='pending',disposition='' WHERE id=?", key)
		a.hist(u, key, "", "Reopened", "")
	case "edit":
		if req(m, "updated") != i["updated"] {
			fail("Incident changed; reopen it before saving")
		}
		n := a.config(i["agency"], "nature", req(m, "nature"))
		p := req(m, "priority")
		if len(p) != 1 || !strings.Contains("12345", p) {
			fail("Invalid priority")
		}
		a.x("UPDATE incidents SET nature=?,priority=?,address=?,location=?,zone=?,caller=?,phone=?,narrative=? WHERE id=?", n["code"], p, req(m, "address"), get(m, "location"), get(m, "zone"), get(m, "caller"), get(m, "phone"), get(m, "narrative"), key)
		a.hist(u, key, "", "Edited", "Incident fields updated")
	default:
		fail("Unknown operation")
	}
	return M{"ok": true}
}
func (a *App) admin(u Row, m M) any {
	check(u, "owner", "admin")
	kind := req(m, "kind")
	key := get(m, "id")
	if key == "" {
		key = id()
	}
	active := get(m, "active")
	if active == "" {
		active = "1"
	}
	if active != "0" && active != "1" {
		fail("Invalid active flag")
	}
	switch kind {
	case "agency":
		check(u, "owner")
		n := req(m, "name")
		p := req(m, "profile")
		old := a.one("SELECT * FROM agencies WHERE id=?", key)
		a.x("INSERT INTO agencies VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,profile=excluded.profile,active=excluded.active", key, n, p, active)
		if old == nil {
			a.seed(key, p)
		}
	case "user":
		check(u, "owner")
		name := req(m, "name")
		login := req(m, "username")
		role := req(m, "role")
		if !strings.Contains("|owner|admin|dispatcher|supervisor|field|", "|"+role+"|") {
			fail("Invalid role")
		}
		ag := req(m, "agency")
		if role == "owner" && ag != "*" {
			fail("Owner accounts require all-agency scope")
		}
		if ag != "*" && a.one("SELECT id FROM agencies WHERE id=?", ag) == nil {
			fail("Unknown agency")
		}
		if key == u["id"] && (role != "owner" || active != "1" || ag != "*") {
			fail("Cannot lock out current owner")
		}
		old := a.one("SELECT * FROM users WHERE id=?", key)
		salt, h := "", ""
		if old != nil {
			salt, h = old["salt"], old["hash"]
		}
		p := get(m, "password")
		if p != "" || old == nil {
			if len(p) < 12 {
				fail("Password must be at least 12 characters")
			}
			salt = id()
			h = hash(p, salt)
		}
		a.x("INSERT INTO users VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET username=excluded.username,name=excluded.name,role=excluded.role,agency=excluded.agency,salt=excluded.salt,hash=excluded.hash,active=excluded.active", key, login, name, role, ag, salt, h, active)
		for token, s := range a.sessions {
			if s.User == key && key != u["id"] {
				delete(a.sessions, token)
			}
		}
	case "business":
		ag := a.agency(u, m)
		old := a.one("SELECT agency FROM businesses WHERE id=?", key)
		if old != nil && old["agency"] != ag {
			fail("Cannot move business between agencies")
		}
		a.x("INSERT INTO businesses VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,address=excluded.address,aliases=excluded.aliases,zone=excluded.zone,notes=excluded.notes,active=excluded.active", key, ag, req(m, "name"), req(m, "address"), get(m, "aliases"), get(m, "zone"), get(m, "notes"), active)
	case "contact":
		b := req(m, "business")
		r := a.one("SELECT agency FROM businesses WHERE id=?", b)
		if r == nil {
			fail("Unknown business")
		}
		scope(u, r["agency"])
		old := a.one("SELECT business FROM contacts WHERE id=?", key)
		if old != nil && old["business"] != b {
			fail("Cannot move contact")
		}
		a.x("INSERT INTO contacts VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET name=excluded.name,role=excluded.role,phone=excluded.phone,email=excluded.email", key, b, req(m, "name"), get(m, "role"), get(m, "phone"), get(m, "email"))
	case "unit":
		ag := a.agency(u, m)
		old := a.one("SELECT * FROM units WHERE id=?", key)
		if old != nil && old["agency"] != ag {
			fail("Cannot move unit")
		}
		typ := a.config(ag, "unit_type", req(m, "type"))
		status := a.configPhase(ag, "off")
		if old != nil {
			status = old["status"]
		}
		if active == "0" && a.one("SELECT id FROM assignments WHERE unit=? AND cleared=''", key) != nil {
			fail("Clear unit before disabling")
		}
		a.x("INSERT INTO units VALUES(?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET callsign=excluded.callsign,type=excluded.type,personnel=excluded.personnel,location=excluded.location,active=excluded.active", key, ag, req(m, "callsign"), typ["code"], get(m, "personnel"), get(m, "location"), status, now(), active)
	case "nature", "status", "unit_type", "disposition", "event_type", "command", "zone", "field", "response_plan", "notification", "view":
		ag := a.agency(u, m)
		code := strings.ToUpper(req(m, "code"))
		if strings.ContainsAny(code, ",\r\n") || len(code) > 40 {
			fail("Invalid code")
		}
		data, ok := m["data"].(map[string]any)
		if !ok {
			data = M{}
		}
		old := a.one("SELECT * FROM config WHERE id=?", key)
		if old != nil && (old["agency"] != ag || old["kind"] != kind) {
			fail("Cannot move code between agencies or types")
		}
		if kind == "status" {
			phase := req(data, "phase")
			if !strings.Contains("|available|off|assigned|enroute|onscene|unavailable|", "|"+phase+"|") {
				fail("Invalid status phase")
			}
			if old != nil && (old["code"] != code || active == "0" || get(decode(old["data"]), "phase") != phase) && a.one("SELECT id FROM units WHERE agency=? AND status=?", ag, old["code"]) != nil {
				fail("Status currently used by units")
			}
		}
		if kind == "command" {
			act := req(data, "action")
			if !strings.Contains("|new|officer|dispatch|enroute|onscene|clear|business|search|close|note|available|off|", "|"+act+"|") {
				fail("Unsupported command procedure")
			}
		}
		if kind == "nature" {
			p := req(data, "priority")
			if len(p) != 1 || !strings.Contains("12345", p) {
				fail("Invalid default priority")
			}
		}
		if kind == "field" && !strings.Contains("|text|number|date|checkbox|", "|"+req(data, "type")+"|") {
			fail("Invalid custom field type")
		}
		a.x("INSERT INTO config VALUES(?,?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET code=excluded.code,name=excluded.name,active=excluded.active,data=excluded.data", key, kind, ag, code, req(m, "name"), active, encode(data))
	default:
		fail("Unknown configuration type")
	}
	a.audit(u["username"], "Save", kind, key, "Configuration saved")
	return M{"id": key}
}
func (a *App) snapshot(u Row) M {
	ag := u["agency"]
	where := "(?='*' OR agency=?)"
	r := M{"user": u, "agencies": a.q("SELECT * FROM agencies WHERE (?='*' OR id=?) ORDER BY name", ag, ag), "config": a.q("SELECT * FROM config WHERE "+where+" ORDER BY kind,name", ag, ag), "businesses": a.q("SELECT * FROM businesses WHERE "+where+" ORDER BY name", ag, ag), "contacts": a.q("SELECT contacts.* FROM contacts JOIN businesses ON business=businesses.id WHERE (?='*' OR businesses.agency=?) ORDER BY contacts.name", ag, ag), "units": a.q("SELECT * FROM units WHERE "+where+" ORDER BY callsign", ag, ag)}
	if has(u, "owner") {
		r["users"] = a.q("SELECT id,username,name,role,agency,active FROM users ORDER BY username")
		r["audit"] = a.q("SELECT * FROM audit ORDER BY rowid DESC LIMIT 300")
	}
	if !has(u, "admin") {
		restriction := " AND restricted='0'"
		if has(u, "owner", "supervisor") {
			restriction = ""
		}
		r["incidents"] = a.q("SELECT * FROM incidents WHERE "+where+restriction+" ORDER BY created DESC", ag, ag)
		r["assignments"] = a.q("SELECT assignments.* FROM assignments JOIN incidents ON incidents.id=incident WHERE (?='*' OR incidents.agency=?)"+restriction, ag, ag)
	}
	return r
}
