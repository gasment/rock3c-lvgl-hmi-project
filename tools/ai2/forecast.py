"""Independent eight-step predictor, trained only on simulated normal histories."""
import json
import os
from pathlib import Path

from build import RKNN, nn, np, ort, torch

ROOT = Path(".cache/ai2/forecast")


def normalize(x):
    base = x[:, :24]
    z = (x - base.mean(1, keepdims=True)) / base.std(1, keepdims=True).clip(1e-6)
    return z.clip(-6, 6).astype(np.float32)


def simulate(n, seed):
    rng = np.random.default_rng(seed)
    t = np.arange(32)[None, :]

    def uniform(lo, hi):
        return rng.uniform(lo, hi, (n, 1))

    phase = t * uniform(0.14, 0.72) + uniform(0, 2*np.pi)
    x = np.sin(phase) + uniform(-0.25, 0.25) * np.cos(2*phase)
    x += uniform(-0.035, 0.035)*t + uniform(0.02, 0.5) * rng.standard_normal(x.shape)
    return normalize(x)


def train():
    torch.set_num_threads(1)
    torch.manual_seed(601)
    net = nn.Sequential(
        nn.Conv2d(1, 96, kernel_size=(1, 24)), nn.ReLU(),
        nn.Conv2d(96, 64, kernel_size=1), nn.ReLU(),
        nn.ConvTranspose2d(64, 1, kernel_size=(1, 8)),
    )
    optimizer = torch.optim.Adam(net.parameters(), lr=.003)
    for epoch in range(36):
        data = simulate(8192, seed=1000+epoch)
        for batch in torch.from_numpy(data).reshape(-1, 1, 1, 32).split(128):
            optimizer.zero_grad()
            loss = nn.functional.smooth_l1_loss(net(batch[..., :24]), batch[..., 24:])
            loss.backward()
            optimizer.step()
    return net.eval()


def deviations(y, yhat):
    residual = y-yhat
    return np.stack([np.abs(residual).max(axis=1), np.abs(residual.mean(axis=1))], axis=1)


def main():
    ROOT.mkdir(exist_ok=True, parents=True)
    os.chdir(ROOT)
    net = train()
    with torch.no_grad():
        x = simulate(8192, seed=2201)
        past = torch.from_numpy(x[:, :24].copy()).reshape(-1, 1, 8, 24)
        prediction = net(past).numpy().reshape(-1, 8)
        err = deviations(x[:, 24:], prediction)
        # Separate extreme point error and persistent bias, total FPR <=1% on calibration.
        limits = np.quantile(err, .995, axis=0)
        print("Calibration limits:", limits, flush=True)
        sample = past[:1]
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
    Path("calibration.json").write_text(json.dumps({"p995": limits.tolist()}))


if __name__ == "__main__":
    main()
