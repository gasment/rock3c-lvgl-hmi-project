#!/usr/bin/env python3
"""Convert a local hmi-model/1 manifest and a static glTF 2.0 GLB to HMI3D001 or HMI3D002."""

import argparse
import hashlib
import json
import math
from pathlib import Path
import re
import struct
import tempfile

import yaml

if __package__:
    from . import devices as device_table
else:
    import devices as device_table


HEADER = struct.Struct("<8s4I4fI")
GROUP = struct.Struct("<II3f")
CAMERA = struct.Struct("<32sff")
VERTEX = struct.Struct("<fff4b4B")
ZERO = (0., 0., 0.)
IDENTITY = (0., 0., 0., 1.)


def require(ok, path, why):
    if not ok:
        raise ValueError(f"{path}: {why}")


def unique(items):
    result = {}
    for k, v in items:
        require(isinstance(k, str) and k not in result, k, "duplicate or non-string key")
        result[k] = v
    return result


class ManifestLoader(yaml.SafeLoader):
    def construct_mapping(self, node, deep=False):
        return unique(self.construct_pairs(node, deep))


def number(v, path):
    require(type(v) in (float, int) and math.isfinite(v), path, "expected finite number")
    return v


def vector(v, path, n=3, unit=False):
    require(isinstance(v, (list, tuple)) and len(v) == n, path, f"expected {n} coordinates")
    for x in v:
        number(x, path)
    if unit:
        require(abs(math.hypot(*v) - 1) < .001, path, "expected unit vector")
    return tuple(v)


def whole(v, path):
    require(type(v) is int and v >= 0, path, "expected nonnegative integer")
    return v


def named(table, path):
    require(isinstance(table, dict), path, "expected a mapping by ID")
    for name in table:
        require(re.fullmatch("[a-z][a-z0-9_]*", name), path, f"invalid ID {name!r}")
    return table


def cross(a, b):
    return (a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0])


def rotate(q, v):
    if q == IDENTITY:
        return v
    t = cross(q, v)
    return tuple(v[i] + 2 * (q[3] * t[i] + x) for i, x in enumerate(cross(q, t)))


def point(transform, v):
    origin, q = transform
    return tuple(x+y for x, y in zip(origin, rotate(q, v)))


def compose(parent, child):
    """Compose two rigid transforms, quaternions in glTF xyzw order."""
    a, b = parent[1], child[1]
    xyz = tuple(a[3]*b[i] + b[3]*a[i] + x for i, x in enumerate(cross(a, b)))
    w = a[3]*b[3] - sum(a[i]*b[i] for i in range(3))
    return point(parent, child[0]), (*xyz, w)


def srgb(linear):
    return round(255 * (12.92*linear if linear <= .0031308 else 1.055*linear**(1/2.4) - .055))


def parse_glb(blob):
    require(len(blob) >= 28, "GLB", "truncated")
    magic, version, size, n, kind = struct.unpack_from("<4sIII4s", blob)
    require((magic, version, size, kind) == (b"glTF", 2, len(blob), b"JSON")
            and n % 4 == 0 and n <= size - 28, "GLB", "invalid header or JSON chunk")
    g = json.loads(blob[20:20+n], object_pairs_hook=unique)
    length, tag = struct.unpack_from("<I4s", blob, 20+n)
    require(length % 4 == 0 and length+n+28 == size and tag == b"BIN\0",
            "GLB", "expected exactly one embedded BIN chunk")
    require(g["asset"]["version"] == "2.0" and len(g["buffers"]) == 1
            and "uri" not in g["buffers"][0], "GLB", "expected glTF 2.0 with one local buffer")
    for key in ("extensionsUsed", "extensionsRequired", "images", "textures", "skins", "animations", "cameras"):
        require(not g.get(key), key, "unsupported in the static M0 profile")
    valid = whole(g["buffers"][0]["byteLength"], "buffer length")
    require(0 <= length - valid < 4, "GLB", "invalid BIN padding")
    return g, memoryview(blob)[28+n:28+n+valid]


