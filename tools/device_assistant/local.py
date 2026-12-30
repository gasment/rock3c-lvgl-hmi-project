"""Minimal WordPiece for short Chinese test utterances only. Verify against tokenizer.json."""
import re
from pathlib import Path

import numpy as np


class ChineseInput:
    def __init__(self):
        # Unicode line separators are themselves entries in this vocabulary.
        self.vocab = {word: i for i, word in enumerate(Path("vocab.txt").read_text().rstrip("\n").split("\n"))}
        tables = np.load("tables.npz", allow_pickle=False)
        self.word, self.pos, self.scale, self.bias = (tables[k] for k in ("word", "pos", "scale", "bias"))

    def encode(self, text):
        pieces = [101]
        for word in re.findall(r"[a-zA-Z0-9]+|[^\s]", text):
            if word in self.vocab:
                pieces.append(self.vocab[word])
                continue
            tokens = []
            while word:
                for end in range(len(word), 0, -1):
                    token = ("##" if tokens else "")+word[:end]
                    if token in self.vocab:
                        tokens.append(self.vocab[token])
                        word = word[end:]
                        break
                else:
                    tokens = [100]
                    break
            pieces.extend(tokens)
        pieces.append(102)
        if len(pieces) > 32:
            raise ValueError("overlength")
        ids = np.zeros(32, dtype=np.int32)
        ids[:len(pieces)] = pieces
        mask = np.zeros((1, 1, 32, 1), dtype=np.float32)  # native RKNN NHWC
        mask[:, :, len(pieces):, :] = -10000
        x = self.word[ids].astype(np.float32) + self.pos
        x -= x.mean(1, keepdims=True)
        x /= np.sqrt((x*x).mean(1, keepdims=True) + 1e-12)
        return ids, (x*self.scale + self.bias)[None, :, :], mask
