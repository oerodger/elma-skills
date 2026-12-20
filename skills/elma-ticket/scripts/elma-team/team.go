package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var uuid = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var key = regexp.MustCompile("(?i)^(?:TEAM-)?([0-9]+)$")
var code = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
var aliases = map[string][]string{
	"teams":    {"Команды (П)", "Вакансия команды"},
	"zones":    {"Зоны ответственности"},
	"sprints":  {"Спринты"},
	"services": {"Сервисы"},
	"flags":    {"Флаги"},
	"releases": {"Релиз"},
	"builds":   {"Pre-сборка on-premises"},
	"hotfixes": {"Хотфиксы on-premises"},
}

func checked(s string) string {
	if !code.MatchString(s) {
		fail("некорректный код %q", s)
	}
	return s
}
func app(s string) string {
	n, k, ok := strings.Cut(s, ".")
	if !ok {
		n, k = ns, s
	}
	return "/api/apps/" + checked(n) + "/" + checked(k)
}
func unique(items []Obj, label string) Obj {
	if len(items) != 1 {
		fail("%s: совпадений %d, уточните имя или ID", label, len(items))
	}
	return items[0]
}
func find(values []any, s string) Obj {
	var hits []Obj
	for _, v := range values {
		o := obj(v)
		if o["deleted"] == true {
			continue
		}
		if s != "" && (strings.EqualFold(str(obj(o["view"])["name"]), s) || str(o["__id"]) == s || str(o["code"]) == s || strings.EqualFold(str(o["name"]), s)) {
			hits = append(hits, o)
		}
	}
	return unique(hits, s)
}
func field(schema Obj, label string) string {
	return checked(str(find(arr(schema["fields"]), label)["code"]))
}
func decode(s string) Obj {
	var o Obj
	if !json.Valid([]byte(s)) {
		fail("ожидается JSON-объект")
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	check(d.Decode(&o))
	if o == nil {
		fail("ожидается объект")
	}
	return o
}
func fts(s string) Obj { return Obj{"fts": []any{Obj{"const": s}}} }
func query(parts ...Obj) string {
	valid := []Obj{}
	for _, p := range parts {
		if len(p) > 0 {
			valid = append(valid, p)
		}
	}
	switch len(valid) {
	case 0:
		return ""
	case 1:
		return enc(valid[0])
	}
	return enc(Obj{"and": valid})
}
func (c *client) list(path, q string, offset, size int, all bool) []any {
	rows := []any{}
	for {
		var r Obj
		switch path {
		case "/api/apps":
			r = c.get(fmt.Sprintf("%s?from=%d&size=%d&q=%s", path, offset, size, url.QueryEscape(q)))
		case "/api/auth/users":
			r = c.api("POST", path, Obj{"offset": offset, "limit": size, "filter": q, "withTotal": true, "orderBy": "__name", "asc": true})
		default:
			r = c.api("POST", path+"/items/list", Obj{"from": offset, "size": size, "q": q})
		}
		batch, ok := r["result"].([]any)
		if !ok && r["result"] != nil {
			fail("неизвестный ответ списка")
		}
		if _, ok := r["result"]; !ok {
			fail("ответ без result")
		}
		if len(batch) == 0 {
			break
		}
		if len(rows) > 0 && str(obj(batch[0])["__id"]) != "" && obj(batch[0])["__id"] == obj(rows[0])["__id"] {
			fail("Team повторил страницу")
		}
		rows = append(rows, batch...)
		offset += len(batch)
		total, e := strconv.Atoi(fmt.Sprint(r["total"]))
		if !all || (e == nil && total >= 0 && offset >= total) || (len(batch) < size && (e != nil || total < 0)) {
			break
		}
	}
	return rows
}
func (c *client) directory(name string) []string {
	apps := c.list("/api/apps", enc(Obj{"eq": []any{Obj{"field": "namespace"}, Obj{"const": ns}}}), 0, 50, true)
	var out []string
	for _, label := range aliases[name] {
		var hits []Obj
		for _, v := range apps {
			o := obj(v)
			if o["namespace"] == ns && o["name"] == label {
				hits = append(hits, o)
			}
		}

		out = append(out, app(str(unique(hits, label)["code"])))
	}
	if len(out) == 0 {
		fail("справочник не найден, проверьте apps")
	}
	return out
}
func (c *client) filters(schema Obj) []any {
	settings := c.get("/api/settings/user")
	const inner = ns + ".issue"
	pin := str(settings["application:"+inner+":settings.defaultFilters"])
	if pin == "" {
		pin = str(obj(schema["settings"])["defaultFilterId"])
	}
	result := []any{}
	for i, group := range [][]any{arr(schema["filters"]), arr(obj(settings["customFilters"])[inner])} {
		for _, v := range group {
			f := obj(v)
			f["personal"] = i == 1
			f["pinned"] = pin != "" && pin == f["__id"]
			result = append(result, f)
		}
	}
	return result
}
func saved(filters []any, name string) Obj {
	var f Obj
	if name == "@default" {
		for _, v := range filters {
			if obj(v)["pinned"] == true {
				f = obj(v)
			}
		}
		if f == nil {
			fail("нет закреплённого фильтра")
		}
	} else {
		f = find(filters, name)
	}
	if f["inTrash"] == true || f["allLocales"] == true || str(f["handlerCode"]) != "" || (str(f["directory"]) != "" && f["directory"] != "00000000-0000-0000-0000-000000000000") {
		fail("специальный фильтр требует интерфейс Team")
	}
	if q := str(obj(f["customForm"])["query"]); q != "" {
		return decode(q)
	}
	if q := str(f["conditionsQuery"]); q != "" {
		return decode(q)
	}
	values := obj(f["values"])
	tf := Obj{}
	parts := []Obj{}
	for k, v := range values {
		if k == "__eqlSearch" {
			if s, ok := v.(string); ok {
				v = Obj{"query": s}
			}
			parts = append(parts, Obj{"eql": v})
			continue
		}
		if v != nil && enc(v) != "[]" && enc(v) != "{}" {
			tf[k] = v
		}
	}
	if len(tf) > 0 {
		parts = append(parts, Obj{"tf": tf})
	}
	if len(parts) == 0 {
		fail("фильтр не содержит поддерживаемых условий")
	}
	return decode(query(parts...))
}
func reference(s string) string {
	if strings.HasPrefix(s, "https://") {
		u, e := url.Parse(s)
		check(e)
		if u.Host != "team.s-elma365.ru" || u.User != nil {
			fail("ожидается ссылка Team")
		}
		marker := "item/" + ns + "/issue/"
		_, tail, ok := strings.Cut(u.Path, marker)
		if !ok {
			fail("ссылка должна вести на карточку тикета")
		}
		s, _, _ = strings.Cut(tail, ")")
		if !uuid.MatchString(s) {
			fail("неверный UUID карточки")
		}
	}
	if uuid.MatchString(s) {
		return s
	}
	m := key.FindStringSubmatch(s)
	if m == nil {
		fail("ожидается номер TEAM, UUID или ссылка Team")
	}
	return "TEAM-" + m[1]
}
func (c *client) ticket(ref string) Obj {
	id := reference(ref)
	if !uuid.MatchString(id) {
		number, e := strconv.ParseUint(strings.TrimPrefix(id, "TEAM-"), 10, 53)
		check(e)
		q := Obj{"eq": []any{Obj{"field": "__index"}, Obj{"const": number}}}
		var hits []Obj
		for _, v := range c.list(issue, enc(q), 0, 2, false) {
			o := obj(v)
			if fmt.Sprint(o["__index"]) == fmt.Sprint(number) {
				hits = append(hits, o)
			}
		}
		id = str(unique(hits, id)["__id"])
	}
	if !uuid.MatchString(id) {
		fail("нет UUID тикета")
	}
	o := c.get(issue + "/items/" + id + "?active=false")
	if o["__id"] != id {
		fail("карточка с другим ID")
	}
	return o
}
