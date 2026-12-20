package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const id = "01234567-1234-1234-1234-123456789012"
const other = "01234567-1234-1234-1234-123456789013"

func server(t *testing.T, h http.HandlerFunc) *client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return newClient(srv.URL)
}
func rejects(t *testing.T, want string, f func()) {
	t.Helper()
	defer func() {
		if p := recover(); p == nil || !strings.Contains(fmt.Sprint(p), want) {
			t.Fatalf("ожидали %q, получили %v", want, p)
		}
	}()
	f()
}
func TestLoginRefreshAndResume(t *testing.T) {
	calls := 0
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/guard/login":
			var payload Obj
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["remember"] != true || payload["auth_login"] != "demo" || payload["password"] != "test-only" {
				t.Error("параметры входа")
			}
			http.SetCookie(w, &http.Cookie{Name: "token", Value: "first", Path: "/"})
		case "/api/auth":
			if _, e := r.Cookie("token"); e != nil {
				t.Error(e)
			}
			fmt.Fprint(w, enc(Obj{"userId": id}))
		case "/guard/cookie":
			http.SetCookie(w, &http.Cookie{Name: "token", Value: "renewed", Path: "/"})
		case "/test":
			calls++
			cookie, _ := r.Cookie("token")
			if cookie == nil || cookie.Value != "renewed" {
				http.Error(w, "need token refresh", 401)
				return
			}
			fmt.Fprint(w, "{}")
		case "/write":
			calls++
			w.Header().Set("Token-Refresh-Required", "true")
			fmt.Fprint(w, "{}")
		case "/denied":
			http.Error(w, "denied", 401)
		default:
			t.Error(r.URL.Path)
		}
	})
	if c.login("demo", "test-only")["userId"] != id {
		t.Fatal("нет пользователя")
	}
	var stored string
	c.save = func(s string) { stored = s }
	c.persist()
	next := newClient(c.base)
	next.load(stored)
	next.save = c.save
	next.get("/test")
	next.api("POST", "/write", Obj{})
	if calls != 3 {
		t.Fatal(calls)
	}
	last := newClient(c.base)
	last.load(stored)
	if last.cookies["token"].Value != "renewed" {
		t.Fatal("старая сессия")
	}
	rejects(t, "сессия", func() { last.get("/denied") })
}
func TestTicket(t *testing.T) {
	link := host + "/" + ns + "/issue(p:item/" + ns + "/issue/" + id + ")"
	if reference(link) != id || reference("12") != "TEAM-12" || reference("team-12") != "TEAM-12" {
		t.Fatal("идентификатор")
	}
	rejects(t, "ссылка", func() { reference("https://example.com/" + id) })
	rejects(t, "номер", func() { reference("12 or 1") })
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case issue:
			fmt.Fprint(w, `{"fields":[{"code":"title","view":{"name":"Тема"}},{"code":"docs","type":"FILE"}]}`)
		case issue + "/items/list":
			fmt.Fprintf(w, `{"result":[{"__index":123},{"__index":12,"__id":"%s"}],"total":2}`, id)
		case issue + "/items/" + id:
			fmt.Fprintf(w, `{"__id":"%s","docs":["%s"]}`, id, id)
		case "/api/feed/targets/" + ns + "/issue/" + id + "/messages":
			if r.URL.Query().Get("offset") == "0" {
				fmt.Fprintf(w, `{"result":[{"comments":[{"body":"тест","files":[{"__id":"%s","originalName":"../../test.txt"}]}]}],"hasMore":true}`, other)
			} else {
				fmt.Fprint(w, `{"result":[{}],"hasMore":false}`)
			}
		case "/api/disk/files/" + id:
			fmt.Fprint(w, `{"originalName":"doc.txt"}`)
		case "/api/diskauth/files/download/attachment/" + id, "/api/diskauth/files/download/attachment/" + other:
			fmt.Fprint(w, "text")
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	})
	dir := t.TempDir()
	result := c.read("12", true, true, dir)
	if len(arr(result["messages"])) != 2 || enc(result["ticket"]) != enc(c.ticket(link)) {
		t.Fatal(result)
	}
	for _, name := range []string{id + "-doc.txt", other + "-test.txt"} {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil || string(b) != "text" {
			t.Fatal(e)
		}
	}
	rejects(t, "file exists", func() { c.download(id, "doc.txt", dir) })
}
func TestFilter(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/settings/user" {
			t.Error(r.URL.Path)
		}
		fmt.Fprintf(w, `{"customFilters":{"%s.issue":[{"__id":"1","name":"Мои","directory":"00000000-0000-0000-0000-000000000000","values":{"dev":{"func":"currentUserId"}}}]},"application:%s.issue:settings.defaultFilters":"1"}`, ns, ns)
	})
	filters := c.filters(decode(`{"filters":[{"__id":"2","name":"Общий","conditionsQuery":"{\"tf\":{\"a\":1}}"}]}`))
	if enc(saved(filters, "@default")) != enc(saved(filters, "Мои")) || enc(saved(filters, "2")) != `{"tf":{"a":1}}` {
		t.Fatal(filters)
	}
	rejects(t, "совпадений", func() { saved(append(filters, filters[0]), "Общий") })
	rejects(t, "интерфейс", func() { saved([]any{Obj{"name": "x", "handlerCode": "script"}}, "x") })
}
func TestWrites(t *testing.T) {
	writes := 0
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case issue:
			fmt.Fprint(w, `{"fields":[{"code":"s","view":{"name":"Спринты"}},{"code":"dev","view":{"name":"Разработчик"}},{"code":"a","view":{"name":"Назначена на"}},{"code":"t","view":{"name":"Тема"}}]}`)
		case issue + "/items/" + id:
			if r.Method == "PUT" {
				writes++
				b, _ := io.ReadAll(r.Body)
				if string(b) != enc(Obj{"s": []string{id, other}}) {
					t.Error(string(b))
				}
			}
			fmt.Fprintf(w, `{"__id":"%s","s":["%s"]}`, id, id)
		case issue + "/items":
			writes++
			b, _ := io.ReadAll(r.Body)
			if string(b) != `{"payload":{"t":"Тест"}}` {
				t.Error(string(b))
			}
			fmt.Fprint(w, "{}")
		default:
			t.Error(r.URL.Path)
		}
	})
	preview := c.write("assign", id, options{developer: id, assignee: other})
	if writes != 0 || enc(preview["changes"]) != enc(Obj{"a": []string{other}, "dev": []string{id}}) {
		t.Fatal(preview)
	}
	c.write("sprint", id, options{sprint: id, apply: true})
	c.write("sprint", id, options{sprint: other, apply: true})
	c.write("create", "", options{title: "Тест", apply: true})
	if writes != 2 {
		t.Fatal(writes)
	}
	rejects(t, "служебное", func() { c.write("edit", id, options{data: `{"__id":1}`, apply: true}) })
}
func TestUpdate(t *testing.T) {
	if !newer("v1.10.0", "v1.9.9") || newer("v0.9.1", "v1.0.0") || newer("v2.0.0-rc", "v1.0.0") || newer("v1.2.3", "dev") {
		t.Fatal("сравнение версий")
	}
	if p := os.Getenv("ELMA_TEAM_TEST_BUILD"); p != "" {
		verifyBuild(p, "v1.0.0")
		rejects(t, "сборки", func() { verifyBuild(p, "v2.0.0") })
	}
}

