"""Self-contained M0 format and conversion checks. No bedroom assets required."""
import hashlib
import json
import math
from pathlib import Path
import struct
import tempfile
import unittest

import yaml

import convert


def glb(doc, data):
    payload = json.dumps(doc).encode()
    payload += b" " * (-len(payload) % 4)
    data = data + bytes(-len(data) % 4)
    size = 28 + len(payload) + len(data)
    return (struct.pack("<4sIII4s", b"glTF", 2, size, len(payload), b"JSON") + payload
            + struct.pack("<I4s", len(data), b"BIN\0") + data)


class ConverterTests(unittest.TestCase):
    def setUp(self):
        self.cfg = {
            "schema": "hmi-model/1", "root": "Room", "source": "Room.glb",
            "camera": {"pivot": [0, 0, 0], "framing": "fixed_sphere", "initial": "top",
                       "presets": {"front": {"yaw": -25, "pitch": 45}, "top": {"yaw": 0, "pitch": 90}}},
            "walls": {"base": {"node": "Wall", "outward": [1, 0, 0]}},
            "devices": {"ac": {"node": "Device", "anchors": {"main": {"local": [1, 0, 0]}},
                               "emitters": [{"node": "Lamp", "material": "LED"}],
                               "effects": {"flow": {"type": "airflow", "lanes": 1, "width": [1, 1],
                                                    "start": [0, 0, 0], "control": [0, 0, 1],
                                                    "end": [0, 1, 2], "across": [1, 0, 0],
                                                    "replace_node": "Wind"}}}},
        }
        self.data = bytearray()
        for pos in ((0, 0, 0), (1, 0, 0), (0, 1, 0)):
            self.data.extend(struct.pack("<6f", *pos, 0, 0, 1))
        self.data.extend(bytes([0, 1, 2]))
        r = math.sqrt(.5)
        self.g = {
            "asset": {"version": "2.0"}, "scenes": [{"nodes": [0]}],
            "nodes": [{"name": "Room", "children": [1, 3]},
                      {"name": "Wall", "rotation": [0, r, 0, r], "children": [2]},
                      {"name": "Door", "translation": [0, 0, 2], "mesh": 0},
                      {"name": "Device", "translation": [0, 1, 0], "children": [4, 5]},
                      {"name": "Lamp", "mesh": 0}, {"name": "Wind", "mesh": 0}],
            "meshes": [{"primitives": [{"attributes": {"POSITION": 0, "NORMAL": 1},
                                        "indices": 2, "material": 0}]}],
            "materials": [{"name": "LED", "pbrMetallicRoughness": {"baseColorFactor": [1, .5, 0, 1]}}],
            "accessors": [{"bufferView": 0, "componentType": 5126, "count": 3, "type": "VEC3"},
                          {"bufferView": 0, "byteOffset": 12, "componentType": 5126, "count": 3, "type": "VEC3"},
                          {"bufferView": 1, "componentType": 5121, "count": 3, "type": "SCALAR"}],
            "bufferViews": [{"buffer": 0, "byteLength": 72, "byteStride": 24},
                            {"buffer": 0, "byteOffset": 72, "byteLength": 3}],
            "buffers": [{"byteLength": len(self.data)}],
        }

    def compile(self):
        return convert.compile_model(self.cfg, glb(self.g, self.data))

    def test_abi_transforms_wall_batching_and_anchors(self):
        binary, report = self.compile()
        self.assertEqual((binary, report), self.compile())
        self.assertEqual(report["source"]["triangles"], 3)
        self.assertEqual(report["anchor_positions"]["ac.main"], (1, 1, 0))
        self.assertEqual(report["removed_nodes"], ["Wind"])
        header = struct.unpack_from("<8s4I4fI", binary)
        self.assertEqual(header[:8], (b"HMI3D001", 6, 6, 2, 2, 0, 0, 0))
        self.assertAlmostEqual(header[8], 3)
        self.assertEqual(header[9], 1)
        self.assertEqual(struct.unpack_from("<II3f", binary, 44), (0, 3, 0, 0, 0))
        self.assertEqual(struct.unpack_from("<II3f", binary, 64), (3, 3, 1, 0, 0))
        self.assertEqual(struct.unpack_from("<32sff", binary, 124), (b"top"+bytes(29), 0, 90))
        door = struct.unpack_from("<3f4b4B", binary, 164)
        self.assertAlmostEqual(door[2], 0)
        self.assertEqual(door[:2], (2, 0))
        self.assertEqual(door[3:], (127, 0, 0, 0, 255, 188, 0, 0))
        self.assertEqual(struct.unpack("<6I", binary[284:]), (3, 4, 5, 0, 1, 2))

    def test_device_binary_and_rotation(self):
        # Device local X becomes world -Z, local Z becomes world X.
        self.g["nodes"][3]["rotation"] = self.g["nodes"][1]["rotation"]
        self.cfg["devices"]["ac"]["lights"] = [{"local": [1, 0, 2], "color": "#FF8000", "gain": 1.25}]
        doc = glb(self.g, self.data)
        original, _ = convert.compile_model(self.cfg, doc)
        binary, report = convert.compile_model(self.cfg, doc, devices=True)
        self.assertEqual((binary, report), convert.compile_model(self.cfg, doc, devices=True))
        self.assertEqual(binary[:8], b"HMI3D002")
        self.assertEqual(report["devices"][0]["emitter_triangles"], 1)
        self.assertEqual(len(binary), len(original)+4+44+28+44+92)
        self.assertEqual(binary[183:284:20], bytes([0, 0, 0, 2, 2, 2]))
        self.assertEqual(binary[284:308], original[284:])
        tail = binary[len(original):]
        self.assertEqual(report["device_bytes"], len(tail))
        self.assertEqual(struct.unpack_from("<I32s3I", tail), (1, b"ac"+bytes(30), 1, 1, 1))
        for actual, expected in zip(struct.unpack_from("<7f", tail, 48), (2, 1, -1, 1, 128/255, 0, 1.25)):
            self.assertAlmostEqual(actual, expected)
        anchor = struct.unpack_from("<32s3f", tail, 76)
        self.assertEqual(anchor[0], b"main"+bytes(28))
        self.assertAlmostEqual(anchor[1], 0)
        self.assertEqual(anchor[2:], (1, -1))
        flow = struct.unpack_from("<32s14fI", tail, 120)
        self.assertEqual(flow[0], b"flow"+bytes(28))
        for actual, expected in zip(flow[1:], (0, 1, 0, 1, 1, 0, 2, 2, 0, 0, 0, -1, 1, 1, 1)):
            self.assertAlmostEqual(actual, expected)

    def test_device_limits_and_tail(self):
        ac = self.cfg["devices"]["ac"]
        doc = glb(self.g, self.data)
        for field, too_many in (("lights", [{"local": [0, 0, 0], "color": "#FFFFFF", "gain": 1}] * 5),
                                 ("anchors", {f"x{i}": {"local": [0, 0, 0]} for i in range(5)}),
                                 ("effects", {f"x{i}": dict(ac["effects"]["flow"], replace_node=None)
                                              for i in range(2)})):
            if field == "effects":
                for effect in too_many.values():
                    del effect["replace_node"]
            original = ac.get(field, [])
            ac[field] = too_many
            with self.assertRaisesRegex(ValueError, "at most"):
                convert.compile_model(self.cfg, doc, devices=True)
            ac[field] = original
        ac["anchors"] = {"x"*32: {"local": [0, 0, 0]}}
        with self.assertRaisesRegex(ValueError, "ID"):
            convert.compile_model(self.cfg, doc, devices=True)
        ac["anchors"] = {}
        ac["effects"]["flow"]["lanes"] = 65
        with self.assertRaisesRegex(ValueError, "airflow"):
            convert.compile_model(self.cfg, doc, devices=True)
        ac["effects"]["flow"]["lanes"] = 64
        tail = convert.compile_model(self.cfg, doc, devices=True)[0][308:]
        for bad in (tail[:-1], tail+b"\0", struct.pack("<I", 9)):
            with self.assertRaises(ValueError):
                convert.device_table.validate(bad)

    def test_distinct_devices_shared_geometry(self):
        self.g["nodes"][0]["children"].append(6)
        self.g["nodes"].append({"name": "Other", "mesh": 0})
        self.cfg["devices"]["second"] = {"node": "Other", "emitters": [{"node": "Other"}]}
        binary, report = convert.compile_model(self.cfg, glb(self.g, self.data), devices=True)
        self.assertEqual(binary[183:344:20], bytes([0]*3+[2]*3+[4]*3))
        self.assertEqual([d["id"] for d in report["devices"]], ["ac", "second"])

    def test_lod_preserves_owners_and_device_table(self):
        try:
            import lod
        except ModuleNotFoundError as exc:
            if exc.name in {"fast_simplification", "igl", "numpy", "scipy"}:
                self.skipTest("optional LOD dependencies not installed")
            raise
        # Overlapping equal-color triangles owned by distinct devices must stay distinct.
        self.g["nodes"][0]["children"].append(6)
        self.g["nodes"].append({"name": "Other", "mesh": 0, "translation": [0, 1, 0]})
        self.cfg["devices"]["second"] = {"node": "Other", "emitters": [{"node": "Other"}]}
        with tempfile.TemporaryDirectory() as tmp:
            src, dst = (Path(tmp)/name for name in ("model.hmi3d", "model.lod.hmi3d"))
            for use_devices in (False, True):
                raw, report = convert.compile_model(self.cfg, glb(self.g, self.data), devices=use_devices)
                src.write_bytes(raw)
                lod.build(src, dst, .85, 800, .14)
                out = dst.read_bytes()
                self.assertEqual(out[:8], raw[:8])
                if use_devices:
                    self.assertEqual(out[-report["device_bytes"]:], raw[-report["device_bytes"]:])
                    self.assertEqual(sorted(out[183:344:20]), [0]*3+[2]*3+[4]*3)
            for bad in (raw[:-1], raw[:243]+bytes([6])+raw[244:], raw[:243]+bytes([4])+raw[244:]):
                src.write_bytes(bad)
                with self.assertRaises(ValueError):
                    lod.build(src, dst, .85, 800, .14)
                self.assertEqual(dst.read_bytes(), out)

    def test_corrupt_data(self):
        with self.assertRaisesRegex(ValueError, "header"):
            convert.compile_model(self.cfg, glb(self.g, self.data)[:-1])
        self.data[-1] = 3
        with self.assertRaisesRegex(ValueError, "index outside"):
            self.compile()
        self.data[-1] = 2
        struct.pack_into("<f", self.data, 0, float("nan"))
        with self.assertRaisesRegex(ValueError, "nonfinite"):
            self.compile()
        self.g["bufferViews"][0]["byteLength"] -= 1
        with self.assertRaisesRegex(ValueError, "extent"):
            self.compile()

    def test_hierarchy(self):
        self.g["nodes"][1]["scale"] = [1, -1, 1]
        with self.assertRaisesRegex(ValueError, "scale"):
            self.compile()
        del self.g["nodes"][1]["scale"]
        self.g["nodes"][2]["children"] = [0]
        with self.assertRaisesRegex(ValueError, "cycle"):
            self.compile()

    def test_device_scope(self):
        ac = self.cfg["devices"]["ac"]
        ac["effects"]["flow"]["across"] = [0, 0, 1]
        with self.assertRaisesRegex(ValueError, "parallel"):
            self.compile()
        ac["emitters"][0]["node"] = "Door"
        with self.assertRaisesRegex(ValueError, "emitter"):
            self.compile()
        ac["node"] = "Wall"
        with self.assertRaisesRegex(ValueError, "overlap"):
            self.compile()

    def test_material_override_only_on_named_walls(self):
        self.g["materials"][0]["alphaMode"] = "BLEND"
        with self.assertRaisesRegex(ValueError, "Door.*opaque"):
            self.compile()
        self.cfg["import_overrides"] = {"opaque_walls": ["base"]}
        with self.assertRaisesRegex(ValueError, "Lamp.*opaque"):
            self.compile()

    def test_no_external_dependencies(self):
        self.g["buffers"][0]["uri"] = "external.bin"
        with self.assertRaisesRegex(ValueError, "local buffer"):
            self.compile()
        del self.g["buffers"][0]["uri"]
        self.g["extensionsRequired"] = ["KHR_draco_mesh_compression"]
        with self.assertRaisesRegex(ValueError, "unsupported"):
            self.compile()

    def test_invalid_manifest_preserves_previous_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            manifest = Path(tmp) / "Room.model.yaml"
            out = Path(tmp) / "Room.hmi3d"
            (Path(tmp) / "Room.glb").write_bytes(glb(self.g, self.data))
            manifest.write_text(yaml.safe_dump(self.cfg), encoding="utf-8")
            convert.convert(manifest, out)
            old = out.read_bytes()
            report = out.with_suffix(".hmi3d.json").read_bytes()
            self.assertEqual(json.loads(report)["sha256"], hashlib.sha256(old).hexdigest())
            for bad, message in (("root: A\nroot: B", "duplicate"), ("source: ../Room.glb", "sibling")):
                manifest.write_text(bad, encoding="utf-8")
                with self.assertRaisesRegex(ValueError, message):
                    convert.convert(manifest, out)
                self.assertEqual(out.read_bytes(), old)
                self.assertEqual(out.with_suffix(".hmi3d.json").read_bytes(), report)


if __name__ == "__main__":
    unittest.main()
