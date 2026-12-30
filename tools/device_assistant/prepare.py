"""Create only synthetic embeddings + masks. Compare the split to full BERT."""
import json
import time
from pathlib import Path

import numpy as np
import onnxruntime as ort
import torch
from tokenizers import Tokenizer

from build import load, LENGTH

ROOT = Path(__file__).parent
INTENTS = {
    "on": ["打开设备", "开启电源", "开灯"],
    "off": ["关闭设备", "关掉电源", "关灯"],
    "set_temperature": ["设置空调温度", "把温度调到指定度数"],
    "set_brightness": ["调节灯光亮度", "设置百分比亮度"],
    "query": ["查看设备状态", "现在是多少", "是否已经开启"],
}


def examples():
    data = json.loads((ROOT / "cases.json").read_text())
    data["cases"].extend(dict(c, holdout=True) for c in json.loads((ROOT / "holdout.json").read_text())["cases"])
    strings, ids = [], []
    for device in data["devices"]:
        for name in [device["name"], *device["aliases"]]:
            strings.append(name)
            ids.append(device["id"])
    intent_ids = []
    for key, examples in INTENTS.items():
        strings.extend(examples)
        intent_ids.extend([key] * len(examples))
    return strings + [case["text"] for case in data["cases"]], ids, intent_ids, data["cases"]


@torch.inference_mode()
def main():
    sentences, _, _, _ = examples()
    tokenizer = Tokenizer.from_file("tokenizer.json")
    tokenizer.no_truncation()
    tokenizer.enable_padding(length=LENGTH)
    tokens = tokenizer.encode_batch(sentences)
    assert all(len(t.ids) == LENGTH for t in tokens)
    ids = torch.tensor([t.ids for t in tokens])
    active = torch.tensor([t.attention_mask for t in tokens])
    model = load()
    x = model.embeddings(input_ids=ids).numpy()
    mask = (1 - active[:, None, None, :].numpy().astype("float32")) * -10000
    expected = model(input_ids=ids, attention_mask=active).last_hidden_state[:, 0, :].numpy()
    params = ort.SessionOptions()
    params.intra_op_num_threads = 1
    session = ort.InferenceSession("encoder.onnx", params, providers=["CPUExecutionProvider"])
    result = []
    start = time.perf_counter()
    for i in range(len(x)):
        result.append(session.run(None, {"tokens": x[i:i+1], "mask": mask[i:i+1]})[0])
    y = np.concatenate(result)
    print("samples", len(y), "ORT ms per sample", (time.perf_counter()-start)*1000/len(y),
          "max deviation", np.abs(expected-y).max())
    np.testing.assert_allclose(y, expected, rtol=1e-4, atol=1e-4)
    emb = model.embeddings
    np.savez("tables.npz", word=emb.word_embeddings.weight.numpy().astype("float16"),
             bias=emb.LayerNorm.bias.numpy(), scale=emb.LayerNorm.weight.numpy(),
             pos=(emb.position_embeddings.weight[:LENGTH]+emb.token_type_embeddings.weight[0]).numpy())
    Path("sentences.json").write_text(json.dumps(sentences, ensure_ascii=False))
    np.save("ids.npy", ids.numpy())
    np.save("expected.npy", expected)


if __name__ == "__main__":
    main()
