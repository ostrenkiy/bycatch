#!/usr/bin/env python3
"""Merge the labels of two labelers into one proposed benchmark.

    python3 corpus/bench/merge.py corpus/local/bench

Reads pairs.jsonl and sheet.jsonl (and more-pairs.jsonl, more-sheet.jsonl when a later
addition exists), every labels-W-N.jsonl (part N of labeler W) in the directory and, if
it is there, adjudicated.jsonl (one line per pair the two disagreed on, with the
label a third reader settled on). Writes:

    benchmark.jsonl    every pair with both labels, the proposed label and how it was reached
    disagreements.md   the pairs the two labelers split on, for the third reader
    review.md          a sheet for the owner: every pair proposed as same or overlap, and a
                       seeded sample of the rest, each with a line to confirm or correct

With --check-sheet it writes check-sheet.jsonl instead: for the pairs only one labeler
has seen, every pair called same or overlap and a seeded sample of those called
different, for a second labeler.

Every label here is a proposal until the owner has confirmed a part: benchmark.jsonl
says so in each line ("confirmed": false).
"""
import collections, glob, json, os, random, sys

LABELS = ("same", "overlap", "different")


def lines(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(l) for l in f if l.strip()]


def labels(d):
    """Every label in the directory: pair -> {labeler: row}. A file labels-W-N.jsonl is
    part N of labeler W."""
    out = collections.defaultdict(dict)
    for path in sorted(glob.glob(os.path.join(d, "labels-*-*.jsonl"))):
        who = os.path.basename(path).split("-")[1]
        for row in lines(path):
            lab = str(row.get("label", "")).strip().lower()
            if lab not in LABELS:
                raise SystemExit("%s: pair %s has the label %r" % (path, row.get("pair"), row.get("label")))
            if who in out[row["pair"]]:
                raise SystemExit("%s: pair %s is labeled twice by labeler %s" % (path, row["pair"], who))
            row["label"] = lab
            out[row["pair"]][who] = row
    return out


def both(d, name):
    """A file of the first sample and, when it is there, of the later addition."""
    rows = lines(os.path.join(d, name))
    more = os.path.join(d, "more-" + name)
    if os.path.exists(more):
        rows += lines(more)
    return rows


def check_sheet(d, extra):
    """For pairs that one labeler has seen: a sheet for a second one, with every pair the
    first called same or overlap and a seeded sample of those called different."""
    sheet = {s["pair"]: s for s in both(d, "sheet.jsonl")}
    got = labels(d)
    once = {p: next(iter(v.values())) for p, v in got.items() if len(v) == 1}
    hot = sorted(p for p, r in once.items() if r["label"] != "different")
    cold = sorted(p for p, r in once.items() if r["label"] == "different")
    rng = random.Random(20261216)
    pick = hot + rng.sample(cold, min(extra, len(cold)))
    rng.shuffle(pick)
    with open(os.path.join(d, "check-sheet.jsonl"), "w", encoding="utf-8") as f:
        for p in pick:
            f.write(json.dumps({"pair": p, "a": sheet[p]["b"], "b": sheet[p]["a"]}, ensure_ascii=False) + "\n")
    print("check-sheet.jsonl: %d pairs (%d called same or overlap, %d of %d called different)" % (
        len(pick), len(hot), len(pick) - len(hot), len(cold)))


def item(x):
    head = "**%s** %s  \n_%s%s%s_" % (x["id"], x["title"], x["status"],
                                      ", parent " + x["parent"] if x.get("parent") else "",
                                      ", created " + x["created"] if x.get("created") else "")
    body = " ".join(x.get("body", "").split())
    if len(body) > 420:
        body = body[:420] + " […]"
    crit = "".join("\n  - " + c for c in x.get("criteria", [])[:3])
    return head + ("\n\n" + body if body else "") + ("\n\n  criteria:" + crit if crit else "")


