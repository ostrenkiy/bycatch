#!/usr/bin/env python3
"""Measure the duplicate findings of a run against the labeled pairs.

    python3 corpus/bench/measure.py RUN_DIR BENCH_DIR [RUN_DIR BENCH_DIR ...] [--repos A-B]

RUN_DIR is a corpus run made with the detector under test (its repos/NNN.json hold the
findings and every candidate); BENCH_DIR holds the benchmark.jsonl labeled for the same
list of repositories. Several pairs of directories are measured as one set. BENCH_DIR:A-B
keeps the repositories whose number in the list lies in that range, which is how the
tuning side and the held-out side are told apart when one list holds both; --repos=A-B
does the same for every pair of directories. BENCH_DIR+BENCH_DIR reads the labels of
several directories for one run: the pool, and the pairs another detector reported
outside it, labeled later.

A reported pair that has no label is counted as "not labeled" and left out of the rates:
a detector that reports pairs outside the labeled pool needs those pairs labeled first.

Prints, for what the check reports and for what the ranker alone calls strong:
how many reported pairs are the same work, overlap or different work, and how many of
the labeled duplicates were reported. Pools that were sampled, not labeled whole, are
counted both as they are and weighted by one over the share that was labeled.
"""
import collections, glob, json, os, sys


def lines(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(l) for l in f if l.strip()]


def wilson(k, n):
    """A 95% interval for k of n."""
    if n == 0:
        return (0.0, 1.0)
    z = 1.96
    p = k / n
    d = 1 + z * z / n
    c = p + z * z / (2 * n)
    h = z * ((p * (1 - p) + z * z / (4 * n)) / n) ** 0.5
    return (max(0.0, (c - h) / d), min(1.0, (c + h) / d))


def pct(k, n):
    lo, hi = wilson(k, n)
    return "%d of %d (%.0f%%, 95%% interval %.0f%% to %.0f%%)" % (k, n, 100 * k / n if n else 0, 100 * lo, 100 * hi)


def main(argv):
    args = [a for a in argv if not a.startswith("--")]
    lo, hi = 1, 10 ** 9
    for a in argv:
        if a.startswith("--repos="):
            lo, hi = (int(x) for x in a.split("=", 1)[1].split("-"))
    if len(args) < 2 or len(args) % 2:
        raise SystemExit(__doc__)

    reported, strong = set(), set()          # (set index, repo number, a, b)
    labels = {}                               # same key -> row of benchmark.jsonl
    pools = collections.Counter()             # (stratum) -> pairs in the pool, when the bench says
    repos, version = set(), set()
    glo, ghi = lo, hi
    for si in range(0, len(args), 2):
        run, bench = args[si], args[si + 1]
        lo, hi = glo, ghi
        if ":" in bench:  # BENCH:A-B keeps the repositories A to B of this pair of directories
            bench, span = bench.rsplit(":", 1)
            lo, hi = (int(x) for x in span.split("-"))
        for path in sorted(glob.glob(os.path.join(run, "repos", "*.json"))):
            r = json.load(open(path, encoding="utf-8"))
            if not r.get("report") or not (lo <= r["n"] <= hi):
                continue
            repos.add((si, r["n"]))
            version.add(r["report"]["version"])
            for f in r["report"]["findings"]:
                if f["kind"] == "likely-duplicates":  # up to health-4
                    reported.add((si, r["n"]) + tuple(sorted(f["ids"])))
            for c in r["report"].get("candidates") or []:
                if c["strong"] and not c.get("series"):  # what a check would name; since health-5 no finding
                    reported.add((si, r["n"]) + tuple(sorted((c["a"], c["b"]))))
                if c["strong"]:
                    strong.add((si, r["n"]) + tuple(sorted((c["a"], c["b"]))))
        for part in bench.split("+"):
            for row in lines(os.path.join(part, "benchmark.jsonl")):
                if lo <= row["repo_n"] <= hi and row.get("label"):
                    labels[(si, row["repo_n"]) + tuple(sorted((row["a"], row["b"])))] = row
            stats = os.path.join(part, "pool.json")
            if os.path.exists(stats):
                for k, v in json.load(open(stats)).items():
                    pools[k] += v

    print("detector %s; %d repositories; %d labeled pairs" % (", ".join(sorted(version)), len(repos), len(labels)))
    by = collections.Counter(r["label"] for r in labels.values())
    print("labels: same %d, overlap %d, different %d" % (by["same"], by["overlap"], by["different"]))
    same = [k for k, r in labels.items() if r["label"] == "same"]
    over = [k for k, r in labels.items() if r["label"] == "overlap"]

    for name, got in (("the check reports", reported), ("the ranker alone calls strong (v1)", strong)):
        lab = collections.Counter(labels[k]["label"] for k in got if k in labels)
        unl = sum(1 for k in got if k not in labels)
        n = sum(lab.values())
        print("\n%s: %d pairs%s" % (name, len(got), ", %d of them not labeled" % unl if unl else ""))
        print("  same work            %s" % pct(lab["same"], n))
        print("  same or overlapping  %s" % pct(lab["same"] + lab["overlap"], n))
        print("  different work       %s" % pct(lab["different"], n))
        hit = sum(1 for k in same if k in got)
        print("  of the labeled duplicates, reported: %s" % pct(hit, len(same)))
        hit2 = sum(1 for k in same + over if k in got)
        print("  of the labeled duplicates and overlaps, reported: %s" % pct(hit2, len(same) + len(over)))
        if unl:
            for k in sorted(k for k in got if k not in labels)[:20]:
                print("    not labeled: repository %d of set %d: %s ~ %s" % (k[1], k[0] // 2 + 1, k[2], k[3]))

    print("\nwhere the labeled duplicates came from (stratum: same / labeled)")
    st = collections.Counter(); st_same = collections.Counter()
    for r in labels.values():
        st[r["stratum"]] += 1
        st_same[r["stratum"]] += r["label"] == "same"
    for s in sorted(st):
        print("  %-10s %3d / %4d" % (s, st_same[s], st[s]))


if __name__ == "__main__":
    main(sys.argv[1:])
