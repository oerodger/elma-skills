package main

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const repo = "oerodger/elma-skills"
const workflow = repo + "/.github/workflows/elma-team-release.yml"

var releaseVersion = "dev"
var stable = regexp.MustCompile("^v(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)$")

func newer(next, current string) bool {
	if !stable.MatchString(next) || !stable.MatchString(current) {
		return false
	}
	for i, s := range strings.Split(next[1:], ".") {
		t := strings.Split(current[1:], ".")[i]
		if s != t {
			return len(s) > len(t) || len(s) == len(t) && s > t
		}
	}
	return false
}
func update(onlyCheck bool) Obj {
	client := http.Client{Timeout: 12 * time.Second}
	response, e := client.Get("https://api.github.com/repos/" + repo + "/releases/latest")
	check(e)
	defer response.Body.Close()
	if response.StatusCode != 200 {
		fail("GitHub Releases: HTTP %d", response.StatusCode)
	}
	var release struct {
		Tag    string `json:"tag_name"`
		Assets []struct{ Name, Digest string }
	}
	check(json.NewDecoder(io.LimitReader(response.Body, 2<<20)).Decode(&release))
	out := Obj{"current": releaseVersion, "latest": release.Tag, "updated": false}
	if onlyCheck || !stable.MatchString(release.Tag) || (releaseVersion != "dev" && !newer(release.Tag, releaseVersion)) {
		return out
	}
	name := "elma-team-" + runtime.GOOS + "-" + runtime.GOARCH
	digest := ""
	for _, a := range release.Assets {
		if a.Name == name {
			digest = a.Digest
		}
	}
	if !strings.HasPrefix(digest, "sha256:") {
		fail("нет SHA-256 для %s", name)
	}
	exe, e := os.Executable()
	check(e)
	exe, e = filepath.EvalSymlinks(exe)
	check(e)
	client.Timeout = 2 * time.Minute
	res, e := client.Get("https://github.com/" + repo + "/releases/download/" + release.Tag + "/" + name)
	if e != nil {
		fail("не удалось загрузить обновление")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		fail("GitHub: HTTP %d", res.StatusCode)
	}
	installRelease(exe, release.Tag, digest, res.Body)
	out["updated"] = true
	return out
}
func installRelease(exe, tag, digest string, body io.Reader) {
	tmp, e := os.CreateTemp(filepath.Dir(exe), ".elma-team-*")
	check(e)
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	h := sha256.New()
	_, e = io.Copy(io.MultiWriter(tmp, h), io.LimitReader(body, 64<<20))
	check(e)
	check(tmp.Close())
	if fmt.Sprintf("sha256:%x", h.Sum(nil)) != digest {
		fail("не совпала контрольная сумма")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if exec.CommandContext(ctx, "gh", "attestation", "verify", tmp.Name(), "--repo", repo, "--signer-workflow", workflow, "--source-ref", "refs/heads/main").Run() != nil {
		fail("не подтверждено происхождение сборки, проверьте gh auth status")
	}
	verifyBuild(tmp.Name(), tag)
	check(os.Chmod(tmp.Name(), 0755))
	check(os.Rename(tmp.Name(), exe))
}

func verifyBuild(path, tag string) {
	b, e := buildinfo.ReadFile(path)
	check(e)
	values := map[string]string{}
	for _, s := range b.Settings {
		values[s.Key] = s.Value
	}
	if b.Path != "github.com/"+repo+"/skills/elma-ticket/scripts/elma-team" || values["GOOS"] != runtime.GOOS || values["GOARCH"] != runtime.GOARCH || !strings.HasSuffix(values["-ldflags"], "main.releaseVersion="+tag) {
		fail("версия или платформа сборки не совпадает")
	}
}
func autoUpdate() {
	if !stable.MatchString(releaseVersion) || os.Getenv("ELMA_TEAM_AUTO_UPDATE") == "0" {
		return
	}
	defer func() {
		if p := recover(); p != nil {
			fmt.Fprintln(os.Stderr, "Автообновление:", p)
		}
	}()
	dir, e := os.UserCacheDir()
	check(e)
	dir = filepath.Join(dir, "elma-team")
	check(os.MkdirAll(dir, 0700))
	stamp := filepath.Join(dir, "last-check")
	if info, e := os.Stat(stamp); e == nil && time.Since(info.ModTime()) < 24*time.Hour {
		return
	}
	check(os.WriteFile(stamp, []byte(releaseVersion), 0600))
	if update(false)["updated"] == true {
		fmt.Fprintln(os.Stderr, "Обновление установлено для следующего запуска")
	}
}
