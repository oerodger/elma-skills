package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"time"
)

//go:embed login/team.swift
var swiftLogin string

//go:embed login/team.py
var gtkLogin string

func (c *client) browserLogin() Obj {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.CommandContext(ctx, "/usr/bin/swift", "-e", swiftLogin)
	} else {
		cmd = exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", gtkLogin)
	}
	fmt.Fprintln(os.Stderr, "Войдите в отдельном окне Team. Выберите «Запомнить меня» для длительной сессии.")
	raw, e := cmd.Output()
	if e != nil {
		fail("окно закрыто или недоступен WebKit. Проверьте зависимости либо используйте elma-team login")
	}
	return c.acceptBrowserLogin(raw)
}
func (c *client) acceptBrowserLogin(raw []byte) Obj {
	var values map[string]string
	if json.Unmarshal(raw, &values) != nil {
		fail("не получено подтверждение входа")
	}
	u, e := url.Parse(c.base)
	check(e)
	for _, key := range []string{"token", "vtoken"} {
		if value := values[key]; value != "" {
			v := &http.Cookie{Name: key, Value: value, Path: "/", Secure: true, HttpOnly: true}
			if v.Valid() != nil {
				fail("неверный ответ окна входа")
			}
			c.cookies[key] = v
			c.http.Jar.SetCookies(u, []*http.Cookie{v})
		}
	}
	if len(c.cookies) == 0 {
		fail("вход не завершён")
	}
	return c.confirmLogin()
}
