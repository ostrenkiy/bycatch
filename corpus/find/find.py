#!/usr/bin/env python3
"""Find public GitHub repositories that keep a task backlog with a given tool.

Read-only: it only reads through the GitHub API with the authenticated `gh`
command (code search, then GraphQL for repository facts and folder listings).
Every API answer is cached under corpus/local/search-cache/, so a rerun costs
no calls for what is already known and an interrupted run resumes.

Outputs (under corpus/local/, which stays out of git):
  candidates.tsv          one row per (store, repository), merged across runs
  candidates-method.md    queries, date, hit counts, limits, filter and rank rules

See README.md beside this file. No repository or owner names belong in this
file: the tools' own repositories are named in corpus/local/find-config.json.
"""

import argparse
import concurrent.futures as cf
import csv
import datetime as dt
import gzip
import hashlib
import json
import math
import os
import re
import statistics
import subprocess
import sys
import threading
import time

# ---------------------------------------------------------------------------
# The stores. Adding a framework means adding one entry here.
#
#   name       value of the `store` column
#   tool       human name, for the method file
#   queries    (id, code-search query), run in this order: queries that hit one
#              file per repository first, file-enumerating ones last; queries
#              over 1,000 hits are split by size
#   root_re    regex over a hit's path; group "root" is the backlog folder
#   count      how to count items under a root:
#              kind "files": Markdown files in `open` + `closed` subfolders;
#                            open_dir_items = files directly in `open`
#              kind "lines": lines of the first of `files` present in the root
#                            (GitHub's lineCount); `dirs` are folders whose
#                            entries count when no file is present
#   report_re  for kind "lines": root entries listed in the beads_files column
#   min_items  qualification threshold
# ---------------------------------------------------------------------------
STORES = [
    {
        "name": "backlogmd",
        "tool": "Backlog.md",
        "queries": [
            ("cfg-statuses", "filename:config.yml path:backlog statuses"),
            ("cfg-prefix", "filename:config.yml path:backlog task_prefix"),
            ("completed", "path:backlog/completed extension:md"),
            ("archive", "path:backlog/archive/tasks extension:md"),
            ("dot-tasks", "path:.backlog/tasks extension:md"),
            ("tasks", "path:backlog/tasks extension:md"),
        ],
        "root_re": r"^(?P<root>(?:.*/)?\.?backlog)/(?:tasks|completed|archive/tasks|drafts|config\.yml)(?:/|$)",
        "count": {
            "kind": "files",
            "open": ["tasks"],
            "closed": ["completed", "archive/tasks"],
            "other": ["drafts"],
            "name_re": r"\.md$",
        },
        "min_items": 20,
    },
    {
        "name": "beads",
        "tool": "Beads (bd) and its Rust port (br)",
        "queries": [
            ("issues", "path:.beads filename:issues.jsonl"),
            ("metadata", "path:.beads filename:metadata.json"),
            ("config", "path:.beads filename:config.yaml"),
            ("jsonl", "path:.beads extension:jsonl"),
        ],
        "root_re": r"^(?P<root>(?:.*/)?\.beads)/",
        "count": {
            "kind": "lines",
            "files": ["issues.jsonl", "beads.jsonl"],
            "dirs": ["issues"],
        },
        "report_re": r"(\.jsonl$|\.db$|^dolt$|^embeddeddolt$|^issues$)",
        "min_items": 20,
    },
]

SEARCH_CAP = 1000          # code search returns at most this many results per query
SIZE_TOP = 1 << 20         # size bisection covers 0..SIZE_TOP bytes, then size:>SIZE_TOP
SEARCH_GAP = 6.5           # seconds between code-search calls (limit: 10 per minute)
META_BATCH = 40
TREE_BATCH = 5
AGENT_FILES = ["CLAUDE.md", "AGENTS.md", ".claude", ".cursor", ".codex"]
FIXTURE_RE = re.compile(r"(^|/)(tests?|testdata|__tests__|fixtures?|examples?|demos?|templates?|samples?)(/|$)", re.I)

