"""Blender background script. Only reads trusted binary output of lod.py or convert.py.
Append sampled visibility (ambient, sun, each light) to a new HMI3D002 file.
"""
from mathutils.bvhtree import BVHTree
from mathutils import Vector
from pathlib import Path
import math
import struct
import sys


def bake(path, destination):
    if path.resolve() == destination.resolve() or destination.suffix != '.hmi3d':
        raise ValueError('use a separate .hmi3d output')
    blob = path.read_bytes()
    magic, n, ni, ng, nv, *camera = struct.unpack_from('<8s4I4fI', blob)
    if magic != b'HMI3D002':
        raise ValueError('use convert.py --devices and optionally lod.py first')
    base = 44+20*ng+40*nv
    end = base+20*n
    v = list(struct.iter_unpack('<fff4b4B', blob[base:end]))
    # Near walls fade dynamically. Exclude walls and light diffusers as occluders.
    first, count = struct.unpack_from('<II', blob, 44)
    faces = [f for f in struct.iter_unpack('<III', blob[end+4*first:end+4*(first+count)])
             if not any(v[i][-1] >> 1 for i in f)]
    tree = BVHTree.FromPolygons([p[:3] for p in v], faces, all_triangles=True)
    offset = end+4*ni
    devices, = struct.unpack_from('<I', blob, offset)
    offset += 4
    lights = []
    for _ in range(devices):
        _, nl, na, nf = struct.unpack_from('<32s3I', blob, offset)
        offset += 44
        for _ in range(nl):
            lights.append(Vector(struct.unpack_from('<3f', blob, offset)))
            offset += 28
        offset += na*44+nf*92
    if offset != len(blob):
        raise ValueError('unexpected device table size or already baked')
    rays = []
    for i in range(48):
        a = i*2.39996323
        y = (i+.5)/24-1
        r = math.sqrt(1-y*y)
        rays.append(Vector((r*math.cos(a), y, r*math.sin(a))))
    pivot = Vector(camera[:3])
    sun = pivot+Vector((-1.10, 1.10, .58))*camera[3]

    def visibility(o, target, radius):
        delta = target-o
        if delta.length <= .24:
            return 1
        clear = 0
        for ray in rays[::6]:
            d = delta+ray*radius
            if tree.ray_cast(o, d.normalized(), max(.001, d.length-radius*.65))[3] is None:
                clear += 1
        return clear/8

    stride = 2+len(lights)
    baked = bytearray(struct.pack('<8sII', b'VISIB001', n, stride))
    cache = {}
    for vertex in v:
        key = vertex[:6]
        if key not in cache:
            normal = Vector(vertex[3:6]).normalized()
            o = Vector(vertex[:3])+normal*.008
            total, blocked = 0., 0.
            for ray in rays:
                w = normal.dot(ray)
                if w <= 0:
                    continue
                total += w
                d = tree.ray_cast(o, ray, 1.18)[3]
                if d is not None:
                    blocked += w*(1-d/1.18)**2
            terms = [1-.78*blocked/max(.01,total), visibility(o,sun,camera[3]*.33)]
            terms.extend(visibility(o, lamp, .16) for lamp in lights)
            cache[key] = bytes(round(255*x) for x in terms)
        baked.extend(cache[key])
    destination.write_bytes(blob+baked)
    print('BAKED', n, len(cache), stride, len(baked), destination)


if __name__ == '__main__':
    bake(*(Path(p) for p in sys.argv[sys.argv.index('--')+1:]))
