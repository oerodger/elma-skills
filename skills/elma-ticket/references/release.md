# Выпуск и установка elma-team

## Установка из GitHub Releases

Нужны GitHub CLI с командой `gh attestation verify` и вход через `gh auth login`. Выполните после первого опубликованного выпуска. Пример для Bash загружает один файл в отдельный каталог и проверяет его до установки.

```bash
(
  set -eu
  repo=oerodger/elma-skills
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) exit 1 ;;
  esac
  name=elma-team-$os-$arch
  work=$(mktemp -d)
  trap 'if test -f "$work/$name"; then rm "$work/$name"; fi; rmdir "$work"' EXIT
  gh release download --repo "$repo" --pattern "$name" --dir "$work"
  gh attestation verify "$work/$name" --repo "$repo" \
    --signer-workflow "$repo/.github/workflows/elma-team-release.yml" \
    --source-ref refs/heads/main
  mkdir -p "$HOME/.local/bin"
  install -m 755 "$work/$name" "$HOME/.local/bin/elma-team"
  "$HOME/.local/bin/elma-team" version
)
```

[Вход и первые команды](cli.md). На macOS артефакты не имеют нотариального заверения Apple. Если корпоративная политика запрещает запуск, используйте локальную сборку из проверенного исходного кода.

## Ручной выпуск

После попадания [workflow](../../../.github/workflows/elma-team-release.yml) в основную ветку откройте [Actions](https://github.com/oerodger/elma-skills/actions/workflows/elma-team-release.yml), выберите «Выпустить elma-team», Run workflow, ветку main и новую версию вида `v1.2.3`. Укажите строго возрастающую версию без суффикса. Тег заранее создавать не нужно. Альтернатива для сопровождающего с правом записи

```bash
gh workflow run elma-team-release.yml --repo oerodger/elma-skills --ref main -f version=v1.2.3
```

Обычный push, создание тега и публикация релиза через форму GitHub не запускают сборку. Workflow проверяет номер и отсутствие тега, запускает vet и тесты с детектором гонок, собирает четыре бинарника Go для macOS/Linux и amd64/arm64. Затем создаёт SHA256SUMS, аттестации происхождения и GitHub Release для выбранного коммита. Доступ к Team для CI не нужен. При сбое проверьте журнал, наличие частичного выпуска и тега. Не перезаписывайте опубликованную версию.

## Обновление

```bash
elma-team update --check
elma-team update
ELMA_TEAM_AUTO_UPDATE=0 elma-team list --limit 1
```

Релизный бинарник после успешной команды работы с данными проверяет последний стабильный выпуск не чаще раза в сутки. В системном кэше хранится отметка `elma-team/last-check`. Для отключения установите `ELMA_TEAM_AUTO_UPDATE=0`. У сборки dev автоматическая проверка выключена, ручной `update` переводит её на стабильный выпуск. До первого выпуска GitHub может ответить 404.

При обновлении клиент проверяет SHA-256 по метаданным GitHub, аттестацию репозитория и workflow с ветки main, путь Go-модуля, платформу и встроенную версию. Для проверки необходим авторизованный `gh`. Бинарник заменяется переименованием в том же каталоге, требуются права записи. Изменения действуют со следующего запуска. Сбой проверки оставляет текущий файл. Чтобы вернуться к прежней версии, скачайте конкретный тег через `gh release download vX.Y.Z`, повторите проверку, установите файл и отключите автообновление.

## Проверка исходников

В каталоге `skills/elma-ticket/scripts/elma-team` запустите `go test -race ./...`, `go vet ./...`, `gofmt -l .`. Тесты используют локальные серверы. Для проверки выпуска соберите текущую платформу с `-ldflags "-s -w -X main.releaseVersion=v1.0.0"` и задайте `ELMA_TEAM_TEST_BUILD` равным пути к файлу при запуске тестов. Не добавляйте `-trimpath`, он убирает проверяемые параметры сборки. На macOS дополнительно выполните `swiftc -typecheck login/team.swift`.