HERE = os.path.dirname(os.path.abspath(__file__))
LOCAL = os.path.join(os.path.dirname(HERE), "local")
CACHE = os.path.join(LOCAL, "search-cache")
TSV = os.path.join(LOCAL, "candidates.tsv")
METHOD = os.path.join(LOCAL, "candidates-method.md")
CONFIG = os.path.join(LOCAL, "find-config.json")

COLUMNS = ["store", "full_name", "default_branch", "backlog_path", "items", "items_exact",
           "open_dir_items", "stars", "pushed_at", "repo_size_kb", "agent_files", "own_tool",
           "beads_files", "notes", "qualifies", "why_not", "fork", "archived", "created_at",
           "found_by", "checked_at", "rank"]

REFRESH = False
_lock = threading.Lock()
_last_search = [0.0]
calls = {"search": 0, "graphql": 0, "cached": 0}
search_dates = set()


def log(*a):
    print(*a, file=sys.stderr, flush=True)


# --------------------------------------------------------------------------- cache

def cache_path(kind, key):
    h = hashlib.sha1(key.encode()).hexdigest()
    return os.path.join(CACHE, kind, h[:2], h + ".json.gz")


def cache_get(kind, key):
    p = cache_path(kind, key)
    if REFRESH or not os.path.exists(p):
        return None
    with gzip.open(p, "rt") as f:
        calls["cached"] += 1
        return json.load(f)


def cache_put(kind, key, value):
    p = cache_path(kind, key)
    os.makedirs(os.path.dirname(p), exist_ok=True)
    tmp = p + ".tmp%d" % threading.get_ident()
    with gzip.open(tmp, "wt") as f:
        json.dump({"request": key, "fetched_at": dt.datetime.utcnow().isoformat() + "Z", "answer": value}, f)
    os.replace(tmp, p)


# --------------------------------------------------------------------------- gh

def gh(args, stdin=None, timeout=90):
    """Run `gh api ...`; return (ok, stdout, stderr). Kills a hung call."""
    p = subprocess.Popen(["gh", "api"] + args, stdin=subprocess.PIPE if stdin else subprocess.DEVNULL,
                         stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, start_new_session=True)
    try:
        out, err = p.communicate(stdin, timeout=timeout)
    except subprocess.TimeoutExpired:
        p.kill()
        p.communicate()
        return False, "", "timeout"
    return p.returncode == 0, out, err


def search_page(q, page):
    key = "search/code?q=%s&per_page=100&page=%d" % (q, page)
    hit = cache_get("search", key)
    if hit is not None:
        search_dates.add(hit["fetched_at"][:10])
        return hit["answer"]
    for attempt in range(8):
        wait = SEARCH_GAP - (time.time() - _last_search[0])
        if wait > 0:
            time.sleep(wait)
        _last_search[0] = time.time()
        calls["search"] += 1
        ok, out, err = gh(["-X", "GET", "search/code", "-f", "q=" + q, "-f", "per_page=100", "-f", "page=%d" % page])
        if ok:
            ans = json.loads(out)
            # keep the raw answer minus the bulky repository owner blocks
            for it in ans.get("items", []):
                it.get("repository", {}).pop("owner", None)
            cache_put("search", key, ans)
            search_dates.add(dt.date.today().isoformat())
            return ans
        if "422" in err or "Cannot access beyond" in err:
            return None
        log("search retry", attempt, err.strip()[:160])
        time.sleep(60 if ("403" in err or "429" in err or "rate limit" in err.lower()) else 15)
    raise SystemExit("code search keeps failing; rerun later (the cache keeps what is done)")


def graphql(query, tries=6):
    for attempt in range(tries):
        with _lock:
            calls["graphql"] += 1
        ok, out, err = gh(["graphql", "--input", "-"], stdin=json.dumps({"query": query}), timeout=60)
        if out:
            try:
                d = json.loads(out)
                if d.get("data") is not None:
                    return d["data"]
            except ValueError:
                pass
        log("graphql retry", attempt, (err or out).strip()[:160])
        if attempt + 1 < tries:
            time.sleep(10 * (attempt + 1))
    return None


