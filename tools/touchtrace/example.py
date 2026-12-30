#!/usr/bin/env python3
"""Generate a synthetic swipe for offline planning. No hardware access."""
import argparse
from pathlib import Path

import touchtrace as tt


def create(out):
    initial = dict(slot=0, x=[0], y=[0], name="synthetic",
                   limits={"47": [0, 0], "53": [0, 799], "54": [0, 1279], "57": [0, 65535]})
    events = [
        (900000, [(3, 57, 1), (3, 53, 500), (3, 54, 600), (1, 330, 1)]),
        (1000000, [(3, 53, 400)]),
        (1100000, [(3, 53, 300)]),
        (1200000, [(3, 57, -1), (1, 330, 0)]),
    ]
    raw = b"".join(tt.pack(values + [tt.SYNC], stamp) for stamp, values in events)
    out.mkdir(mode=0o700)
    (out / "touch.bin").write_bytes(raw)
    tt.save(out / "meta.json", dict(format=1, mode="synthetic", initial=initial,
                                     start=0, end=2000000, page="demo", trace=False,
                                     sha256=tt.digest(raw)))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    create(parser.parse_args().out)
