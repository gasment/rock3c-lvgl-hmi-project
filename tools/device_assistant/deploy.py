"""Offline packaging for the fixed BGE-small-zh-v1.5 RK3566 encoder."""
import hashlib
from pathlib import Path
import shutil

import numpy as np


def main():
    destination = Path("deploy")
    destination.mkdir(exist_ok=True)
    if hashlib.sha256(Path("vocab.txt").read_bytes()).hexdigest() != "45bbac6b341c319adc98a532532882e91a9cefc0329aa57bac9ae761c27b291c":
        raise ValueError("wrong tokenizer vocabulary")
    fields = [("word", (21128, 512), "<f2"), ("pos", (32, 512), "<f4"),
              ("scale", (512,), "<f4"), ("bias", (512,), "<f4")]
    with np.load("tables.npz", allow_pickle=False) as tables, (destination / "tables.bin").open("wb") as out:
        for name, shape, dtype in fields:
            array = tables[name]
            if array.shape != shape or array.dtype != dtype or not np.isfinite(array).all():
                raise ValueError("incompatible table " + name)
            out.write(array.tobytes(order="C"))
    shutil.copyfile("vocab.txt", destination / "vocab.txt")
    shutil.copyfile("encoder.rknn", destination / "encoder.rknn")
    shutil.copyfile(Path(__file__).with_name("LICENSE-BGE.txt"), destination / "LICENSE-BGE.txt")
    with (destination / "SHA256SUMS").open("w") as f:
        for file in ("encoder.rknn", "tables.bin", "vocab.txt", "LICENSE-BGE.txt"):
            print(hashlib.sha256((destination / file).read_bytes()).hexdigest(), " ", file, sep="", file=f)
    # Optional offline validation fixture for the Go tests. Never install it.
    if all(Path(f).exists() for f in ("ids.npy", "expected.npy", "sentences.json")):
        np.load("ids.npy", allow_pickle=False).astype("<u2").tofile("ids.bin")
        np.load("expected.npy", allow_pickle=False).astype("<f4").tofile("expected.bin")


if __name__ == "__main__":
    main()
