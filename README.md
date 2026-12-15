# elma-skills

[elma-common-update](skills/elma-common-update/SKILL.md) помогает проверить или выпустить тег common, обновить Go-сервисы строго через commonUpdater и собрать отчёт по MR. Взаимодействие с GitLab выполняется только через консоль.

## Подготовка

Команды рассчитаны на macOS и Linux. Если у вас уже есть клон, перейдите в его корень и пропустите клонирование.

```bash
git clone https://github.com/oerodger/elma-skills.git
cd elma-skills
```

Выполните нужный блок из корня репозитория. Ссылка на каталог подключает навык вместе с инструкциями и скриптами. Можно подключить оба клиента к одному клону. Используйте доверенный клон на ветке `main`, поскольку переключение ветки меняет содержимое подключённого навыка.

## Codex

Для всех проектов текущего пользователя выполните

```bash
(
  set -e
  name=elma-common-update
  src="$(git rev-parse --show-toplevel)/skills/$name"
  test -f "$src/SKILL.md"
  dest="$HOME/.agents/skills/$name"
  for skill_path in "$dest" "${CODEX_HOME:-$HOME/.codex}/skills/$name"; do
    if [ -e "$skill_path" ] || [ -L "$skill_path" ]; then
      echo "Уже существует $skill_path"
      exit 0
    fi
  done
  mkdir -p "$HOME/.agents/skills"
  ln -s "$src" "$dest"
)
```

Откройте новую сессию Codex и выберите навык через `$`. Пример запроса без публикации

> $elma-common-update Проверь открытые MR обновления common по задаче TEAM-12345. Ничего не меняй.

Если навык уже установлен через `$skill-installer` в `~/.codex/skills`, его можно вызвать сразу. Отдельная копия не обновляется при обновлении клона. Для перехода на ссылку сначала перенесите прежнюю копию за пределы каталогов навыков и повторите блок выше.

[Документация Codex](https://learn.chatgpt.com/docs/build-skills)

## Claude Code

Для всех проектов текущего пользователя выполните

```bash
(
  set -e
  name=elma-common-update
  src="$(git rev-parse --show-toplevel)/skills/$name"
  test -f "$src/SKILL.md"
  dest="$HOME/.claude/skills/$name"
  if [ -e "$dest" ] || [ -L "$dest" ]; then
    echo "Уже существует $dest"
    exit 0
  fi
  mkdir -p "$HOME/.claude/skills"
  ln -s "$src" "$dest"
)
```

Откройте новую сессию Claude Code и введите команду в чате

> /elma-common-update Рассчитай следующий тег common от develop. Ничего не публикуй.

[Документация Claude Code](https://code.claude.com/docs/en/skills)

## Проверка и обновление

Для работы с GitLab нужны доступ к проектам ELMA, SSH и авторизованный `glab`. Для отчёта нужны Python 3.9+ и jq, для обновления сервисов — Bash, make и Go нужной версии. [Режимы и проверки commonUpdater](skills/elma-common-update/references/updater.md).

```bash
glab auth status --hostname git.elewise.com
git ls-remote git@git.elewise.com:elma365-libraries/commonUpdater.git HEAD
```

Для обновления ссылок достаточно обновить содержимое клона на ветке `main`. Из корня чистого клона выполните

```bash
git switch main
git pull --ff-only origin main
```

Если навык не появился, проверьте путь ссылки через `ls -l` и наличие файла `SKILL.md` в целевом каталоге. При перемещении клона пересоздайте ссылку. Для отключения удалите только свою символическую ссылку через `unlink`, предварительно убедившись, что это ссылка.
