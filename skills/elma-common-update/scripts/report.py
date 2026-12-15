"""Сверка списка commonUpdater с GitLab через glab без записи."""

import argparse
import collections
import concurrent.futures
import json
import subprocess
import sys
import time
from pathlib import Path
from urllib.parse import urlencode, urlsplit

HOST = "git.elewise.com"


def read_list(path, group, target):
    expected = {}
    for line in path.read_text().split():
        if line == "---":
            continue
        parts = line.split(":")
        if len(parts) > 4 or not parts[0]:
            raise ValueError(f"Некорректная строка {line}")
        name, paths, namespace, branch = parts + [""] * (4 - len(parts))
        key = (f"{namespace or group}/{name}", branch or target)
        if key in expected:
            raise ValueError(f"Повтор проекта и ветки {key}")
        expected[key] = paths or "*"
    if not expected:
        raise ValueError("Пустой список")
    return expected


def api(endpoint):
    for attempt in range(3):
        try:
            result = subprocess.run(
                ["glab", "api", "--hostname", HOST, "--method", "GET", endpoint],
                capture_output=True, timeout=60, check=True,
            )
            return json.loads(result.stdout)
        except subprocess.CalledProcessError as error:
            if attempt == 2 or b"timeout" not in error.stderr.lower():
                raise
        except subprocess.TimeoutExpired:
            if attempt == 2:
                raise
        time.sleep(2 ** attempt)


def query(args, state):
    return urlencode(dict(scope="all", state=state, author_username=args.author,
                          search=args.title))


def matches(args):
    seen = set()
    for page in range(1, 1001):
        batch = api(f"merge_requests?{query(args, 'all')}&per_page=100&page={page}")
        if not batch:
            return
        for item in batch:
            if item["id"] in seen:
                raise ValueError("Повтор MR при пагинации, обнови выборку")
            seen.add(item["id"])
            if item["title"].removeprefix("Draft: ") == args.title:
                yield item
    raise ValueError("Не удалось завершить пагинацию")


def inspect(item):
    base = f"projects/{item['project_id']}/merge_requests/{item['iid']}"
    data = api(base)
    if any(data[k] != item[k] for k in ("id", "title", "target_branch", "sha")):
        raise ValueError(f"MR изменился во время проверки {item['web_url']}")
    project = urlsplit(data["web_url"]).path.split("/-/merge_requests/")[0].strip("/")
    pipeline = data.get("head_pipeline") or {}
    return (project, data["target_branch"]), dict(
        mr=data["web_url"], state=data["state"], sha=data["sha"],
        source=data["source_branch"], merge=data["detailed_merge_status"],
        conflicts=data["has_conflicts"], auto=data.get("merge_when_pipeline_succeeds"),
        ci=pipeline.get("status"), pipeline=pipeline.get("web_url"),
        pipeline_sha=pipeline.get("sha"),
        approvals_left=api(base + "/approvals")["approvals_left"]
        if data["state"] == "opened" else None,
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--list", required=True, type=Path)
    parser.add_argument("--author", required=True)
    parser.add_argument("--title", required=True)
    parser.add_argument("--group", default="elma365")
    parser.add_argument("--target", default="develop")
    args = parser.parse_args()
    expected = read_list(args.list, args.group, args.target)
    found = collections.defaultdict(list)
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as pool:
        for key, row in pool.map(inspect, matches(args)):
            found[key].append(row)
    rows = []
    counts = collections.Counter()
    for key in sorted(expected.keys() | found.keys()):
        items = found[key]
        issue = ("вне списка" if key not in expected else "нет MR" if not items
                 else "несколько MR" if len(items) > 1 else None)
        counts.update(item["state"] for item in items)
        rows.append(dict(project=key[0], target=key[1], paths=expected.get(key),
                         issue=issue, mrs=items))
    links = {s: f"https://{HOST}/dashboard/merge_requests?{query(args, s)}"
             for s in ("all", "opened", "merged")}
    print(json.dumps(dict(expected=len(expected), counts=counts, links=links,
                          rows=rows), ensure_ascii=False, indent=2))
    return 2 if any(row["issue"] for row in rows) else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (ValueError, KeyError, OSError, subprocess.SubprocessError) as error:
        sys.exit(f"Сверка прервана, данные неполны. {error}")
