package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
)

const usage = `elma-team — тикеты и справочники ELMA365 (JSON)
  login [логин] | login --browser | whoami | auth status | logout
  get TEAM-123|123|UUID|URL [--comments] [--files] [--download каталог]
  list | search текст [--filter имя|ID|@default] [--where JSON]
  filters | fields | apps | schema приложение | records приложение
  teams | zones | sprints | services | flags | releases | builds | hotfixes | users
  create --title тема --type тип --zone зона [--team команда]
  edit тикет [--title тема] [--description текст] [--data JSON]
  assign тикет --developer me|ID|имя или --assignee me|ID|имя
  sprint тикет --sprint ID|название или --current
  update [--check] | version
Списки: --offset 0 --limit 50 или --all, --query текст для записей.
Запись только с --apply. Подробности в references/cli.md.`

type options struct {
	kind, zone, team                                                      string
	current                                                               bool
	browser                                                               bool
	title, desc, data, developer, assignee, sprint, filter, where, q, dir string
	apply, all, files, comments, check                                    bool
	limit, offset                                                         int
}

func parse(args []string) (string, string, options) {
	var o options
	if len(args) == 0 {
		return "help", "", o
	}
	cmd := args[0]
	args = args[1:]
	ref := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		ref = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	page := func() {
		fs.IntVar(&o.limit, "limit", 50, "")
		fs.IntVar(&o.offset, "offset", 0, "")
		fs.BoolVar(&o.all, "all", false, "")
	}
	list := func() { page(); fs.StringVar(&o.q, "query", "", ""); fs.StringVar(&o.where, "where", "", "") }
	assign := func() { fs.StringVar(&o.developer, "developer", "", ""); fs.StringVar(&o.assignee, "assignee", "", "") }
	required := false
	switch cmd {
	case "login":
		fs.BoolVar(&o.browser, "browser", false, "")
	case "help", "--help", "-h", "version", "--version", "logout", "whoami", "filters", "fields":
	case "auth":
		if ref != "status" {
			fail("ожидается auth status")
		}
	case "update":
		fs.BoolVar(&o.check, "check", false, "")
	case "get":
		required = true
		fs.BoolVar(&o.comments, "comments", false, "")
		fs.BoolVar(&o.files, "files", false, "")
		fs.StringVar(&o.dir, "download", "", "")
	case "schema":
		required = true
	case "apps":
		page()
	case "list", "search":
		list()
		required = cmd == "search"
		fs.StringVar(&o.filter, "filter", "", "")
	case "records", "users":
		list()
		required = cmd == "records"
	case "create", "edit", "assign", "sprint":
		required = cmd != "create"
		if cmd == "sprint" {
			fs.BoolVar(&o.current, "current", false, "")
		}
		fs.BoolVar(&o.apply, "apply", false, "")
		if cmd != "sprint" {
			assign()
		}
		if cmd != "assign" {
			fs.StringVar(&o.sprint, "sprint", "", "")
		}
		if cmd == "create" || cmd == "edit" {
			fs.StringVar(&o.kind, "type", "", "")
			fs.StringVar(&o.zone, "zone", "", "")
			fs.StringVar(&o.team, "team", "", "")
			fs.StringVar(&o.title, "title", "", "")
			fs.StringVar(&o.desc, "description", "", "")
			fs.StringVar(&o.data, "data", "", "")
		}
	default:
		if _, ok := aliases[cmd]; !ok {
			fail("неизвестная команда, см. elma-team help")
		}
		list()
	}
	check(fs.Parse(args))
	if fs.NArg() != 0 || required && ref == "" || !required && ref != "" && cmd != "login" && cmd != "auth" {
		fail("проверьте аргументы %s, см. elma-team help", cmd)
	}
	if o.limit < 0 || o.limit > 1000 || o.offset < 0 {
		fail("проверьте границы страницы")
	}
	if fs.Lookup("limit") != nil && o.limit == 0 {
		fail("limit должен быть положительным")
	}
	if cmd == "search" {
		if o.q != "" {
			fail("поисковый текст задан дважды")
		}
		o.q = ref
	}
	if o.current {
		if o.sprint != "" {
			fail("выберите --sprint или --current")
		}
		o.sprint = "@current"
	}
	if cmd == "sprint" && o.sprint == "" {
		fail("задайте --sprint")
	}
	if cmd == "assign" && o.developer == "" && o.assignee == "" {
		fail("задайте --developer или --assignee")
	}
	return cmd, ref, o
}
func (c *client) run(cmd, ref string, o options) any {
	switch cmd {
	case "whoami", "auth":
		return c.get("/api/auth")
	case "get":
		return c.read(ref, o.comments, o.files, o.dir)
	case "filters":
		return c.filters(c.get(issue))
	case "fields":
		return c.get(issue)["fields"]
	case "schema":
		return c.get(app(ref))
	case "create", "edit", "assign", "sprint":
		return c.write(cmd, ref, o)
	case "apps":
		return c.list("/api/apps", "", o.offset, o.limit, o.all)
	}
	var conditions []Obj
	if o.q != "" {
		conditions = append(conditions, fts(o.q))
	}
	if o.where != "" {
		conditions = append(conditions, Obj{"tf": decode(o.where)})
	}
	if o.filter != "" {
		conditions = append(conditions, saved(c.filters(c.get(issue)), o.filter))
	}
	q := query(conditions...)
	switch cmd {
	case "list", "search":
		return c.list(issue, q, o.offset, o.limit, o.all)
	case "users":
		return c.list("/api/auth/users", q, o.offset, o.limit, o.all)
	case "records":
		return c.list(app(ref), q, o.offset, o.limit, o.all)
	}
	result := Obj{}
	for _, p := range c.directory(cmd) {
		result[strings.TrimPrefix(p, "/api/apps/")] = c.list(p, q, o.offset, o.limit, o.all)
	}
	return result
}
func prompt(login string) (string, string) {
	tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	check(e)
	defer tty.Close()
	reader := bufio.NewReader(tty)
	line := func() string { s, e := reader.ReadString('\n'); check(e); return strings.TrimRight(s, "\r\n") }
	if login == "" {
		fmt.Fprint(tty, "Логин Team: ")
		login = line()
	}
	echo := func(s string) error { p := exec.Command("/bin/stty", s); p.Stdin = tty; return p.Run() }
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(sig)
	check(echo("-echo"))
	defer func() { check(echo("echo")); fmt.Fprintln(os.Stderr) }()
	fmt.Fprint(tty, "Пароль Team: ")
	result := make(chan string, 1)
	go func() {
		s, err := reader.ReadString('\n')
		if err != nil {
			s = ""
		}
		result <- strings.TrimRight(s, "\r\n")
	}()
	var password string
	select {
	case <-sig:
		fail("вход прерван")
	case password = <-result:
	}
	if login == "" || password == "" {
		fail("нужны логин и пароль")
	}
	return login, password
}
func main() {
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintln(os.Stderr, "elma-team:", p)
			os.Exit(1)
		}
	}()
	cmd, ref, o := parse(os.Args[1:])
	printJSON := func(v any) { e := json.NewEncoder(os.Stdout); e.SetIndent("", "  "); check(e.Encode(v)) }
	switch cmd {
	case "help", "--help", "-h":
		fmt.Println(usage)
		return
	case "version", "--version":
		fmt.Println(releaseVersion)
		return
	case "update":
		printJSON(update(o.check))
		return
	}
	c := newClient(host)
	save := func(s string) { vault("set", s) }
	if cmd == "login" {
		var claims Obj
		if o.browser {
			if ref != "" {
				fail("введите логин в окне Team")
			}
			claims = c.browserLogin()
		} else {
			claims = c.login(prompt(ref))
		}
		c.save = save
		c.persist()
		printJSON(Obj{"userId": claims["userId"], "ok": true})
		return
	}
	c.load(vault("get", ""))
	if cmd == "logout" {
		defer vault("delete", "")
		c.request("POST", "/guard/logout", nil, false).Body.Close()
		printJSON(Obj{"ok": true})
		return
	}
	c.save = save
	printJSON(c.run(cmd, ref, o))
	autoUpdate()
}
