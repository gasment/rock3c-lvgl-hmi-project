"""Apply a six-digit sRGB palette to the vertices of an offline HMI3D asset."""
import argparse
import json
from pathlib import Path
import re
import struct


def recolor(blob, palette):
    if not isinstance(palette, dict) or not palette or not all(
        isinstance(c, str) and re.fullmatch('[0-9A-Fa-f]{6}', c)
        for pair in palette.items() for c in pair
    ):
        raise ValueError('expected a non-empty mapping of RRGGBB to RRGGBB')
    colors = {bytes.fromhex(k): bytes.fromhex(v) for k, v in palette.items()}
    if len(colors) != len(palette):
        raise ValueError('duplicate source colors')
    header = struct.Struct('<8s4I4fI')
    if len(blob) < header.size:
        raise ValueError('truncated HMI3D')
    magic, nv, ni, ng, nc, *_ = header.unpack_from(blob)
    start = header.size + 20*ng + 40*nc
    if magic not in (b'HMI3D001', b'HMI3D002') or not nv or start + 20*nv + 4*ni > len(blob):
        raise ValueError('invalid HMI3D vertex table')
    result = bytearray(blob)
    seen = set()
    for i in range(start+16, start+20*nv, 20):
        rgb = blob[i:i+3]
        if rgb in colors:
            result[i:i+3] = colors[rgb]
            seen.add(rgb)
    if seen != colors.keys():
        raise ValueError('unmatched colors: ' + ', '.join(sorted(k.hex() for k in colors.keys()-seen)))
    return bytes(result)


if __name__ == '__main__':
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument('asset', type=Path)
    p.add_argument('palette', type=Path)
    p.add_argument('-o', '--output', type=Path, required=True)
    args = p.parse_args()
    if args.output.resolve() in {args.asset.resolve(), args.palette.resolve()}:
        p.error('keep original source and palette')
    args.output.write_bytes(recolor(args.asset.read_bytes(), json.loads(args.palette.read_text(encoding='utf-8'))))
