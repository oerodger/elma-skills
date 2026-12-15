"""Чтение состояния личного стенда и подготовка точечного JSON Patch без записи."""

import argparse
import collections
import json
import re
import subprocess
import sys


def read(*args):
    result = subprocess.run(["kubectl", *args], capture_output=True, text=True, timeout=35)
    if result.returncode:
        reason = next((s for s in ("Forbidden", "Unauthorized", "NotFound", "timeout",
                                   "x509", "connection refused") if s in result.stderr),
                      "проверь доступ и контекст")
        raise ValueError(f"kubectl {args[-1]} завершился ошибкой ({reason})")
    return result.stdout.strip()


def summary(obj):
    meta, spec = obj["metadata"], obj["spec"]
    status = obj.get("status", {})
    template = spec["template"]["spec"]
    wanted = spec.get("replicas", 1)
    return dict(name=meta["name"], uid=meta["uid"], generation=meta["generation"],
                version=meta.get("labels", {}).get("app.kubernetes.io/version"),
                release=meta.get("annotations", {}).get("meta.helm.sh/release-name"),
                desired=wanted, ready=status.get("readyReplicas", 0),
                stable=(not spec.get("paused") and
                        status.get("observedGeneration", 0) >= meta["generation"] and
                        all(status.get(k, 0) == wanted for k in
                            ("replicas", "updatedReplicas", "availableReplicas", "readyReplicas"))),
                images={c["name"]: c["image"] for c in template["containers"]},
                init={c["name"]: c["image"] for c in template.get("initContainers", [])})


def patch(obj, name, old, new, registry_change=False):
    row = summary(obj)
    if not row["stable"] or not row["desired"]:
        raise ValueError("Deployment не готов для точечной замены")
    if row["images"].get(name) != old:
        raise ValueError("Имя контейнера или исходный образ не совпадает")
    if not re.fullmatch(r"[a-z0-9._:/-]+@sha256:[0-9a-f]{64}", new):
        raise ValueError("Нужен образ вида registry/path@sha256:…")
    repo = re.sub(r":[^/]+$", "", old.split("@")[0])
    target = new.split("@")[0]
    if target != repo and not (
        registry_change and "/" in repo and "/" in target
        and repo.split("/", 1)[1] == target.split("/", 1)[1]
        and {repo.split("/")[0], target.split("/")[0]} ==
        {"hub.elma365.tech", "dreg.elewise.com:5005"}
    ):
        raise ValueError("Репозиторий образа изменился, проверь соответствие вручную")
    if old.split("@")[-1] == new.split("@")[-1]:
        raise ValueError("Этот digest уже указан в Deployment")
    index = list(row["images"]).index(name)
    base = f"/spec/template/spec/containers/{index}"
    tests = [("/metadata/uid", row["uid"]), ("/metadata/generation", row["generation"]),
             (base + "/name", name), (base + "/image", old)]
    return [dict(op="test", path=k, value=v) for k, v in tests] + [
        dict(op="replace", path=base + "/image", value=new)]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--context", required=True)
    parser.add_argument("--namespace", required=True)
    parser.add_argument("--plan", nargs=4, metavar=("DEPLOYMENT", "CONTAINER", "OLD", "NEW"))
    parser.add_argument("--verified-registry-change", action="store_true")
    args = parser.parse_args()
    ns = args.namespace
    if not re.fullmatch(r"dev-[a-z0-9](?:[-a-z0-9]*[a-z0-9])?", ns) or len(ns) > 63:
        raise ValueError("Ожидается явный личный namespace dev-…")
    config = json.loads(read("config", "view", "-o", "json"))
    ctx = next((x["context"] for x in config["contexts"] if x["name"] == args.context), None)
    if not ctx or ctx.get("namespace") != ns:
        raise ValueError("Нужен контекст с явно заданным совпадающим namespace")
    target = [f"--context={args.context}", f"--namespace={ns}", "--request-timeout=25s"]
    if read(*target, "auth", "can-i", "list", "deployments.apps") != "yes":
        raise ValueError("Нет доступа к Deployment")
    items = json.loads(read(*target, "get", "deployments.apps", "-o", "json"))["items"]
    if not items or any(d["metadata"]["namespace"] != ns for d in items):
        raise ValueError("Пустой стенд или несоответствие namespace")
    if args.plan:
        deploy, container, old, new = args.plan
        obj = next((d for d in items if d["metadata"]["name"] == deploy), None)
        if not obj:
            raise ValueError("Deployment не найден")
        if read(*target, "auth", "can-i", "patch", "deployments.apps/" + deploy) != "yes":
            raise ValueError("Нет права patch")
        print(json.dumps(patch(obj, container, old, new, args.verified_registry_change)))
        return
    rows = [summary(d) for d in items]
    labels = collections.Counter((d["version"] or "?").rsplit("_", 1)[0] for d in rows)
    print(json.dumps(dict(context=args.context, namespace=ns, cluster=ctx["cluster"],
                          labels=labels, deployments=rows), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as exc:
        sys.exit(f"Проверка остановлена. {exc}")
