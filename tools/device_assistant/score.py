"""Measure retrieval separately from intent. Never send the predictions to devices."""
import json
from pathlib import Path
import numpy as np

from prepare import examples, ROOT
from resolve import resolve


def unit(x):
    n = np.linalg.norm(x, axis=1, keepdims=True)
    assert np.isfinite(n).all() and n.min() > 0
    return x / n


def top(labels, scores):
    by_id = {}
    for label, score in zip(labels, scores):
        by_id[label] = max(by_id.get(label, -1.), float(score))
    return sorted(by_id.items(), key=lambda t: -t[1])


def evaluate(matrix):
    _, ids, intents, cases = examples()
    catalog = {v["id"]: v for v in json.loads((ROOT / "cases.json").read_text())["devices"]}
    results = []
    for case, query in zip(cases, matrix[-len(cases):]):
        scores = matrix[:-len(cases)] @ query
        devices = top(ids, scores[:len(ids)])
        actions = top(intents, scores[len(ids):])
        results.append(dict(**case, candidates=[d for d, _ in devices[:3]],
                            resolved=resolve(case["text"], devices, catalog),
                            first_score=round(devices[0][1], 5), gap=round(devices[0][1]-devices[1][1], 5),
                            guessed_intent=actions[0][0]))
    stats = {}
    for test, name in [(False, "initial"), (True, "holdout")]:
        selected = [r for r in results if r.get("holdout", False) == test]
        clear = [r for r in selected if r["device"]]
        uncertain = [r for r in selected if not r["device"]]
        correct = [r for r in clear if r["resolved"] and all(r["resolved"][k] == r[k] for k in ("device", "intent"))]
        stats[name] = dict(n=len(clear), matched=len(correct), deferred=sum(not r["resolved"] for r in clear),
                           uncertain=len(uncertain), rejected=sum(not r["resolved"] for r in uncertain))
    for group in ["direct", "paraphrase", "contrast", "all_clear"]:
        rows = [r for r in results if r["device"] and group in (r["group"], "all_clear")]
        stats[group] = dict(n=len(rows), correct_device=sum(r["device"]==r["candidates"][0] for r in rows),
            device_in_three=sum(r["device"] in r["candidates"] for r in rows),
            correct_intent=sum(r["intent"] == r["guessed_intent"] for r in rows),
            both=sum(r["intent"] == r["guessed_intent"] and r["device"]==r["candidates"][0] for r in rows))
    return stats, results


def main():
    expected = unit(np.load("expected.npy", allow_pickle=False))
    actual = unit(np.load("actual.npy", allow_pickle=False))
    assert actual.shape == expected.shape and len(actual) == len(examples()[0])
    cos = (actual*expected).sum(axis=1)
    ref, ref_rows = evaluate(expected)
    target, rows = evaluate(actual)
    summary = dict(runtime=json.loads(Path("runtime.json").read_text()),
                   cosine_min=float(cos.min()), cosine_avg=float(cos.mean()),
                   device_first_agreement=sum(a["candidates"][0]==b["candidates"][0] for a,b in zip(rows,ref_rows)),
                   case_count=len(rows), reference=ref, rk3566=target)
    print(json.dumps(summary, ensure_ascii=False))
    for row in rows:
        actual = row["resolved"]
        if bool(actual) != bool(row["device"]) or actual and any(actual[k] != row[k] for k in ("device", "intent")):
            print(row["text"], row["candidates"][0], row["first_score"], row["gap"], actual)
    Path("results.json").write_text(json.dumps(dict(**summary, cases=rows), ensure_ascii=False, indent=2)+"\n")


if __name__ == "__main__":
    main()