def esc(s):
    return s.replace("\\", "\\\\").replace('"', '\\"')


# --------------------------------------------------------------------------- search

def run_query(q, stats):
    """All hits of q, splitting by size past the 1,000-result cap."""
    hits = []

    def page_all(qq, first):
        hits.extend(first.get("items", []))
        n = len(first.get("items", []))
        page = 2
        while n == 100 and page <= SEARCH_CAP // 100:
            d = search_page(qq, page)
            if not d:
                break
            hits.extend(d.get("items", []))
            n = len(d.get("items", []))
            page += 1

    def leaf(qq):
        first = search_page(qq, 1)
        if first is None:
            return None
        stats["leaves"].append({"q": qq, "total": first["total_count"], "incomplete": first.get("incomplete_results", False)})
        return first

    def bisect(lo, hi):
        qq = "%s size:%d..%d" % (q, lo, hi)
        first = leaf(qq)
        if first is None:
            return
        if first["total_count"] > SEARCH_CAP and hi > lo:
            stats["leaves"].pop()
            mid = (lo + hi) // 2
            bisect(lo, mid)
            bisect(mid + 1, hi)
            return
        if first["total_count"] > SEARCH_CAP:
            stats["capped"].append({"q": qq, "total": first["total_count"]})
        page_all(qq, first)

    first = search_page(q, 1)
    stats["total"] = first["total_count"] if first else 0
    if first and first["total_count"] <= SEARCH_CAP:
        stats["leaves"].append({"q": q, "total": first["total_count"], "incomplete": first.get("incomplete_results", False)})
        page_all(q, first)
    elif first:
        bisect(0, SIZE_TOP)
        qq = "%s size:>%d" % (q, SIZE_TOP)
        f2 = leaf(qq)
        if f2:
            if f2["total_count"] > SEARCH_CAP:
                stats["capped"].append({"q": qq, "total": f2["total_count"]})
            page_all(qq, f2)
    stats["hits"] = len(hits)
    return hits


def search_store(store):
    root_re = re.compile(store["root_re"])
    found = {}   # repo -> {"roots": set, "found_by": set, "fork": bool}
    qstats = []
    seen = set()
    for qid, q in store["queries"]:
        st = {"id": qid, "q": q, "leaves": [], "capped": []}
        hits = run_query(q, st)
        repos = set()
        for it in hits:
            repo = it["repository"]["full_name"]
            m = root_re.match(it["path"])
            if not m:
                continue
            f = found.setdefault(repo, {"roots": set(), "found_by": set(), "fork": it["repository"].get("fork", False)})
            f["roots"].add(m.group("root"))
            f["found_by"].add(qid)
            repos.add(repo)
        st["repos"] = len(repos)
        st["new_repos"] = len(repos - seen)
        seen |= repos
        qstats.append(st)
        log("  %-14s total=%-6s hits=%-6s repos=%-5s leaves=%d capped=%d" %
            (qid, st["total"], st["hits"], len(repos), len(st["leaves"]), len(st["capped"])))
    return found, qstats


# --------------------------------------------------------------------------- facts

META_FIELDS = ("nameWithOwner isFork isArchived isTemplate stargazerCount pushedAt createdAt diskUsage "
               "defaultBranchRef{name} root: object(expression:\"HEAD:\"){... on Tree{entries{name type}}}")