def main(d):
    pairs = {p["pair"]: p for p in both(d, "pairs.jsonl")}
    sheet = {s["pair"]: s for s in both(d, "sheet.jsonl")}
    got = labels(d)
    missing = [p for p in pairs if p not in got]
    if missing:
        raise SystemExit("%d pairs have no label yet, e.g. %s" % (len(missing), missing[:5]))
    settled = {}
    adj = os.path.join(d, "adjudicated.jsonl")
    if os.path.exists(adj):
        settled = {r["pair"]: r for r in lines(adj)}

    rows, split = [], []
    table = collections.Counter()
    one, two = {}, {}
    for pid in sorted(pairs):
        p = pairs[pid]
        mine = [got[pid][w] for w in sorted(got[pid])]
        row = {"pair": pid, "repo_n": p["repo_n"], "a": p["a"], "b": p["b"], "stratum": p["stratum"],
               "sources": p["sources"], "ranker_score": p["ranker_score"], "ranker_strong": p["ranker_strong"],
               "labels": [m["label"] for m in mine], "confirmed": False}
        if len(mine) >= 2:
            one[pid], two[pid] = mine[0], mine[1]
            table[(mine[0]["label"], mine[1]["label"])] += 1
        if len(set(row["labels"])) == 1:
            row["label"], row["how"] = mine[0]["label"], "both labelers" if len(mine) >= 2 else "one labeler"
        elif pid in settled:
            row["label"], row["how"] = settled[pid]["label"], "third reader"
        else:
            row["label"], row["how"] = None, "open"
            split.append(pid)
        rows.append(row)

    n = sum(table.values()) or 1
    agree = sum(v for (x, y), v in table.items() if x == y)
    # Cohen's kappa over the three labels.
    pe = sum((sum(v for (x, _), v in table.items() if x == l) / n) * (sum(v for (_, y), v in table.items() if y == l) / n) for l in LABELS)
    kappa = (agree / n - pe) / (1 - pe) if pe < 1 else 1.0
    print("%d pairs, %d of them seen by two labelers, who agree on %d (%.1f%%), kappa %.2f" % (len(rows), n, agree, 100 * agree / n, kappa))
    print("labeler 1 \\ labeler 2   " + "  ".join("%9s" % l for l in LABELS))
    for x in LABELS:
        print("%-22s " % x + "  ".join("%9d" % table[(x, y)] for y in LABELS))
    print("split and not settled yet: %d" % len(split))

    with open(os.path.join(d, "benchmark.jsonl"), "w", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")

    with open(os.path.join(d, "disagreements.md"), "w", encoding="utf-8") as f:
        f.write("# Pairs the two labelers split on\n\n")
        for r in rows:
            if len(set(r["labels"])) == 1:
                continue
            s = sheet[r["pair"]]
            f.write("## %s — %s%s\n\n" % (r["pair"], " / ".join(r["labels"]), "  → " + r["label"] if r["label"] else ""))
            f.write("1: %s  \n2: %s\n\n" % (one[r["pair"]].get("reason", ""), two[r["pair"]].get("reason", "")))
            f.write(item(s["a"]) + "\n\n" + item(s["b"]) + "\n\n")

    done = [r for r in rows if r["label"]]
    by = collections.Counter((r["stratum"], r["label"]) for r in done)
    strata = sorted({r["stratum"] for r in rows})
    print("\nproposed labels by where the pair came from")
    print("%-10s " % "stratum" + "  ".join("%9s" % l for l in LABELS) + "      total")
    for st in strata:
        print("%-10s " % st + "  ".join("%9d" % by[(st, l)] for l in LABELS) + "  %9d" % sum(by[(st, l)] for l in LABELS))

    rng = random.Random(20261215)
    hot = [r for r in done if r["label"] != "different"]
    rest = [r for r in done if r["label"] == "different"]
    rng.shuffle(rest)
    strong_diff = [r for r in rest if r["ranker_strong"]][:15]
    other_diff = [r for r in rest if not r["ranker_strong"]][:15]
    with open(os.path.join(d, "review.md"), "w", encoding="utf-8") as f:
        f.write("# Proposed labels for the owner to confirm\n\n")
        f.write("Every pair proposed as `same` or `overlap` (%d), then %d pairs proposed as `different`:\n"
                "%d that the check reports as likely duplicates and %d that it does not. Write `ok` or the\n"
                "right label after `owner:`. Labels: same (close one as a duplicate), overlap (merge or\n"
                "link), different (leave both).\n\n" % (len(hot), len(strong_diff) + len(other_diff), len(strong_diff), len(other_diff)))
        for title, group in (("Proposed as same or overlap", hot), ("Proposed as different, reported by the check", strong_diff),
                             ("Proposed as different, not reported", other_diff)):
            f.write("# %s\n\n" % title)
            for r in group:
                s = sheet[r["pair"]]
                f.write("## %s — proposed: %s (%s; labelers said %s)\n\nowner:\n\n" % (
                    r["pair"], r["label"], r["how"], " / ".join(r["labels"])))
                f.write(item(s["a"]) + "\n\n" + item(s["b"]) + "\n\n---\n\n")
    print("\nreview.md: %d pairs for the owner" % (len(hot) + len(strong_diff) + len(other_diff)))


if __name__ == "__main__":
    args = [a for a in sys.argv[1:] if not a.startswith("--")]
    where = args[0] if args else os.path.join("corpus", "local", "bench")
    if "--check-sheet" in sys.argv:
        check_sheet(where, 80)
    else:
        main(where)
