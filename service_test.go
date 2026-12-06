package main

import (
	"path/filepath"
	"testing"
)

func TestNativeService(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	a, e := openApp(dir)
	if e != nil {
		t.Fatal(e)
	}
	token := ""
	call := func(path string, m M) any {
		t.Helper()
		v, e := a.call(&token, path, m)
		if e != nil {
			t.Fatal(path, e)
		}
		return v
	}
	denied := func(path string, m M) {
		t.Helper()
		if _, e := a.call(&token, path, m); e == nil {
			t.Fatal("expected denial", path)
		}
	}
	call("setup", M{"name": "Test Owner", "username": "owner", "password": "Testing!12345", "agency": "Test Company", "profile": "Company Police"})
	s := call("snapshot", M{}).(M)
	ag := s["agencies"].([]Row)[0]["id"]
	admin := func(kind string, m M) string {
		m["kind"] = kind
		m["agency"] = ag
		return call("admin", m).(M)["id"].(string)
	}
	oper := func(action string, m M) any { m["agency"] = ag; m["action"] = action; return call("ops", m) }
	b := admin("business", M{"name": "Example Mall", "address": "100 Sample Road", "aliases": "Mall"})
	admin("contact", M{"business": b, "name": "Test Manager", "role": "Manager"})
	u := admin("unit", M{"callsign": "101", "type": "PATROL"})
	oper("available", M{"unit": u})
	admin("nature", M{"code": "TEST", "name": "Test Nature", "data": map[string]any{"priority": "2"}})
	admin("command", M{"code": "ZZ", "name": "Test status", "data": map[string]any{"action": "enroute"}})
	i := oper("create", M{"nature": "TEST", "eventtype": "CFS", "address": "100 Sample Road", "business": b}).(M)["id"].(string)
	oper("dispatch", M{"incident": i, "unit": u})
	denied("ops", M{"agency": ag, "action": "close", "incident": i, "disposition": "COMP"})
	oper("enroute", M{"unit": u})
	oper("onscene", M{"unit": u})
	oper("note", M{"incident": i, "text": "Test note"})
	oper("clear", M{"unit": u})
	oper("close", M{"incident": i, "disposition": "COMP"})
	if len(call("history", M{"id": i}).([]Row)) < 7 {
		t.Fatal("missing history")
	}
	oper("reopen", M{"incident": i})
	s = call("snapshot", M{}).(M)
	old := s["incidents"].([]Row)[0]["updated"]
	oper("note", M{"incident": i, "text": "Another note"})
	denied("ops", M{"action": "edit", "agency": ag, "incident": i, "updated": old, "nature": "TEST", "priority": "2", "address": "x"})
	ag2 := admin("agency", M{"name": "Other", "profile": "Fire"})
	call("admin", M{"kind": "user", "name": "Dispatcher", "username": "dispatch", "password": "Testing!12345", "role": "dispatcher", "agency": ag2})
	call("logout", M{})
	call("login", M{"username": "dispatch", "password": "Testing!12345"})
	if len(call("snapshot", M{}).(M)["incidents"].([]Row)) != 0 {
		t.Fatal("partition leak")
	}
	denied("history", M{"id": i})
	denied("admin", M{"kind": "unit", "agency": ag2, "callsign": "x", "type": "PATROL"})
	a.db.close()
	a, e = openApp(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.close()
	token = ""
	call("login", M{"username": "owner", "password": "Testing!12345"})
	if len(call("snapshot", M{}).(M)["incidents"].([]Row)) != 1 {
		t.Fatal("not persisted")
	}
	t.Log("setup, configuration, contacts, units, custom commands, incident lifecycle, history, stale updates, partitioning, permission denials, restart persistence passed")
}