def access(g, data, index, path, scalar=False):
    a = g["accessors"][whole(index, path)]
    require(not a.get("sparse") and not a.get("normalized"), path, "sparse/normalized accessor unsupported")
    require(a["type"] == ("SCALAR" if scalar else "VEC3"), path, "invalid accessor type")
    fmt = ({5121: "<B", 5123: "<H", 5125: "<I"} if scalar else {5126: "<3f"}).get(a["componentType"])
    require(fmt, path, "expected unsigned indices or float32 vectors")
    parser = struct.Struct(fmt)
    v = g["bufferViews"][whole(a["bufferView"], path)]
    count = whole(a["count"], path)
    start = whole(v.get("byteOffset", 0), path)
    size = whole(v["byteLength"], path)
    offset = whole(a.get("byteOffset", 0), path)
    stride = whole(v.get("byteStride", parser.size), path)
    require(v["buffer"] == 0 and count and start+size <= len(data)
            and parser.size <= stride <= 252 and (start+offset) % min(parser.size, 4) == 0
            and (stride == parser.size or (not scalar and stride % 4 == 0))
            and offset+(count-1)*stride+parser.size <= size, path, "invalid buffer extent, offset or stride")
    return count, (parser.unpack_from(data, start+offset+i*stride) for i in range(count))


def hierarchy(g, root):
    require(len(g["scenes"]) == 1 and g.get("scene", 0) == 0 and len(g["scenes"][0]["nodes"]) == 1,
            "scene", "export one scene with one root")
    transforms, subtrees, visited = {}, {}, set()

    def visit(index, parent):
        node = g["nodes"][whole(index, "node index")]
        name = node.get("name")
        require(index not in visited, f"nodes[{index}]", "cycle or multiple parents")
        require(isinstance(name, str) and name and name not in transforms,
                f"nodes[{index}]", "missing or ambiguous name")
        visited.add(index)
        require("matrix" not in node and node.get("scale", [1, 1, 1]) == [1, 1, 1],
                name, "export TRS after applying scale")
        t = vector(node.get("translation", ZERO), name)
        q = vector(node.get("rotation", IDENTITY), name, 4, True)
        length = math.hypot(*q)
        q = tuple(x / length for x in q)
        if parent is None:
            require(name == root and t == ZERO and abs(q[3]) == 1, name, "root must match and have identity transform")
            transform = (ZERO, IDENTITY)
        else:
            transform = compose(parent, (t, q))
        transforms[name] = transform
        subtree = {name}
        for child in node.get("children", []):
            subtree.update(visit(child, transform))
        subtrees[name] = subtree
        return subtree

    visit(g["scenes"][0]["nodes"][0], None)
    require(len(visited) == len(g["nodes"]), "nodes", "unreachable nodes")
    return transforms, subtrees


def base_material(g, primitive, path):
    m = g["materials"][whole(primitive["material"], path)] if "material" in primitive else {}
    pbr = m.get("pbrMetallicRoughness", {})
    require(not any(k.endswith("Texture") for item in (m, pbr) for k in item), path, "texture unsupported")
    c = vector(pbr.get("baseColorFactor", [1]*4), path, 4)
    require(all(0 <= v <= 1 for v in c), path, "invalid linear color")
    return m, tuple(srgb(v) for v in c[:3])