def fetch_meta(repos, workers):
    out, todo = {}, []
    for r in repos:
        c = cache_get("meta", "meta:" + r)
        if c is not None:
            out[r] = c["answer"]
        else:
            todo.append(r)

    def job(chunk):
        parts = []
        for j, r in enumerate(chunk):
            o, n = r.split("/", 1)
            parts.append('r%d: repository(owner:"%s",name:"%s"){%s}' % (j, esc(o), esc(n), META_FIELDS))
        d = graphql("{" + " ".join(parts) + "}")
        if d is None:
            return {}
        res = {}
        for j, r in enumerate(chunk):
            v = d.get("r%d" % j)
            cache_put("meta", "meta:" + r, v)  # None = gone or private
            res[r] = v
        return res

    chunks = [todo[i:i + META_BATCH] for i in range(0, len(todo), META_BATCH)]
    with cf.ThreadPoolExecutor(workers) as ex:
        for k, res in enumerate(ex.map(job, chunks)):
            out.update(res)
            if k % 20 == 0:
                log("  meta %d/%d" % (k * META_BATCH, len(todo)))
    return out


def tree_fragment(store, roots, light=False):
    """GraphQL fields (aliases o0, o1, ...) that list what the store counts.

    light=True asks for names and types only: GitHub answers 502 when sizes or
    line counts are asked for folders of thousands of files."""
    c = store["count"]
    full = "entries{name type}" if light else "entries{name type size}"
    full_lines = "entries{name type}" if light else "entries{name type size lineCount}"
    objs, plan = [], []
    for root in sorted(roots):
        if c["kind"] == "files":
            subs = c["open"] + c["closed"] + c.get("other", [])
            for sub in subs:
                plan.append((root, sub))
                objs.append('o%d: object(expression:"HEAD:%s/%s"){... on Tree{%s}}'
                            % (len(plan) - 1, esc(root), esc(sub), full))
        else:
            plan.append((root, ""))
            objs.append('o%d: object(expression:"HEAD:%s"){... on Tree{%s}}'
                        % (len(plan) - 1, esc(root), full_lines))
            for sub in c.get("dirs", []):
                plan.append((root, sub))
                objs.append('o%d: object(expression:"HEAD:%s/%s"){... on Tree{entries{name type}}}'
                            % (len(plan) - 1, esc(root), esc(sub)))
    return " ".join(objs), plan


def tree_key(store, repo, roots):
    frag, _ = tree_fragment(store, roots)
    return "tree:%s:%s:%s" % (store["name"], repo, frag)


def fetch_trees(store, found, workers):
    out, todo = {}, []
    for r, f in found.items():
        c = cache_get("tree", tree_key(store, r, f["roots"]))
        if c is not None:
            out[r] = c
        else:
            todo.append(r)

    def one_batch(chunk, light=False, tries=6):
        parts = []
        for j, r in enumerate(chunk):
            o, n = r.split("/", 1)
            frag, _ = tree_fragment(store, found[r]["roots"], light)
            parts.append('r%d: repository(owner:"%s",name:"%s"){%s}' % (j, esc(o), esc(n), frag))
        return graphql("{" + " ".join(parts) + "}", tries)

    def per_folder(r):
        """Last resort: one light query per folder, assembled into one answer."""
        o, n = r.split("/", 1)
        frag, _ = tree_fragment(store, found[r]["roots"], light=True)
        ans = {}
        for f in re.findall(r'(o\d+): (object\(expression:"(?:[^"\\]|\\.)*"\)\{\.\.\. on Tree\{entries\{name type\}\}\})', frag):
            d = graphql('{r: repository(owner:"%s",name:"%s"){%s: %s}}' % (esc(o), esc(n), f[0], f[1]))
            if d is None:
                return None
            ans[f[0]] = (d.get("r") or {}).get(f[0])
        return {"r0": ans}

    def job(chunk):
        d = one_batch(chunk, tries=6 if len(chunk) > 1 else 2)
        if d is None and len(chunk) > 1:
            return dict(kv for r in chunk for kv in job([r]).items())
        if d is None:
            d = one_batch(chunk, light=True, tries=2)
        if d is None:
            d = per_folder(chunk[0])
        res = {}
        if d is None:
            return res
        for j, r in enumerate(chunk):
            key = tree_key(store, r, found[r]["roots"])
            cache_put("tree", key, d.get("r%d" % j))
            res[r] = {"answer": d.get("r%d" % j), "fetched_at": dt.datetime.utcnow().isoformat() + "Z"}
        return res

    chunks = [todo[i:i + TREE_BATCH] for i in range(0, len(todo), TREE_BATCH)]
    with cf.ThreadPoolExecutor(workers) as ex:
        for k, res in enumerate(ex.map(job, chunks)):
            out.update(res)
            if k % 100 == 0:
                log("  trees %d/%d" % (k * TREE_BATCH, len(todo)))
    return out


