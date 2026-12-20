package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

func (c *client) feed(id string) []any {
	rows := []any{}
	for {
		path := fmt.Sprintf("/api/feed/targets/%s/issue/%s/messages?offset=%d&limit=50", ns, id, len(rows))
		r := c.get(path)
		batch := arr(r["result"])
		if _, ok := r["result"]; !ok {
			fail("нет данных ленты")
		}
		rows = append(rows, batch...)
		if r["hasMore"] != true {
			return rows
		}
		if len(batch) == 0 {
			fail("сервер вернул неполную ленту")
		}
	}
}
func attachments(schema, ticket Obj, messages []any) map[string]string {
	files := map[string]string{}
	add := func(values []any) {
		for _, v := range values {
			id := str(v)
			name := ""
			if f := obj(v); f != nil {
				id = str(f["__id"])
				name = str(f["originalName"])
				if name == "" {
					name = str(f["__name"])
				}
			}
			if !uuid.MatchString(id) {
				fail("неизвестный формат ссылки на файл")
			}
			if name != "" || files[id] == "" {
				files[id] = name
			}
		}
	}
	for _, v := range arr(schema["fields"]) {
		f := obj(v)
		if f["type"] == "FILE" || f["type"] == "IMAGE" {
			add(arr(ticket[str(f["code"])]))
		}
	}
	for _, v := range messages {
		m := obj(v)
		add(arr(m["files"]))
		for _, comment := range arr(m["comments"]) {
			add(arr(obj(comment)["files"]))
		}
	}
	return files
}
func (c *client) download(id, name, dir string) string {
	if !uuid.MatchString(id) {
		fail("некорректный ID файла")
	}
	if name == "" {
		meta := c.get("/api/disk/files/" + id)
		name = str(meta["originalName"])
		if name == "" {
			name = str(meta["__name"])
		}
	}
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || name == "." || name == "/" {
		name = "attachment"
	}
	dest := filepath.Join(dir, id+"-"+name)
	res := c.request("GET", "/api/diskauth/files/download/attachment/"+id, nil, true)
	defer res.Body.Close()
	if res.StatusCode == 302 {
		target, e := res.Location()
		if e != nil || target.Scheme != "https" || target.User != nil {
			fail("недопустимый адрес файла")
		}
		res.Body.Close()
		// Подписанная ссылка хранилища не должна получать cookie Team.
		storage := http.Client{Timeout: 10 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, e = storage.Get(target.String())
		if e != nil {
			fail("ошибка загрузки файла %s", id)
		}
		defer res.Body.Close()
	}
	if res.StatusCode != 200 {
		fail("скачивание %s: нужен прямой ответ сервера", id)
	}
	check(os.MkdirAll(dir, 0700))
	f, e := os.CreateTemp(dir, ".download-*")
	check(e)
	defer os.Remove(f.Name())
	defer f.Close()
	_, e = io.Copy(f, res.Body)
	check(e)
	check(f.Close())
	check(os.Link(f.Name(), dest))
	return dest
}
func (c *client) read(ref string, comments, files bool, dir string) Obj {
	t := c.ticket(ref)
	out := Obj{"ticket": t}
	if comments || files || dir != "" {
		messages := c.feed(str(t["__id"]))
		out["messages"] = messages
		if files || dir != "" {
			refs := attachments(c.get(issue), t, messages)
			out["files"] = refs
			if dir != "" {
				for id, name := range refs {
					refs[id] = c.download(id, name, dir)
				}
			}
		}
	}
	return out
}
func (c *client) user(s string) string {
	if uuid.MatchString(s) {
		return s
	}
	if s == "me" {
		id := str(c.get("/api/auth")["userId"])
		if !uuid.MatchString(id) {
			fail("нет ID пользователя")
		}
		return id
	}
	var hits []Obj
	for _, v := range c.list("/api/auth/users", enc(fts(s)), 0, 100, true) {
		o := obj(v)
		for _, k := range []string{"__name", "__login", "__email", "login", "email"} {
			if strings.EqualFold(str(o[k]), s) {
				hits = append(hits, o)
				break
			}
		}
	}
	id := str(unique(hits, s)["__id"])
	if !uuid.MatchString(id) {
		fail("нет UUID пользователя")
	}
	return id
}

var datePrefix = regexp.MustCompile("^[0-9]{4}-[0-9]{2}-[0-9]{2}")

func currentSprint(items []any, today string) Obj {
	var hits []Obj
	for _, v := range items {
		o := obj(v)
		start := datePrefix.FindString(str(o["nachalo"]))
		end := datePrefix.FindString(str(o["konec"]))
		if start != "" && start <= today && today <= end {
			hits = append(hits, o)
		}
	}
	return unique(hits, "текущий спринт")
}
func (c *client) relatedID(schema Obj, label, s string) string {
	if uuid.MatchString(s) {
		return s
	}
	f := find(arr(schema["fields"]), label)
	data := obj(f["data"])
	p := app(checked(str(data["namespace"])) + "." + checked(str(data["code"])))
	if label == "Спринты" && s == "@current" {
		hit := currentSprint(c.list(p, "", 0, 100, true), time.Now().Format(time.DateOnly))
		id := str(hit["__id"])
		if !uuid.MatchString(id) {
			fail("нет UUID для поля %s", label)
		}
		return id
	}
	var hits []Obj
	for _, v := range c.list(p, enc(fts(s)), 0, 100, true) {
		if strings.EqualFold(str(obj(v)["__name"]), s) {
			hits = append(hits, obj(v))
		}
	}
	id := str(unique(hits, s)["__id"])
	if !uuid.MatchString(id) {
		fail("нет UUID для поля %s", label)
	}
	return id
}
func (c *client) write(cmd, ref string, opt options) Obj {
	schema := c.get(issue)
	patch := Obj{}
	if opt.data != "" {
		patch = decode(opt.data)
	}
	for k := range patch {
		if k == "__version" || k == "__id" || k == "__deletedAt" || k == "__updatedAt" || k == "__createdAt" {
			fail("служебное поле %s", k)
		}
		if field(schema, k) != k {
			fail("для --data используйте код поля")
		}
	}
	put := func(label string, v any) {
		k := field(schema, label)
		if _, exists := patch[k]; exists {
			fail("поле %s задано дважды", label)
		}
		patch[k] = v
	}
	if opt.title != "" {
		put("Тема", opt.title)
	}
	if opt.kind != "" {
		f := find(arr(schema["fields"]), "Тип")
		item := find(arr(obj(f["data"])["enumItems"]), opt.kind)
		put("Тип", []Obj{{"code": item["code"], "name": item["name"]}})
	}
	for label, value := range map[string]string{"Зона ответственности": opt.zone, "Команда": opt.team} {
		if value != "" {
			put(label, []string{c.relatedID(schema, label, value)})
		}
	}
	if opt.desc != "" {
		put("Описание", opt.desc)
	}
	if opt.developer != "" {
		put("Разработчик", []string{c.user(opt.developer)})
	}
	if opt.assignee != "" {
		put("Назначена на", []string{c.user(opt.assignee)})
	}
	method, path := "POST", issue+"/items"
	var before Obj
	if cmd != "create" {
		before = c.ticket(ref)
		if before["__deletedAt"] != nil {
			fail("тикет удалён")
		}
		path += "/" + str(before["__id"])
		method = "PUT"
	}
	if opt.sprint != "" {
		k := field(schema, "Спринты")
		old := arr(before[k])
		if before[k] != nil && old == nil {
			fail("неизвестный формат спринтов")
		}
		id := c.relatedID(schema, "Спринты", opt.sprint)
		if !slices.Contains(old, any(id)) {
			if len(old) > 0 && find(arr(schema["fields"]), "Спринты")["single"] == true {
				fail("поле допускает один спринт, укажите замену явно через edit")
			}
			put("Спринты", append(old, id))
		}
	}
	if len(patch) == 0 {
		if cmd == "sprint" {
			return Obj{"unchanged": true, "id": before["__id"]}
		}
		fail("нет изменений")
	}
	missing := []string{}
	if cmd == "create" {
		for _, v := range arr(schema["fields"]) {
			f := obj(v)
			k := str(f["code"])
			if f["required"] == true && f["deleted"] != true && f["defaultValue"] == nil && (patch[k] == nil || patch[k] == "" || enc(patch[k]) == "[]") {
				missing = append(missing, k)
			}
		}
	}
	if !opt.apply {
		return Obj{"preview": true, "id": before["__id"], "changes": patch, "missing": missing}
	}
	if len(missing) > 0 {
		fail("заполните обязательные поля %s", strings.Join(missing, ", "))
	}
	if cmd == "create" {
		return c.api(method, path, Obj{"payload": patch})
	}
	if version := before["__version"]; version != nil {
		patch["__version"] = version
	}
	c.api(method, path, patch)
	return c.ticket(str(before["__id"]))
}
