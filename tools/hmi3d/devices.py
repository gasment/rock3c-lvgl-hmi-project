"""HMI3D002 world-space metadata, shared by converter and LOD builder."""
import math
import re
import struct

DEVICE = struct.Struct("<32s3I")
LIGHT = struct.Struct("<7f")
ANCHOR = struct.Struct("<32s3f")
FLOW = struct.Struct("<32s14fI")
COUNT = struct.Struct("<I")


def identifier(name):
    if not re.fullmatch("[a-z][a-z0-9_]{0,30}", name):
        raise ValueError(f"invalid 1–31 byte ID: {name!r}")
    return name.encode("ascii")


def validate(tail):
    """Check structure and device references before handing geometry to simplification."""
    offset = 0

    def read(record):
        nonlocal offset
        if offset + record.size > len(tail):
            raise ValueError("truncated HMI3D002 device table")
        values = record.unpack_from(tail, offset)
        offset += record.size
        if any(isinstance(v, float) and not math.isfinite(v) for v in values):
            raise ValueError("nonfinite device parameter")
        return values

    def check_id(raw, seen):
        name = raw.rstrip(b"\0")
        identifier(name.decode("ascii"))
        if name in seen:
            raise ValueError("duplicate device or child ID")
        seen.add(name)

    count, = read(COUNT)
    if count > 8:
        raise ValueError("at most 8 devices")
    names = set()
    for _ in range(count):
        name, nl, na, nf = read(DEVICE)
        check_id(name, names)
        if nl > 4 or na > 4 or nf > 1:
            raise ValueError("at most 4 lights, 4 anchors and 1 flow per device")
        for _ in range(nl):
            light = read(LIGHT)
            if light[-1] < 0 or any(not 0 <= c <= 1 for c in light[3:6]):
                raise ValueError("invalid light")
        anchors = set()
        for _ in range(na):
            check_id(read(ANCHOR)[0], anchors)
        for _ in range(nf):
            flow = read(FLOW)
            check_id(flow[0], set())
            if min(flow[-3:]) <= 0 or flow[-1] > 64 or abs(math.hypot(*flow[10:13])-1) > .0011:
                raise ValueError("invalid airflow")
    if offset != len(tail):
        raise ValueError("unexpected data after device table")
    return count


def encode(entries):
    tail = bytearray(COUNT.pack(len(entries)))
    for entry in entries:
        lights, anchors, effects = entry["lights"], entry["anchors"], entry["effects"]
        tail.extend(DEVICE.pack(identifier(entry["id"]), len(lights), len(anchors), len(effects)))
        for lamp in lights:
            tail.extend(LIGHT.pack(*lamp["position"], *lamp["rgb"], lamp["gain"]))
        for name, xyz in anchors.items():
            tail.extend(ANCHOR.pack(identifier(name), *xyz))
        for name, fx in effects.items():
            tail.extend(FLOW.pack(identifier(name), *fx["start"], *fx["control"], *fx["end"],
                                  *fx["across"], *fx["width"], fx["lanes"]))
    validate(tail)
    return tail