# --------------------------------------------------------------------------- rows

def count_root(store, root, objs):
    """-> dict(items, exact, open, notes, files, why) for one root."""
    c = store["count"]
    if c["kind"] == "files":
        name_re = re.compile(c["name_re"])

        def n(sub):
            es = objs.get((root, sub))
            return None if es is None else sum(1 for e in es if e["type"] == "blob" and name_re.search(e["name"]))
        counts = {s: n(s) for s in c["open"] + c["closed"] + c.get("other", [])}
        if all(v is None for k, v in counts.items() if k in c["open"] + c["closed"]):
            return {"items": 0, "exact": "yes", "open": 0, "files": "", "why": "no_data_file", "notes": ""}
        opened = sum(counts[s] or 0 for s in c["open"])
        closed = sum(counts[s] or 0 for s in c["closed"])
        notes = ",".join("%s=%d" % (s, v) for s, v in counts.items() if v)
        return {"items": opened + closed, "exact": "yes", "open": opened, "files": "", "why": "", "notes": notes}
    # kind "lines"
    es = objs.get((root, "")) or []
    by = {e["name"]: e for e in es}
    rep = re.compile(store.get("report_re", r"$^"))
    files = ",".join("%s:%s" % (e["name"], ("%sB" % e.get("size", "?")) if e["type"] == "blob" else "dir")
                     + ("/%dl" % e["lineCount"] if e.get("lineCount") is not None else "")
                     for e in es if rep.search(e["name"]))
    for fname in c["files"]:
        e = by.get(fname)
        if e and e["type"] == "blob":
            if e.get("lineCount") is not None:
                return {"items": e["lineCount"], "exact": "yes", "open": "", "files": files, "why": "", "notes": fname,
                        "size": e.get("size")}
            return {"items": None, "exact": "estimate", "open": "", "files": files, "why": "", "notes": fname + " (no lineCount)",
                    "size": e.get("size")}
    for sub in c.get("dirs", []):
        sub_es = objs.get((root, sub))
        if sub_es:
            return {"items": len(sub_es), "exact": "yes", "open": "", "files": files, "why": "",
                    "notes": "counted entries of %s/" % sub}
    names = set(by)
    if not es:
        why = "no_data_file"
    elif names & {"dolt", "embeddeddolt"}:
        why = "no_jsonl_dolt_only"
    elif any(n.endswith(".db") for n in names):
        why = "no_jsonl_db_only"
    else:
        why = "no_data_file"
    return {"items": 0, "exact": "yes", "open": "", "files": files, "why": why, "notes": ""}


