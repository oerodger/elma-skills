# Доступ и база

## Выбор цели

Проверь kubectl, Python 3.9+, jq, git, glab, SSH, доступ к нужному registry и для операций Quack — его версию и справку. Посмотри `kubectl config get-contexts` и `kubectl config current-context`. Найди личный контекст из запроса и локальных настроек. Сверь cluster, адрес API и принадлежность namespace. Пример пары — `oerodger@local` и `dev-oerodger`. Не подставляй этот пример другим пользователям. Не выбирай production, staging или чужой namespace по умолчанию. Доступ администратора не доказывает принадлежность стенда.

Переменные CTX и NS задай явно в Bash. В примерах SKILL — абсолютный путь к каталогу навыка. Выполняй команды с проверкой кода выхода. Скрипт только читает Deployment и запрашивает права. Он требует явный namespace dev-* в контексте. Если namespace не задан, после независимого подтверждения пары используй изолированную копию ниже. При явно другом namespace остановись.

```bash
umask 077
RUN=$(mktemp -d)
K=(kubectl --context="${CTX:?}" --namespace="${NS:?}" --request-timeout=20s)
python3 "$SKILL/scripts/inspect_stand.py" --context "$CTX" --namespace "$NS" > "$RUN/before.json"
jq '.labels, [.deployments[] | select(.stable == false or .desired == 0)]' "$RUN/before.json"
"${K[@]}" auth can-i list pods
"${K[@]}" auth can-i watch deployments.apps
"${K[@]}" get pods -o wide
```

Проверь get/list/watch и patch только для нужного workload, чтение событий и logs по необходимости. Для Quack отдельно сверь права Helm на релизы, ресурсы chart, ConfigMap, Secret и Ingress. Не запрашивай содержимое секретов в логах. Отказ чтения объекта Namespace на уровне кластера не означает отсутствие прав внутри него. При Forbidden не меняй RBAC. При timeout, x509 или Unauthorized проверь VPN, срок авторизации, адрес API и сертификат. Не отключай TLS и не подбирай другой кластер.

## Изоляция Quack

Quack использует current-context и namespace из kubeconfig. Параметры соседнего вызова kubectl на него не действуют. Не меняй глобальный current-context. Ниже блок для Bash в отдельном процессе. До запуска сними трассировку команд и убедись, что выбран доверенный kubeconfig, нет неожиданных HELM_KUBE*, KUBERNETES_MASTER, параметров in-cluster или настроек Quack. Не печатай значения переменных с секретами. Не используй общий файл между параллельными запусками.

```bash
(
  set -euo pipefail
  set +x
  umask 077
  cfg=$(mktemp)
  trap 'rm -- "$cfg"' EXIT
  kubectl --context="${CTX:?}" config view --minify --flatten --raw > "$cfg"
  export KUBECONFIG="$cfg"
  test "$(kubectl config current-context)" = "$CTX"
  existing=$(kubectl config view --minify -o jsonpath='{.contexts[0].context.namespace}')
  test -z "$existing" || test "$existing" = "${NS:?}"
  kubectl config set-context --current --namespace="${NS:?}" >/dev/null
  test "$(kubectl config view --minify -o jsonpath='{.contexts[0].context.namespace}')" = "$NS"
  python3 "$SKILL/scripts/inspect_stand.py" --context "$CTX" --namespace "$NS" > "$RUN/isolated.json"
  "${QUACK:?}" elma365 list --platform=cluster
)
```

Для разрешённого деплоя выполни блок заново, добавив выбранную команду **внутри** скобок после проверки списка и соответствия цели. Конфигурация содержит учётные данные, вывод `--raw` направляй только в закрытый файл. При аварийном завершении проверь удаление. Для kubectl вне блока всегда передавай контекст и namespace явно.

## Подтверждение установленной версии

- Сопоставь `quack elma365 list`, ревизии и appVersion Helm, метки Deployment, images, initContainers и imageID готовых Pod. Проверяй все сервисы, включая не попавшие в список Quack. Найди соответствие через ownerReferences Pod → ReplicaSet → Deployment. Не ориентируйся только на префикс имени.
- Сверь последний подтверждённый полный деплой, профиль и флаги, опорные сервисы базовой линии, реальные SHA/digest и целевые ветки MR для переопределений. При прямом patch Helm хранит предыдущее значение. Метка может быть обрезана, а версия приложения не равна версии схемы БД. Проверь историю миграций и совместимость данных отдельно.
- Раздели базу, подтверждённые исключения и необъяснённые расхождения. Сервис, появившийся только в develop, может остаться после смены версии. Проверь маршруты и зависимости, не удаляй его автоматически. Сверь настройки частных брокеров, БД, флагов и edition по безопасным признакам без выгрузки секретов.
- Зафиксируй UID, generation, точные образы и runtime digest, состояние реплик и рестартов, ревизии Helm, состояние фоновых задач и прикладную проверку до операции. Сравни снимки перед записью. Если цель или значимые параметры изменились, пересчитай план.
