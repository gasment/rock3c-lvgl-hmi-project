"""Offline BGE encoder experiment. Run in a private model directory, never in HMI."""
import hashlib
from pathlib import Path
import torch
from transformers import BertModel

MODEL_SHA = "354763b9b1357bc9c44f62c6be2276321081ed2567773608c0d0785b61d5a026"
LENGTH = 32


def load():
    if hashlib.sha256(Path("model.safetensors").read_bytes()).hexdigest() != MODEL_SHA:
        raise ValueError("unexpected BGE weights")
    return BertModel.from_pretrained(".", local_files_only=True, use_safetensors=True,
                                     attn_implementation="eager").eval()


class Encoder(torch.nn.Module):
    def __init__(self, model):
        super().__init__()
        self.body = model.encoder

    def forward(self, tokens, mask):
        # No Gather or dynamic tokenization on the NPU. Only return CLS.
        encoded = self.body(tokens, attention_mask=mask, return_dict=False)[0]
        return encoded[:, 0, :]


def main():
    from rknn.api import RKNN
    net = Encoder(load()).eval()
    x = torch.randn(1, LENGTH, 512)
    mask = torch.zeros(1, 1, 1, LENGTH)
    mask[..., 10:] = -10000
    with torch.no_grad():
        torch.onnx.export(net, (x, mask), "encoder.onnx", opset_version=13,
                          input_names=["tokens", "mask"], output_names=["cls"])
    runner = RKNN()
    try:
        if runner.config(target_platform="rk3566") or runner.load_onnx(model="encoder.onnx"):
            raise RuntimeError("cannot load encoder")
        if runner.build(do_quantization=False) or runner.export_rknn("encoder.rknn"):
            raise RuntimeError("conversion failed")
    finally:
        runner.release()


if __name__ == "__main__":
    main()