def mapped_nodes(cfg, g, transforms, subtrees):
    walls = named(cfg.get("walls", {}), "walls")
    devices = named(cfg.get("devices", {}), "devices")
    restore = cfg.get("import_overrides", {}).get("opaque_walls", [])
    require(isinstance(restore, list) and set(restore) <= walls.keys(), "opaque_walls", "unknown wall")
    occupied, wall_for, excluded = set(), {}, set()
    anchors, emitters, owners = {}, {}, {}
    by_name = {n["name"]: n for n in g["nodes"]}
    for branch, entries in (("walls", walls), ("devices", devices)):
        for device_id, (key, spec) in enumerate(entries.items(), 1):
            path = f"{branch}.{key}"
            node = spec["node"]
            require(node in subtrees, path, f"missing node {node}")
            inside = subtrees[node]
            require(not inside & occupied, path, "overlap with another wall or device")
            occupied.update(inside)
            if branch == "walls":
                vector(spec["outward"], path+".outward", unit=True)
                wall_for.update(dict.fromkeys(inside, key))
                continue
            for k, a in named(spec.get("anchors", {}), path+".anchors").items():
                anchors[f"{key}.{k}"] = point(transforms[node], vector(a["local"], path+".anchors."+k))
            for light in spec.get("lights", []):
                vector(light["local"], path+".lights")
                require(re.fullmatch("#[0-9a-fA-F]{6}", light["color"])
                        and number(light["gain"], path) >= 0, path, "invalid light")
            for part in spec.get("emitters", []):
                target = part["node"]
                require(target in inside and "mesh" in by_name[target], path, f"missing emitter mesh {target}")
                mesh = g["meshes"][whole(by_name[target]["mesh"], target)]
                slots, matched = set(), set()
                for i, p in enumerate(mesh["primitives"]):
                    if "material" not in part or base_material(g, p, target)[0].get("name") == part["material"]:
                        slots.add(i)
                        matched.add(p.get("material"))
                require("material" not in part or (isinstance(part["material"], str) and len(matched) <= 1),
                        path, f"invalid or ambiguous material on {target}")
                require(slots and not emitters.get(target, set()) & slots, path, f"missing or overlapping material on {target}")
                emitters.setdefault(target, set()).update(slots)
                owners.update({(target, i): device_id for i in slots})
            for k, fx in named(spec.get("effects", {}), path+".effects").items():
                where = path+".effects."+k
                require(fx["type"] == "airflow" and whole(fx["lanes"], where)
                        and min(vector(fx["width"], where, 2)) > 0, where, "invalid airflow parameters")
                axis = vector(fx["across"], where, unit=True)
                start, control, end = (vector(fx[tag], where) for tag in ("start", "control", "end"))
                a = cross(axis, tuple(v-u for u, v in zip(start, control)))
                b = cross(axis, tuple(v-u for u, v in zip(control, end)))
                # Tangents interpolate linearly. Reject any zero transverse component.
                diff = tuple(v-u for u, v in zip(a, b))
                t = min(1, max(0, -sum(x*y for x, y in zip(a, diff)) / max(1e-20, sum(x*x for x in diff))))
                require(math.hypot(*(x + t*y for x, y in zip(a, diff))) > 1e-6, where, "airflow parallel to width")
                if "replace_node" in fx:
                    target = fx["replace_node"]
                    require(target in inside and node != target and not subtrees[target] & (excluded | emitters.keys()),
                            where, f"invalid replacement {target}")
                    excluded.update(subtrees[target])
    return walls, wall_for, restore, excluded, anchors, owners


def world_devices(cfg, transforms, anchors):
    entries = []
    for key, spec in cfg.get("devices", {}).items():
        xf = transforms[spec["node"]]
        lights = [dict(position=point(xf, lamp["local"]),
                       rgb=[c / 255 for c in bytes.fromhex(lamp["color"][1:])],
                       gain=lamp["gain"]) for lamp in spec.get("lights", [])]
        effects = {}
        for name, fx in spec.get("effects", {}).items():
            effects[name] = dict(start=point(xf, fx["start"]), control=point(xf, fx["control"]),
                                 end=point(xf, fx["end"]), across=rotate(xf[1], fx["across"]),
                                 width=fx["width"], lanes=fx["lanes"])
        entries.append(dict(id=key, lights=lights, effects=effects,
                            anchors={k: anchors[f"{key}.{k}"] for k in spec.get("anchors", {})},
                            emitter_triangles=0))
    return entries