def build_rows(store, found, meta, trees, own, today):
    rows = []
    bytes_per_line = []
    pending = []
    for repo, f in sorted(found.items()):
        m = meta.get(repo)
        base = {k: "" for k in COLUMNS}
        base.update(store=store["name"], full_name=repo, found_by=",".join(sorted(f["found_by"])),
                    own_tool="yes" if repo.lower() in own else "no")
        if not m:
            base.update(qualifies="no", why_not="gone_or_private", fork="", archived="")
            rows.append(base)
            continue
        if m.get("nameWithOwner") and m["nameWithOwner"] != repo:
            base["notes"] = "now " + m["nameWithOwner"]
        root_entries = {e["name"] for e in ((m.get("root") or {}).get("entries") or [])}
        base.update(default_branch=(m.get("defaultBranchRef") or {}).get("name", ""), stars=m["stargazerCount"],
                    pushed_at=m["pushedAt"] or "", repo_size_kb=m["diskUsage"] or 0, created_at=m["createdAt"] or "",
                    fork="yes" if m["isFork"] else "no", archived="yes" if m["isArchived"] else "no",
                    agent_files=",".join(a for a in AGENT_FILES if a in root_entries) or "none")
        t = trees.get(repo)
        if t is None:
            base.update(qualifies="no", why_not="not_checked")
            rows.append(base)
            continue
        base["checked_at"] = t["fetched_at"][:10]
        ans = t["answer"] or {}
        _, plan = tree_fragment(store, f["roots"])
        objs = {}
        for i, (root, sub) in enumerate(plan):
            o = ans.get("o%d" % i)
            objs[(root, sub)] = None if o is None else (o.get("entries") or [])
        counted = []
        for root in sorted(f["roots"]):
            r = count_root(store, root, objs)
            r["root"] = root
            r["fixture"] = bool(FIXTURE_RE.search(root))
            counted.append(r)
            if r["exact"] == "yes" and r["items"] and r.get("size"):
                bytes_per_line.append(r["size"] / r["items"])
        counted.sort(key=lambda r: (r["fixture"], r["why"] != "", -(r["items"] or 0)))
        best = counted[0]
        others = ["%s=%s" % (r["root"], r["items"]) for r in counted[1:]]
        base.update(backlog_path=best["root"], items=best["items"], items_exact=best["exact"],
                    open_dir_items=best["open"], beads_files=best["files"],
                    notes="; ".join(x for x in [base["notes"], best["notes"],
                                                ("other roots: " + ",".join(others)) if others else ""] if x))
        base["_why"] = best["why"]
        base["_fixture"] = best["fixture"]
        base["_template"] = bool(m.get("isTemplate"))
        base["_size"] = best.get("size")
        rows.append(base)
        if best["items"] is None:
            pending.append(base)
    bpl = statistics.median(bytes_per_line) if bytes_per_line else 1000.0
    for r in pending:
        if r["_size"] is None:
            r["items"], r["items_exact"], r["_why"] = 0, "unknown", "not_counted"
            r["notes"] += "; GitHub gave neither size nor line count"
            continue
        r["items"] = int(round(r["_size"] / bpl))
        r["notes"] += "; estimated at %.0f bytes/line" % bpl
    for r in rows:
        if r.get("qualifies"):
            continue
        why = []
        if r["fork"] == "yes":
            why.append("fork")
        if r["archived"] == "yes":
            why.append("archived")
        if r.pop("_template", False):
            why.append("template")
        if r.pop("_fixture", False):
            why.append("fixture_path")
        if r.get("_why"):
            why.append(r["_why"])
        elif (r["items"] or 0) < store["min_items"]:
            why.append("too_few_items")
        r["why_not"] = ",".join(why)
        r["qualifies"] = "no" if why else "yes"
    for r in rows:
        for k in [k for k in r if k.startswith("_")]:
            del r[k]
    rank_rows([r for r in rows if r["qualifies"] == "yes"], today)
    return rows


def rank_key(r, today):
    open_proxy = r["open_dir_items"] if r["open_dir_items"] != "" else r["items"]
    open_proxy = int(open_proxy or 0)
    try:
        age = (today - dt.date.fromisoformat(r["pushed_at"][:10])).days
    except ValueError:
        age = 10 ** 6
    recency = 3 if age <= 90 else 2 if age <= 180 else 1 if age <= 365 else 0
    agents = 0 if r["agent_files"] in ("", "none") else len(r["agent_files"].split(","))
    return (-int(math.log2(open_proxy + 1)), -recency, -agents, -open_proxy, r["full_name"].lower())


def rank_rows(rows, today):
    for i, r in enumerate(sorted(rows, key=lambda r: rank_key(r, today)), 1):
        r["rank"] = i


