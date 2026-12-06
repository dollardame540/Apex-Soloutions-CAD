package main

import (
	"crypto/subtle"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func openApp(dir string) (a *App, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
			if a != nil {
				a.db.close()
				a = nil
			}
		}
	}()
	if err = os.MkdirAll(dir, 0700); err != nil {
		return
	}
	d, e := openDB(filepath.Join(dir, "apex.db"))
	if e != nil {
		return nil, e
	}
	a = &App{db: d, sessions: map[string]Session{}, attempts: map[string]int{}, blocked: map[string]time.Time{}, data: dir}
	a.init()
	return
}
func (a *App) call(token *string, path string, m M) (result any, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	defer func() {
		if p := recover(); p != nil {
			_, _ = a.db.run("ROLLBACK")
			err = fmt.Errorf("%v", p)
		}
	}()
	if path == "setup" {
		if a.one("SELECT id FROM users LIMIT 1") != nil {
			fail("Setup already completed")
		}
		name := req(m, "name")
		login := req(m, "username")
		p := req(m, "password")
		if len(p) < 12 {
			fail("Password must be at least 12 characters")
		}
		ag, uid, salt := id(), id(), id()
		a.x("BEGIN IMMEDIATE")
		a.x("INSERT INTO agencies VALUES(?,?,?,?)", ag, req(m, "agency"), req(m, "profile"), "1")
		a.seed(ag, get(m, "profile"))
		a.x("INSERT INTO users VALUES(?,?,?,?,?,?,?,?)", uid, login, name, "owner", "*", salt, hash(p, salt), "1")
		a.audit(login, "Setup", "agency", ag, "Initial administrator created")
		a.x("COMMIT")
		path = "login"
	}
	if path == "login" {
		login := strings.ToLower(req(m, "username"))
		if time.Now().Before(a.blocked[login]) {
			fail("Too many attempts; try again in 60 seconds")
		}
		row := a.one("SELECT * FROM users WHERE username=? AND active='1'", login)
		salt := "00000000000000000000000000000000"
		if row != nil {
			salt = row["salt"]
		}
		h := hash(get(m, "password"), salt)
		if row == nil || subtle.ConstantTimeCompare([]byte(h), []byte(row["hash"])) != 1 {
			a.attempts[login]++
			if a.attempts[login] >= 5 {
				a.blocked[login] = time.Now().Add(time.Minute)
				a.attempts[login] = 0
			}
			fail("Invalid username or password")
		}
		delete(a.attempts, login)
		delete(a.blocked, login)
		delete(a.sessions, *token)
		*token = id() + id()
		a.sessions[*token] = Session{row["id"], time.Now().Add(8 * time.Hour)}
		a.audit(row["username"], "Login", "user", row["id"], "")
		return M{"ok": true}, nil
	}
	u := a.user(*token)
	if path == "session" {
		return M{"setup": a.one("SELECT id FROM users LIMIT 1") == nil, "user": u}, nil
	}
	if u == nil {
		fail("Sign in required")
	}
	switch path {
	case "logout":
		delete(a.sessions, *token)
		*token = ""
		return M{"ok": true}, nil
	case "snapshot":
		return a.snapshot(u), nil
	case "history":
		check(u, "owner", "dispatcher", "supervisor", "field")
		i := a.incident(u, req(m, "id"))
		return a.q("SELECT * FROM history WHERE incident=? ORDER BY id", i["id"]), nil
	case "admin", "ops":
		a.x("BEGIN IMMEDIATE")
		if path == "admin" {
			result = a.admin(u, m)
		} else {
			result = a.ops(u, m)
		}
		a.x("COMMIT")
		return result, nil
	}
	fail("Unknown operation")
	return nil, nil
}
