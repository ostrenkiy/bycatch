#!/usr/bin/env python3
"""A lean labeling pool for a large batch of repositories, and its sheets.

The first benchmark labeled whole every pair with similar titles and every pair the
lexical ranker scored just below its strong line. Over hundreds of repositories that is
thousands of pairs, nearly all different work. This keeps the pairs that the first
benchmark showed can be duplicates and drops the rest unread:

    python3 corpus/bench/lean.py pool ALL_DIR EMB_RUN OUT_DIR [EXTRA_DIR ...]

ALL_DIR is a pool written by `go run ./corpus/bench -full trigram,weak-high
-only strong,trigram,weak-high,body,random`; EMB_RUN is a corpus run of the same list
made with the embeddings ranker. Kept: every pair the lexical ranker calls strong; the
samples of similar bodies and of random pairs; and of the pairs with similar titles or a
lexical score just below the line, those the embeddings model puts at COS_FLOOR or more,
at most CAP of each kind per repository, the closest first. (In the first benchmark that
floor kept 16 of the 17 duplicates those two kinds held, and it halves the second kind.)
Each EXTRA_DIR adds its pairs.jsonl and sheet.jsonl whole: the pairs another detector
reports, written by `go run ./corpus/bench -unlabeled`. OUT_DIR gets pairs.jsonl,
sheet.jsonl and the sheet in parts, sheet-1-N.jsonl, for the first labeler.

    python3 corpus/bench/lean.py check DIR RUN [RUN ...] [--same=N]

After the first labeler: writes sheet-2-N.jsonl for a second reader, who works blind.
On it are every pair the first called same or overlap, every pair one of the runs
reports (those decide precision), and a seeded sample of the rest; items swapped.
With --same=N only a seeded sample of N of the pairs called same is read again, for a
pool that holds reported pairs only and where most of them are one title filed twice.

    python3 corpus/bench/lean.py splits DIR

After the second: writes sheet-3-1.jsonl with the pairs the two split on, for a third
reader, and, once labels-3-1.jsonl exists, adjudicated.jsonl with the label two of the
three gave. A pair on which all three differ is listed and left open.

Everything read and written here holds other people's backlog text and stays under
corpus/local.
"""
import collections, glob, json, os, random, sys

COS_FLOOR = 0.80
CAP = 20
PART = 100       # pairs on one sheet
COLD = 60        # pairs the first labeler called different that a second reader sees


def lines(path):
    with open(path, encoding="utf-8") as f:
        return [json.loads(l) for l in f if l.strip()]


def write(path, rows):
    with open(path, "w", encoding="utf-8") as f:
        for r in rows:
            f.write(json.dumps(r, ensure_ascii=False) + "\n")


def key(repo, a, b):
    return (repo,) + tuple(sorted((a, b)))


def run_pairs(run):
    """(cosine or score of every candidate, the pairs the run reports)."""
    score, reported = {}, set()
    for path in glob.glob(os.path.join(run, "repos", "*.json")):
        r = json.load(open(path, encoding="utf-8"))
        if not r.get("report"):
            continue
        for c in r["report"]["candidates"]:
            k = key(r["n"], c["a"], c["b"])
            score[k] = c["score"]
            if c["strong"] and not c.get("series"):
                reported.add(k)
    return score, reported


def parts(d, who, sheet):
    for old in glob.glob(os.path.join(d, "sheet-%s-*.jsonl" % who)):
        os.remove(old)
    n = 0
    for at in range(0, len(sheet), PART):
        n += 1
        write(os.path.join(d, "sheet-%s-%d.jsonl" % (who, n)), sheet[at:at + PART])
    return n


def pool(all_dir, emb_run, out, extras):
    cos, _ = run_pairs(emb_run)
    pairs = lines(os.path.join(all_dir, "pairs.jsonl"))
    sheet = {s["pair"]: s for s in lines(os.path.join(all_dir, "sheet.jsonl"))}
    keep, by = [], collections.defaultdict(list)
    for p in pairs:
        p["cosine"] = round(cos.get(key(p["repo_n"], p["a"], p["b"]), 0.0), 4)
        if p["stratum"] in ("trigram", "weak-high"):
            if p["cosine"] >= COS_FLOOR:
                by[(p["repo_n"], p["stratum"])].append(p)
        else:
            keep.append(p)
    capped = 0
    for group in by.values():
        group.sort(key=lambda p: (-p["cosine"], p["pair"]))
        keep += group[:CAP]
        capped += max(0, len(group) - CAP)
    rows = [sheet[p["pair"]] for p in keep]
    for extra in extras:
        more = lines(os.path.join(extra, "pairs.jsonl"))
        for p in more:
            p["stratum"] = "embed"
            p["cosine"] = round(cos.get(key(p["repo_n"], p["a"], p["b"]), 0.0), 4)
        keep += more
        rows += lines(os.path.join(extra, "sheet.jsonl"))
    order = list(range(len(keep)))
    random.Random(20261220).shuffle(order)
    keep, rows = [keep[i] for i in order], [rows[i] for i in order]
    os.makedirs(out, exist_ok=True)
    write(os.path.join(out, "pairs.jsonl"), keep)
    write(os.path.join(out, "sheet.jsonl"), rows)
    n = parts(out, "1", rows)
    by_stratum = collections.Counter(p["stratum"] for p in keep)
    print("%d of %d pairs kept (%d over the cap of %d a repository), %d repositories, %d sheets" % (
        len(keep), len(pairs) + sum(by_stratum[s] for s in ("embed",)), capped, CAP, len({p["repo_n"] for p in keep}), n))
    for s in sorted(by_stratum):
        print("  %-10s %4d" % (s, by_stratum[s]))


