package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const host = "https://team.s-elma365.ru"
const ns = "razrabotka_quickbpm_io"
const issue = "/api/apps/" + ns + "/issue"

type Obj = map[string]any

func obj(v any) Obj    { o, _ := v.(Obj); return o }
func arr(v any) []any  { a, _ := v.([]any); return a }
func str(v any) string { s, _ := v.(string); return s }
func enc(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}
func fail(s string, args ...any) { panic(fmt.Errorf(s, args...)) }
func check(e error) {
	if e != nil {
		panic(e)
	}
}

// Секрет передаётся по stdin, чтобы он не попал в аргументы процесса.
func vault(op, data string) string {
	var cmd *exec.Cmd
	const name = "elma-team.team.s-elma365.ru"
	if runtime.GOOS == "darwin" {
		switch op {
		case "get":
			cmd = exec.Command("/usr/bin/security", "find-generic-password", "-a", "session", "-s", name, "-w")
		case "delete":
			cmd = exec.Command("/usr/bin/security", "delete-generic-password", "-a", "session", "-s", name)
		case "set":
			cmd = exec.Command("/usr/bin/security", "-i")
			cmd.Stdin = strings.NewReader("add-generic-password -U -a session -s " + name + " -w " + data + "\n")
		}
	} else {
		args := []string{"application", name}
		switch op {
		case "get":
			cmd = exec.Command("secret-tool", append([]string{"lookup"}, args...)...)
		case "delete":
			cmd = exec.Command("secret-tool", append([]string{"clear"}, args...)...)
		case "set":
			cmd = exec.Command("secret-tool", append([]string{"store", "--label=ELMA Team"}, args...)...)
			cmd.Stdin = strings.NewReader(data)
		}
	}
	b, e := cmd.Output()
	if e != nil {
		fail("хранилище сессии (%s) недоступно или сессии нет. Проверьте Keychain/secret-tool и выполните elma-team login", op)
	}
	if op == "set" && vault("get", "") != data {
		fail("хранилище не подтвердило запись сессии")
	}
	return strings.TrimSpace(string(b))
}

type client struct {
	base    string
	http    *http.Client
	cookies map[string]*http.Cookie
	save    func(string)
}

func newClient(base string) *client {
	jar, e := cookiejar.New(nil)
	check(e)
	return &client{base: base, http: &http.Client{Timeout: 60 * time.Second, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, cookies: map[string]*http.Cookie{}}
}
func (c *client) load(s string) {
	raw, e := base64.RawURLEncoding.DecodeString(s)
	check(e)
	check(json.Unmarshal(raw, &c.cookies))
	u, e := url.Parse(c.base)
	check(e)
	for _, v := range c.cookies {
		c.http.Jar.SetCookies(u, []*http.Cookie{v})
	}
}
func (c *client) persist() {
	if c.save != nil {
		c.save(base64.RawURLEncoding.EncodeToString([]byte(enc(c.cookies))))
	}
}
func (c *client) request(method, path string, data any, retry bool) *http.Response {
	var body io.Reader
	if data != nil {
		body = strings.NewReader(enc(data))
	}
	r, e := http.NewRequest(method, c.base+path, body)
	check(e)
	if data != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	res, e := c.http.Do(r)
	if e != nil {
		fail("%s %s: ошибка сети, проверьте результат записи перед повтором", method, r.URL.Path)
	}
	if cookies := res.Cookies(); len(cookies) > 0 {
		func() {
			defer func() {
				if p := recover(); p != nil {
					res.Body.Close()
					panic(p)
				}
			}()
			for _, v := range cookies {
				if v.Name != "token" && v.Name != "vtoken" {
					continue
				}
				if v.Path == "" {
					v.Path = "/"
				}
				if v.MaxAge > 0 {
					v.Expires = time.Now().Add(time.Duration(v.MaxAge) * time.Second)
					v.MaxAge = 0
				}
				v.Raw = ""
				v.Unparsed = nil
				if v.MaxAge < 0 || v.Value == "" {
					delete(c.cookies, v.Name)
				} else {
					c.cookies[v.Name] = v
				}
			}
			c.persist()
		}()
	}
	if res.StatusCode == 302 && strings.HasPrefix(path, "/api/diskauth/files/download/") {
		return res
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 16384))
		res.Body.Close()
		if retry && res.StatusCode == 401 && bytes.Contains(b, []byte("need token refresh")) {
			c.refresh()
			return c.request(method, path, data, false)
		}
		if res.StatusCode == 401 {
			fail("сессия недействительна или неверные данные входа. Выполните elma-team login")
		}
		fail("%s %s: HTTP %d", method, r.URL.Path, res.StatusCode)
	}
	if retry && res.Header.Get("Token-Refresh-Required") == "true" {
		func() {
			defer func() {
				if recover() != nil {
					fmt.Fprintln(os.Stderr, "Не удалось обновить сессию. Проверьте auth status перед следующей командой.")
				}
			}()
			c.refresh()
		}()
	}
	return res
}
func (c *client) refresh() { c.request("GET", "/guard/cookie", nil, false).Body.Close() }
func (c *client) api(method, path string, data any) Obj {
	res := c.request(method, path, data, true)
	defer res.Body.Close()
	var out Obj
	d := json.NewDecoder(res.Body)
	d.UseNumber()
	if e := d.Decode(&out); errors.Is(e, io.EOF) && method != "GET" {
		return Obj{"ok": true}
	} else if e != nil || out == nil {
		fail("ожидался JSON от %s", path)
	}
	return out
}
func (c *client) get(p string) Obj { return c.api("GET", p, nil) }
func (c *client) login(login, password string) Obj {
	res := c.request("POST", "/guard/login", Obj{"auth_login": login, "password": password, "remember": true}, false)
	res.Body.Close()
	if res.StatusCode == 201 {
		fail("Team требует второй фактор, сессия не сохранена")
	}
	if len(c.cookies) == 0 {
		fail("сервер не выдал cookie")
	}
	return c.confirmLogin()
}
func (c *client) confirmLogin() Obj {
	claims := c.get("/api/auth")
	if !uuid.MatchString(str(claims["userId"])) {
		fail("Team не подтвердил пользователя")
	}
	return claims
}
