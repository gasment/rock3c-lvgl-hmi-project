"""Build an experimental HMI3D001/002 LOD from convert.py output, keeping camera and draw groups.

Offline only. Tested with NumPy 2.5.5, SciPy 1.18.1, fast-simplification 0.1.13,
libigl 2.6.3. Error is the maximum distance sampled in either direction,
converted to pixels with the orthographic scale from model3d-probe/orbit.h.
This is an empirical check, not a continuous Hausdorff bound.
"""
import argparse
from collections import defaultdict
import itertools
import math
from pathlib import Path
import struct

import igl
import fast_simplification as fs
import numpy as np

if __package__:
    from . import devices as device_table
else:
    import devices as device_table

HEADER = struct.Struct('<8s4I4fI')
GROUP = struct.Struct('<II3f')
VERTEX = struct.Struct('<fff4b4B')


def parts(verts, faces):
    """Weld normal splits within a material. Never merge across draw groups."""
    parent = {}

    def root(a):
        parent.setdefault(a, a)
        while a != parent[a]:
            parent[a] = parent[parent[a]]
            a = parent[a]
        return a

    def key(i):
        return verts[i][:3] + verts[i][7:]

    for a, b, c in faces:
        r = root(key(a))
        parent[root(key(b))] = parent[root(key(c))] = r
    sub = defaultdict(list)
    for f in faces:
        sub[root(key(f[0]))].append(f)
    return sub.values()


def sample_error(v, f, w, g):
    t = v[f]
    samples = np.concatenate([v, t.mean(1), ((t+np.roll(t, 1, axis=1))*0.5).reshape(-1, 3)])
    return np.sqrt(igl.point_mesh_squared_distance(samples, w, g.astype(np.int64))[0].max())


def error(v, f, w, g):
    return max(sample_error(v, f, w, g), sample_error(w, g, v, f))


def closed(v, f):
    """Only single outward shells with paired, consistently wound edges can be culled."""
    a, b, c = (v[f] - v[0]).transpose(1, 0, 2)
    if (a * np.cross(b, c)).sum() <= 1.e-15:
        return False
    edges = {}
    for i, (x, y, z) in enumerate(f.tolist()):
        for u, w in ((x, y), (y, z), (z, x)):
            if u == w or (u, w) in edges:
                return False
            edges[u, w] = i
    seen, todo = set(), [0]
    while todo:
        i = todo.pop()
        if i in seen:
            continue
        seen.add(i)
        x, y, z = f[i].tolist()
        for edge in ((y, x), (z, y), (x, z)):
            if edge not in edges:
                return False
            todo.append(edges[edge])
    return len(seen) == len(f)


def weld(vertices):
    lookup = {}
    f = np.array([lookup.setdefault(v[:3], len(lookup)) for v in vertices], np.int32)
    return np.array(list(lookup)), f.reshape(-1, 3)


def small_bevel_box(v, f, tolerance):
    """Conservative shortcut for convex boxes with subpixel bevels."""
    if len(v) > 512 or len(f) != 2*len(v)-4 or np.ptp(v, axis=0).min() <= 0:
        return None
    box = np.array(list(itertools.product(*zip(v.min(0), v.max(0)))))
    if ((box[:, None, :]-v)**2).sum(-1).min(1).max() > tolerance**2:
        return None
    a, b, c = v[f].transpose(1, 0, 2)
    normals = np.cross(b-a, c-a)
    normals /= np.maximum(np.linalg.norm(normals, axis=1, keepdims=True), 1.e-15)
    if (normals @ v.T - (normals*a).sum(1)[:, None]).max() > 1.e-5:
        return None
    quads = [(0, 1, 3, 2), (4, 6, 7, 5), (0, 4, 5, 1),
             (2, 3, 7, 6), (0, 2, 6, 4), (1, 5, 7, 3)]
    return box, np.array([t for x, y, z, w in quads for t in ((x, y, z), (x, z, w))])


def candidates(v, f, tolerance, ratio, solid):
    bevel = small_bevel_box(v, f, tolerance) if solid else None
    if bevel is not None:
        yield bevel
    # Solve the quadric error problem in local coordinates for consistent
    # results across objects of very different scales and world positions.
    origin = v.mean(axis=0)
    scale = 100 / np.ptp(v, axis=0).max()
    n = max(12, round(len(f)*ratio))
    while n < len(f):
        w, g = fs.simplify((v-origin)*scale, f, target_count=n)
        yield (w/scale + origin).astype(np.float32).astype(float), g
        n = int(n*1.4)


def shaded(w, g, color):
    # Weight normals by triangle area to prevent small edge bevels shading
    # entire planes. Fall back to face normals across sharp creases.
    a, b, c = w[g].transpose(1, 0, 2)
    norm = np.cross(b-a, c-a)
    smooth = np.zeros_like(w)
    np.add.at(smooth, g.ravel(), norm.repeat(3, axis=0))
    smooth /= np.maximum(np.linalg.norm(smooth, axis=1)[:, None], 1.e-15)
    corners = smooth[g.ravel()]
    flat = (norm / np.linalg.norm(norm, axis=1)[:, None]).repeat(3, axis=0)
    use_flat = (corners * flat).sum(1) < .97
    corners[use_flat] = flat[use_flat]
    normals = np.rint(127*corners).astype(np.int8)
    return [(*p, *normal, 0, *color) for p, normal in zip(w[g.ravel()].tolist(), normals.tolist())]