def labels(d):
    got = collections.defaultdict(dict)
    for path in sorted(glob.glob(os.path.join(d, "labels-*-*.jsonl"))):
        who = os.path.basename(path).split("-")[1]
        for row in lines(path):
            got[row["pair"]][who] = str(row.get("label", "")).strip().lower()
    return got


def check(d, runs, same_sample=None):
    reported = set()
    for run in runs:
        reported |= run_pairs(run)[1]
    pairs = {p["pair"]: p for p in lines(os.path.join(d, "pairs.jsonl"))}
    sheet = {s["pair"]: s for s in lines(os.path.join(d, "sheet.jsonl"))}
    got = labels(d)
    missing = [p for p in pairs if "1" not in got[p]]
    if missing:
        raise SystemExit("%d pairs have no label of the first labeler, e.g. %s" % (len(missing), missing[:5]))
    hot = sorted(p for p in pairs if got[p]["1"] != "different")
    decisive = sorted(p for p in pairs if got[p]["1"] == "different" and key(pairs[p]["repo_n"], pairs[p]["a"], pairs[p]["b"]) in reported)
    cold = sorted(p for p in pairs if p not in set(hot) and p not in set(decisive))
    rng = random.Random(20261221)
    if same_sample is not None:
        same = [p for p in hot if got[p]["1"] == "same"]
        hot = [p for p in hot if got[p]["1"] != "same"] + sorted(rng.sample(same, min(same_sample, len(same))))
    pick = hot + decisive + rng.sample(cold, min(COLD, len(cold)))
    rng.shuffle(pick)
    n = parts(d, "2", [{"pair": p, "a": sheet[p]["b"], "b": sheet[p]["a"]} for p in pick])
    print("%d pairs for the second reader on %d sheets: %d called same or overlap, %d reported and called different, %d of the other %d" % (
        len(pick), n, len(hot), len(decisive), len(pick) - len(hot) - len(decisive), len(cold)))


def splits(d):
    sheet = {s["pair"]: s for s in lines(os.path.join(d, "sheet.jsonl"))}
    got = labels(d)
    split = sorted(p for p, v in got.items() if "2" in v and v["1"] != v["2"])
    third = os.path.join(d, "labels-3-1.jsonl")
    if not os.path.exists(third):
        rng = random.Random(20261222)
        rng.shuffle(split)
        write(os.path.join(d, "sheet-3-1.jsonl"), [sheet[p] for p in split])
        print("%d pairs the two readers split on, in sheet-3-1.jsonl" % len(split))
        return
    out, open_ = [], []
    for p in split:
        votes = collections.Counter(got[p].get(w) for w in ("1", "2", "3") if got[p].get(w))
        label, n = votes.most_common(1)[0]
        if n >= 2:
            out.append({"pair": p, "label": label, "reason": "two of three readers (%s)" % " / ".join(got[p].get(w, "-") for w in ("1", "2", "3"))})
        else:
            open_.append(p)
    write(os.path.join(d, "adjudicated.jsonl"), out)
    print("%d split pairs settled by the third reader, %d left open: %s" % (len(out), len(open_), " ".join(open_)))


if __name__ == "__main__":
    a = sys.argv[1:]
    if len(a) >= 4 and a[0] == "pool":
        pool(a[1], a[2], a[3], a[4:])
    elif len(a) >= 3 and a[0] == "check":
        n = [int(x.split("=")[1]) for x in a if x.startswith("--same=")]
        check(a[1], [x for x in a[2:] if not x.startswith("--")], n[0] if n else None)
    elif len(a) == 2 and a[0] == "splits":
        splits(a[1])
    else:
        raise SystemExit(__doc__)