def compile_model(cfg, blob, devices=False):
    require(cfg["schema"] == "hmi-model/1", "schema", "expected hmi-model/1")
    camera = cfg["camera"]
    pivot = vector(camera["pivot"], "camera.pivot")
    presets = named(camera["presets"], "presets")
    require(camera["framing"] == "fixed_sphere" and 0 < len(presets) <= 64 and camera["initial"] in presets,
            "camera", "expected fixed_sphere and 1–64 presets including initial")
    views = bytearray()
    for name, view in presets.items():
        pitch = number(view["pitch"], name)
        require(0 <= pitch <= 90 and len(name) < 32, name, "invalid pitch or preset name length")
        views.extend(CAMERA.pack(name.encode("ascii"), number(view["yaw"], name), pitch))
    g, data = parse_glb(blob)
    transforms, subtrees = hierarchy(g, cfg["root"])
    walls, wall_for, restore, excluded, anchors, owners = mapped_nodes(cfg, g, transforms, subtrees)
    entries = world_devices(cfg, transforms, anchors) if devices else []
    tail = device_table.encode(entries) if devices else b""
    require(len(walls) < 256, "walls", "at most 255 walls")
    # None denotes the permanent group. A user-defined wall may be named 'base'.
    groups = {k: bytearray() for k in [None, *walls]}
    verts = bytearray()
    limits = [0., 0., 0.]
    source_counts = dict(vertices=0, triangles=0, primitives=0, materials=len(g.get("materials", [])),
                         nodes=len(g["nodes"]), meshes=len(g["meshes"]), bytes=len(blob))
    index_count = 0
    by_name = {n["name"]: n for n in g["nodes"]}
    for name in subtrees:  # postorder, preserving sibling order
        node = by_name[name]
        if "mesh" not in node:
            continue
        mesh = g["meshes"][whole(node["mesh"], name)]
        group = wall_for.get(name)
        transform = transforms[name]
        for j, primitive in enumerate(mesh["primitives"]):
            path = f"{name}.primitives[{j}]"
            attrs = primitive["attributes"]
            require(primitive.get("mode", 4) == 4 and "targets" not in primitive and "NORMAL" in attrs
                    and "indices" in primitive, path, "need indexed TRIANGLES and normals")
            require(set(attrs) <= {"POSITION", "NORMAL", "TEXCOORD_0", "TEXCOORD_1"},
                    path, "unsupported vertex attributes")
            count, position = access(g, data, attrs["POSITION"], path+".POSITION")
            normals, normal = access(g, data, attrs["NORMAL"], path+".NORMAL")
            length, indices = access(g, data, primitive["indices"], path+".indices", True)
            require(count == normals and length % 3 == 0, path, "mismatched normals or incomplete triangles")
            material, col = base_material(g, primitive, path)
            source_counts["primitives"] += 1
            source_counts["vertices"] += count
            source_counts["triangles"] += length // 3
            skip = name in excluded
            owner = owners.get((name, j), 0) if devices else 0
            if owner:
                entries[owner-1]["emitter_triangles"] += length // 3
            start = len(verts) // VERTEX.size
            if not skip:
                require(material.get("alphaMode", "OPAQUE") == "OPAQUE" or group in restore,
                        path, "transparent material requires explicit opaque wall override")
                index_count += length
                require(start+count <= 1_000_000 and index_count <= 6_000_000, path, "M0 buffer limit")
            for v, n in zip(position, normal):
                require(all(map(math.isfinite, v)) and abs(math.hypot(*n)-1) < .001, path,
                        "nonfinite position or invalid normal")
                if skip:
                    continue
                pos = point(transform, v)
                for i, val in enumerate(pos):
                    limits[i] = max(limits[i], abs(val-pivot[i]))
                norm = rotate(transform[1], n)
                verts.extend(VERTEX.pack(*pos, *(round(127*x) for x in norm), 0, *col, owner << 1))
            for (i,) in indices:
                require(i < count, path, "index outside vertex buffer")
                if not skip:
                    groups[group].extend(struct.pack("<I", start+i))

    table = bytearray()
    offset = 0
    spans = []
    for name, indices in groups.items():
        size = len(indices) // 4
        require(size > 0, name or "base", "empty geometry group")
        outward = walls[name]["outward"] if name is not None else ZERO
        table.extend(GROUP.pack(offset, size, *outward))
        spans.append(dict(wall=name, first=offset, count=size, outward=outward))
        offset += size
    radius = math.hypot(*limits)
    require(radius > 0, "camera", "empty bounds")
    vertex_count = len(verts) // VERTEX.size
    magic = b"HMI3D002" if devices else b"HMI3D001"
    header = HEADER.pack(magic, vertex_count, index_count, len(groups), len(presets), *pivot,
                         radius, list(presets).index(camera["initial"]))
    binary = b"".join([header, table, views, verts, *groups.values(), tail])
    report = dict(format=magic.decode(), source=source_counts,
                  output=dict(vertices=vertex_count, triangles=index_count//3, indices=index_count,
                              vertex_bytes=len(verts), index_bytes=index_count*4, bytes=len(binary)),
                  pivot=pivot, extents=limits, radius=radius, groups=spans, presets=presets,
                  initial=camera["initial"], opaque_walls=restore, removed_nodes=sorted(excluded),
                  anchor_positions=anchors, sha256=hashlib.sha256(binary).hexdigest(),
                  profile="M0 static sRGB base color only; no PBR, baked lighting, effects or actions")
    if devices:
        report.update(devices=entries, device_bytes=len(tail),
                      profile="M3–M5 world-space lights, emitters, anchors and airflow")
    return binary, report