# --------------------------------------------------------------------------- output

def merge_tsv(new_rows, stores_done):
    old = []
    if os.path.exists(TSV):
        with open(TSV, newline="") as f:
            old = [r for r in csv.DictReader(f, delimiter="\t") if r["store"] not in stores_done]
    rows = old + new_rows

    def order(r):
        return (r["store"], 0 if r.get("rank") not in ("", None) else 1, int(r["rank"] or 0) if str(r.get("rank", "")).isdigit() else 0,
                r["full_name"].lower())
    rows.sort(key=order)
    tmp = TSV + ".tmp"
    with open(tmp, "w", newline="") as f:
        w = csv.DictWriter(f, fieldnames=COLUMNS, delimiter="\t", extrasaction="ignore", lineterminator="\n")
        w.writeheader()
        for r in rows:
            w.writerow({k: ("" if r.get(k) is None else r.get(k)) for k in COLUMNS})
    os.replace(tmp, TSV)
    return rows


def write_method(all_rows, today):
    stats = {}
    for s in STORES:
        p = os.path.join(CACHE, "stats-%s.json" % s["name"])
        if os.path.exists(p):
            stats[s["name"]] = json.load(open(p))
    L = ["# Candidate repositories: how the list was made", "",
         "Generated by `corpus/find/find.py`; do not edit by hand. Read-only GitHub API calls through the",
         "authenticated `gh` command: REST code search (`search/code`, 100 results a page, at most 10 pages",
         "per query) and GraphQL for repository facts and folder listings. Nothing was cloned.", ""]
    for name, st in stats.items():
        store = next(s for s in STORES if s["name"] == name)
        rows = [r for r in all_rows if r["store"] == name]
        q = [r for r in rows if r["qualifies"] == "yes"]
        L += ["## %s (`%s`)" % (store["tool"], name), "",
              "Searched on %s; facts and folder listings checked on %s." % (st["searched_on"], st["checked_on"]), "",
              "Queries run in this order; *new* counts repositories no earlier query had found.", "",
              "| id | query | raw hits (total_count) | hits fetched | repositories | new | size splits | capped leaves |",
              "|---|---|---|---|---|---|---|---|"]
        for x in st["queries"]:
            L.append("| %s | `%s` | %s | %s | %s | %s | %d | %d |" % (x["id"], x["q"], x["total"], x["hits"], x["repos"],
                                                             x.get("new_repos", ""),
                                                             len(x["leaves"]), len(x["capped"])))
        lost = sum(c["total"] - SEARCH_CAP for x in st["queries"] for c in x["capped"])
        incomplete = sum(1 for x in st["queries"] for lf in x["leaves"] if lf.get("incomplete"))
        why = {}
        for r in rows:
            for w in filter(None, r["why_not"].split(",")):
                why[w] = why.get(w, 0) + 1
        L += ["", "- Distinct repositories seen: %d; qualifying: %d." % (len(rows), len(q)),
              "- Not qualifying, by reason (a row can have several): " +
              (", ".join("%s %d" % kv for kv in sorted(why.items(), key=lambda kv: -kv[1])) or "none") + ".",
              "- Limits: a query over %d hits is split into `size:lo..hi` ranges (bisection over 0..%d bytes, then"
              % (SEARCH_CAP, SIZE_TOP),
              "  `size:>%d`) until each part is under the cap. Parts that could not be split further and still" % SIZE_TOP,
              "  exceeded it: %d, leaving about %d hits unreachable. Parts GitHub marked incomplete: %d."
              % (sum(len(x["capped"]) for x in st["queries"]), lost, incomplete),
              "  Code search covers only default branches of repositories GitHub has indexed, and skips forks.", ""]
    L += ["## Filter", "",
          "A row qualifies when the repository is public and reachable, not a fork, not archived, not a",
          "template repository, its backlog folder is not under a tests/fixtures/examples/demo/templates path,",
          "the store's data file is present, and it holds at least the store's minimum of items (20). Items:",
          "Backlog.md counts Markdown files in `tasks/`, `completed/` and `archive/tasks/` (`open_dir_items` is",
          "`tasks/` alone; drafts are noted, not counted); Beads counts lines of `.beads/issues.jsonl` (or",
          "`beads.jsonl`) by GitHub's lineCount, estimated from file size when GitHub gives no count",
          "(`items_exact=estimate`). The tools' own repositories (`own_tool=yes`, named in",
          "`corpus/local/find-config.json`) qualify by the same rule and are not ranked above others.",
          "Rows that do not qualify stay in the file with `why_not`, so the filter can change without a new search.", "",
          "## Rank", "",
          "Within each store, qualifying rows are sorted by, in order: (1) open items in powers of two,",
          "floor(log2(open+1)), larger first, where open is `open_dir_items` and, for stores without an open",
          "count (Beads: status needs the file's content), `items`; (2) recency of `pushed_at` against the run",
          "date: within 90 days, 180, 365, older; (3) number of coding-agent files at the root (CLAUDE.md,",
          "AGENTS.md, .claude, .cursor, .codex); (4) exact open count; (5) name. Stars are not used.", ""]
    with open(METHOD, "w") as f:
        f.write("\n".join(L))


