# elma-skills

[elma-common-update](skills/elma-common-update/SKILL.md) помогает проверить или выпустить тег common, обновить Go-сервисы строго через commonUpdater и собрать отчёт по MR. Взаимодействие с GitLab выполняется только через консоль.

[elma-collector-update](skills/elma-collector-update/SKILL.md) проверяет теги collector и обновляет потребителей строго через commonUpdater по списку `services.collector.txt`. [Режимы обновления collector](skills/elma-collector-update/references/updater.md) и [правила выпуска](skills/elma-collector-update/references/version.md).

[elma-branch-deploy](skills/elma-branch-deploy/SKILL.md) проверяет личный Kubernetes-стенд, базу ветки и образы. При совпадении базы позволяет заменить только изменённый образ. Для смены всей базы использует Quack. Нужны kubectl, доступ к своему dev-namespace, Python 3.9+, jq и для операций с профилем установленный Quack. [Проверка доступа](skills/elma-branch-deploy/references/target.md) · [Выкладка и ошибки](skills/elma-branch-deploy/references/rollout.md)

[elma-ticket](skills/elma-ticket/SKILL.md) читает тикет Team с комментариями и файлами, помогает пройти от проработки до ревью с Superpowers. [Установка и команды elma-team](skills/elma-ticket/references/cli.md) · [Выпуск и обновления](skills/elma-ticket/references/release.md)

## Подготовка

Команды рассчитаны на macOS и Linux. Если у вас уже есть клон, перейдите в его корень и пропустите клонирование.

```bash
git clone https://github.com/oerodger/elma-skills.git
cd elma-skills
```

Выполните нужный блок из корня репозитория. По умолчанию он подключает все четыре навыка. Для одного оставьте в строке `for name in` только его имя. Ссылка на каталог подключает навык вместе с инструкциями и скриптами. Можно подключить оба клиента к одному клону. Используйте доверенный клон на ветке `main`, поскольку переключение ветки меняет содержимое подключённого навыка.

## Codex

Для всех проектов текущего пользователя выполните

```bash
(
  set -e
  for name in elma-common-update elma-collector-update elma-branch-deploy elma-ticket; do
    src="$(git rev-parse --show-toplevel)/skills/$name"
    test -f "$src/SKILL.md"
    dest="$HOME/.agents/skills/$name"
    for skill_path in "$dest" "${CODEX_HOME:-$HOME/.codex}/skills/$name"; do
      if [ -e "$skill_path" ] || [ -L "$skill_path" ]; then
        echo "Уже существует $skill_path"
        continue 2
      fi
    done
    mkdir -p "$HOME/.agents/skills"
    ln -s "$src" "$dest"
  done
)
```

Откройте новую сессию Codex и выберите навык через `$`. Пример запроса без публикации

> $elma-common-update Проверь открытые MR обновления common по задаче TEAM-12345. Ничего не меняй.

> $elma-collector-update Проверь текущую версию collector в develop и рассчитай следующий патч без публикации.

> $elma-branch-deploy Проверь контекст и базу моего dev-стенда. Покажи план выкладки ветки main без изменений.

Если навык уже установлен через `$skill-installer` в `~/.codex/skills`, его можно вызвать сразу. Отдельная копия не обновляется при обновлении клона. Для перехода на ссылку сначала перенесите прежнюю копию за пределы каталогов навыков и повторите блок выше.

[Документация Codex](https://learn.chatgpt.com/docs/build-skills)

## Claude Code

Для всех проектов текущего пользователя выполните

```bash
(
  set -e
  for name in elma-common-update elma-collector-update elma-branch-deploy elma-ticket; do
    src="$(git rev-parse --show-toplevel)/skills/$name"
    test -f "$src/SKILL.md"
    dest="$HOME/.claude/skills/$name"
    if [ -e "$dest" ] || [ -L "$dest" ]; then
      echo "Уже существует $dest"
      continue
    fi
    mkdir -p "$HOME/.claude/skills"
    ln -s "$src" "$dest"
  done
)
```

Откройте новую сессию Claude Code и введите команду в чате

> /elma-common-update Рассчитай следующий тег common от develop. Ничего не публикуй.

> /elma-collector-update Проверь список потребителей collector перед заморозкой без создания MR.

> /elma-branch-deploy Сравни базу ветки с моим dev-стендом. Ничего не меняй.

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