func TestBrowserLogin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/auth" || r.Header.Get("Cookie") != "token=fake" {
			t.Error("некорректная проверка сессии")
		}
		fmt.Fprint(w, enc(Obj{"userId": id}))
	}))
	defer srv.Close()
	c := newClient(srv.URL)
	c.http.Transport = srv.Client().Transport
	rejects(t, "не завершён", func() { c.acceptBrowserLogin([]byte(`{"other":"test"}`)) })
	if c.acceptBrowserLogin([]byte(`{"token":"fake","other":"test"}`))["userId"] != id || len(c.cookies) != 1 {
		t.Fatal("неверная сессия")
	}
	_, _, opts := parse([]string{"login", "--browser"})
	if !opts.browser {
		t.Fatal("не выбран вход через браузер")
	}
}

func TestCurrentSprint(t *testing.T) {
	item := Obj{"__id": id, "nachalo": "2026-01-01T00:00:00Z", "konec": "2026-01-07T00:00:00Z"}
	if currentSprint([]any{item}, "2026-01-07")["__id"] != id {
		t.Fatal("последний день")
	}
	rejects(t, "совпадений 2", func() { currentSprint([]any{item, item}, "2026-01-03") })
	rejects(t, "совпадений 0", func() { currentSprint([]any{item}, "2026-01-08") })
}

func TestRejectUpdate(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "elma-team")
	check(os.WriteFile(exe, []byte("old"), 0700))
	t.Setenv("PATH", dir)
	rejects(t, "контрольная сумма", func() { installRelease(exe, "v1.0.0", "sha256:bad", strings.NewReader("new")) })
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte("new")))
	rejects(t, "происхождение", func() { installRelease(exe, "v1.0.0", digest, strings.NewReader("new")) })
	original, e := os.ReadFile(exe)
	check(e)
	files, e := os.ReadDir(dir)
	check(e)
	if string(original) != "old" || len(files) != 1 {
		t.Fatal("не сохранён исходный файл")
	}
}

func TestRequired(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != issue {
			t.Error("незапланированная запись")
		}
		fmt.Fprint(w, `{"fields":[{"code":"area","required":true,"view":{"name":"Зона ответственности"}},{"code":"tip","required":true,"view":{"name":"Тип"},"data":{"enumItems":[{"name":"Фича","code":"feature"}]}}]}`)
	})
	o := options{kind: "feature", apply: true}
	rejects(t, "area", func() { c.write("create", "", o) })
	o.apply = false
	o.zone = id
	if p := c.write("create", "", o); enc(p["missing"]) != "[]" || !strings.Contains(enc(p["changes"]), "Фича") {
		t.Fatal(p)
	}
}