def main():
    global REFRESH
    ap = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    ap.add_argument("--store", action="append", help="store name (repeatable); default all")
    ap.add_argument("--refresh", action="store_true", help="ignore the cache and ask the API again")
    ap.add_argument("--workers", type=int, default=6, help="parallel GraphQL requests")
    a = ap.parse_args()
    REFRESH = a.refresh
    names = a.store or [s["name"] for s in STORES]
    unknown = set(names) - {s["name"] for s in STORES}
    if unknown:
        raise SystemExit("unknown store: %s" % ", ".join(sorted(unknown)))
    cfg = json.load(open(CONFIG)) if os.path.exists(CONFIG) else {}
    today = dt.date.today()
    for store in [s for s in STORES if s["name"] in names]:
        log("== %s: search" % store["name"])
        found, qstats = search_store(store)
        own = {r.lower() for r in cfg.get("own_tool", {}).get(store["name"], [])}
        for r in cfg.get("own_tool", {}).get(store["name"], []) + cfg.get("extra_repos", {}).get(store["name"], []):
            found.setdefault(r, {"roots": set(), "found_by": set(), "fork": False})["found_by"].add("config")
        for r, f in found.items():
            if not f["roots"]:
                f["roots"] = set(cfg.get("default_roots", {}).get(store["name"], []))
        log("== %s: %d repositories; facts" % (store["name"], len(found)))
        meta = fetch_meta(sorted(found), a.workers)
        live = {r: f for r, f in found.items() if meta.get(r) and f["roots"]}
        log("== %s: folder listings" % store["name"])
        trees = fetch_trees(store, live, a.workers)
        rows = build_rows(store, found, meta, trees, own, today)
        span = lambda ds: (min(ds) + (" to " + max(ds) if max(ds) != min(ds) else "")) if ds else today.isoformat()
        st = {"searched_on": span(search_dates),
              "checked_on": span({t["fetched_at"][:10] for t in trees.values()}), "queries": qstats}
        search_dates.clear()
        os.makedirs(CACHE, exist_ok=True)
        json.dump(st, open(os.path.join(CACHE, "stats-%s.json" % store["name"]), "w"), indent=1)
        q = sum(1 for r in rows if r["qualifies"] == "yes")
        all_rows = merge_tsv(rows, {store["name"]})   # written after each store
        write_method(all_rows, today)
        print("%s\tseen=%d\tqualifying=%d" % (store["name"], len(rows), q), flush=True)
    print("calls: search=%d graphql=%d cached=%d" % (calls["search"], calls["graphql"], calls["cached"]))
    print("wrote", TSV)
    print("wrote", METHOD)


if __name__ == "__main__":
    main()