def save(path, data):
    temp = tempfile.NamedTemporaryFile(dir=path.parent, delete=False)
    tmp = Path(temp.name)
    try:
        with temp:
            temp.write(data)
        tmp.replace(path)
    finally:
        tmp.unlink(missing_ok=True)


def convert(manifest, output, devices=False):
    raw = manifest.read_bytes()
    cfg = yaml.load(raw.decode("utf-8-sig"), Loader=ManifestLoader)
    name = cfg["source"]
    require(isinstance(name, str) and re.fullmatch(r'[^/\\:\x00]+\.glb', name, re.I),
            "source", "expected a sibling .glb filename")
    src = (manifest.parent / name).resolve()
    require(src.parent == manifest.parent.resolve(), "source", "GLB must be a sibling of the manifest")
    sidecar = output.with_suffix(".hmi3d.json")
    require(output.suffix == ".hmi3d" and not {output.resolve(), sidecar.resolve()} & {manifest.resolve(), src},
            "output", "expected separate .hmi3d file")
    blob = src.read_bytes()
    binary, report = compile_model(cfg, blob, devices)
    report.update(source_sha256=hashlib.sha256(blob).hexdigest(), manifest_sha256=hashlib.sha256(raw).hexdigest())
    encoded = (json.dumps(report, sort_keys=True, ensure_ascii=False, indent=2, allow_nan=False)+"\n").encode()
    save(sidecar, encoded)
    save(output, binary)
    return report


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("manifest", type=Path)
    cli.add_argument("-o", "--output", type=Path, required=True)
    cli.add_argument("--devices", action="store_true", help="include HMI3D002 device metadata")
    args = cli.parse_args()
    try:
        report = convert(args.manifest, args.output, args.devices)
    except (ValueError, KeyError, TypeError, IndexError, AttributeError, OSError, OverflowError,
            RecursionError, struct.error, yaml.YAMLError) as exc:
        cli.error(f"{args.manifest}: {exc}")
    print(args.output, report["output"], report["sha256"])


if __name__ == "__main__":
    main()
