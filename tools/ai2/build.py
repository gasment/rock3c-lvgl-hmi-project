"""Train a fixed-size time series autoencoder without accessing test data."""
import json
import os
from pathlib import Path

os.environ["OMP_NUM_THREADS"] = "1"
os.environ["OPENBLAS_NUM_THREADS"] = "1"

import numpy as np
import onnxruntime as ort
from rknn.api import RKNN
import torch
from torch import nn


def normal_series(n, seed):
    rng = np.random.default_rng(seed)
    t = np.arange(32)[None, :]

    def sample(lo, hi):
        return rng.uniform(lo, hi, (n, 1))

    x = np.sin(t * sample(0.08, 0.7) + sample(0, 2 * np.pi))
    x += sample(-0.5, 0.5) * np.sin(t * sample(0.1, 1) + sample(0, 2 * np.pi))
    x += sample(-0.04, 0.04) * t + sample(0.03, 0.3) * rng.normal(size=x.shape)
    baseline = x[:, :24]
    z = (x - baseline.mean(1, keepdims=True)) / baseline.std(1, keepdims=True)
    return torch.tensor(z.clip(-6, 6), dtype=torch.float32).reshape(n, 1, 1, 32)


def train():
    torch.set_num_threads(1)
    torch.manual_seed(2026)
    # Height packs eight independent signals. All kernels are one row high.
    net = nn.Sequential(
        nn.Conv2d(1, 8, (1, 5), padding=(0, 2)), nn.ReLU(),
        nn.Conv2d(8, 8, (1, 4), stride=(1, 2), padding=(0, 1)), nn.ReLU(),
        nn.Conv2d(8, 1, (1, 3), padding=(0, 1)),
        nn.ConvTranspose2d(1, 8, (1, 4), stride=(1, 2), padding=(0, 1)), nn.ReLU(),
        nn.Conv2d(8, 1, (1, 5), padding=(0, 2)),
    )
    optimizer = torch.optim.Adam(net.parameters(), lr=0.005)
    train_data = normal_series(4096, seed=17)
    for _ in range(18):
        for x in train_data.split(128):
            loss = nn.functional.mse_loss(net(x), x)
            optimizer.zero_grad()
            loss.backward()
            optimizer.step()
    return net.eval()


def main():
    work = Path(".cache/ai2")
    work.mkdir(exist_ok=True, parents=True)
    os.chdir(work)
    net = train()
    with torch.no_grad():
        calibration = normal_series(2048, seed=51)
        peak = (calibration - net(calibration)).abs()[..., -8:].flatten(1).amax(1)
        threshold = float(torch.quantile(peak, 0.99))
        print("Calibration P99:", threshold, flush=True)
        sample = calibration[:8].reshape(1, 1, 8, 32)
        torch.onnx.export(net, sample, "window.onnx", opset_version=12)
        so = ort.SessionOptions()
        so.intra_op_num_threads = 1
        session = ort.InferenceSession("window.onnx", so, providers=["CPUExecutionProvider"])
        y, = session.run(None, {session.get_inputs()[0].name: sample.numpy()})
        np.testing.assert_allclose(net(sample).numpy(), y, atol=1e-5)
    rknn = RKNN()
    try:
        if rknn.config(target_platform="rk3566") or rknn.load_onnx(model="window.onnx"):
            raise RuntimeError("RKNN input configuration failed")
        if rknn.build(do_quantization=False) or rknn.export_rknn("window.rknn"):
            raise RuntimeError("RKNN conversion failed")
    finally:
        rknn.release()
    Path("calibration.json").write_text(json.dumps({"p99": threshold}))


if __name__ == "__main__":
    main()