def simplify(original, tolerance, ratio, reserved):
    v, f = weld(original)
    color = original[0][7:]
    # Ignore repeated indices at parametric poles before invoking the solver.
    f = f[(f[:, 0] != f[:, 1]) & (f[:, 0] != f[:, 2]) & (f[:, 1] != f[:, 2])]
    if len(f) <= 12 or any(p[7:] != color for p in original):
        return None
    if any(p[:3] in reserved for p in original):
        return None
    solid = closed(v, f)
    for w, g in candidates(v, f, tolerance, ratio, solid):
        if len(g) < 12 or len(g) >= len(f) or not np.isfinite(w).all():
            continue
        a, b, c = w[g].transpose(1, 0, 2)
        if np.linalg.norm(np.cross(b-a, c-a), axis=1).min() <= 1.e-15:
            continue
        if solid and not closed(w, g):
            continue
        err = error(v, f, w, g)
        if err <= tolerance and not any(tuple(p) in reserved for p in w):
            return shaded(w, g, color), err
    return None


def build(path, out, pixels, size, ratio):
    data = path.read_bytes()
    magic, nv, ni, ng, nc, *camera = HEADER.unpack_from(data)
    start = HEADER.size + GROUP.size*ng + 40*nc
    end = start + 20*nv + 4*ni
    if magic not in (b'HMI3D001', b'HMI3D002') or end > len(data):
        raise ValueError("invalid HMI3D header")
    tail = data[end:]
    if magic == b'HMI3D001' and tail:
        raise ValueError("unexpected data after HMI3D001")
    device_count = device_table.validate(tail) if magic == b'HMI3D002' else 0
    if not (0 < ng <= 256 and nv <= 1_000_000 and ni <= 6_000_000 and ni % 3 == 0
            and 0 < nc <= 256 and camera[4] < nc and 0 < camera[3] < math.inf):
        raise ValueError("invalid dimensions")
    ppm = .48*size/camera[3]
    verts = list(VERTEX.iter_unpack(data[start:start+20*nv]))
    faces = list(struct.iter_unpack('<III', data[start+20*nv:end]))
    if any(i >= nv for face in faces for i in face):
        raise ValueError("invalid index")
    if any(p[-1] & 1 or (p[-1] >> 1) > device_count or not all(map(math.isfinite, p[:3])) for p in verts):
        raise ValueError("invalid emitter index, cull flag or position")
    if any(not (verts[a][-1] == verts[b][-1] == verts[c][-1]) for a, b, c in faces):
        raise ValueError("triangle spans multiple device owners")
    # Preserve any material seams shared between parts, and do not introduce
    # coincident vertices where separate parts previously had a narrow gap.
    reserved = defaultdict(int)
    for vertex in verts:
        reserved[vertex[:3]] += 1
    offset = 0
    vtx = {}
    idx = []
    table = bytearray()
    original_count = kept = 0
    worst = 0
    for i in range(ng):
        first, count, *wall = GROUP.unpack_from(data, HEADER.size + GROUP.size*i)
        if first != offset or count == 0 or count % 3 or first+count > ni:
            raise ValueError("invalid draw group")
        offset += count
        base = len(idx)
        buckets = [[], []]
        for part in parts(verts, faces[first//3:(first+count)//3]):
            original_count += 1
            vertices = [verts[j] for face in part for j in face]
            for j in {idx for face in part for idx in face}:
                p = verts[j][:3]
                reserved[p] -= 1
                if not reserved[p]:
                    del reserved[p]
            result = simplify(vertices, pixels/ppm, ratio, reserved)
            if result:
                vertices, err = result
                worst = max(worst, err*ppm)
            else:
                kept += 1
            for p in vertices:
                reserved[p[:3]] += 1
            cull = int(closed(*weld(vertices)))
            buckets[cull].extend(vtx.setdefault((*v[:10], v[-1] | cull), len(vtx)) for v in vertices)
        idx.extend(buckets[1])
        idx.extend(buckets[0])
        print("group", i, "cull", len(buckets[1])//3, "double", len(buckets[0])//3)
        table.extend(GROUP.pack(base, len(idx)-base, *wall))
    if offset != ni:
        raise ValueError("incomplete draw groups")
    output = b''.join([HEADER.pack(magic, len(vtx), len(idx), ng, nc, *camera), table,
                       data[start-40*nc:start], b''.join(VERTEX.pack(*v) for v in vtx),
                       np.array(idx, '<u4').tobytes(), tail])
    out.write_bytes(output)
    print('parts', original_count, 'unchanged', kept, 'worst px', worst)
    print(out, 'vertices', len(vtx), 'triangles', len(idx)//3, 'bytes', len(output))


if __name__ == '__main__':
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument('path', type=Path)
    cli.add_argument('-o', '--output', type=Path, required=True)
    cli.add_argument('--pixels', type=float, default=.85)
    cli.add_argument('--size', type=int, default=800)
    cli.add_argument('--ratio', type=float, default=.14)
    a = cli.parse_args()
    if a.path.resolve() == a.output.resolve() or (a.output.exists() and a.output.samefile(a.path)):
        cli.error('output must be separate')
    if not (0 < a.pixels < math.inf and a.size > 0 and 0 < a.ratio <= 1):
        cli.error('expected positive size, pixels and 0 < ratio <= 1')
    build(a.path, a.output, a.pixels, a.size, a.ratio)
