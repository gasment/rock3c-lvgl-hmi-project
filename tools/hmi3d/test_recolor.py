"""Check offline palette changes against both HMI3D layouts."""
import struct
import unittest

from recolor import recolor


def triangle(magic, colors):
    header = struct.pack("<8s4I4fI", magic, 3, 3, 1, 1, 0, 0, 0, 2, 0)
    group = struct.pack("<II3f", 0, 3, 0, 0, 0)
    # A palette key also occurs in a non-vertex field.
    camera = struct.pack("<32sff", b"top", 0, 90)
    vertices = b"".join(
        struct.pack("<3f4b3sB", x, 0, z, 0, 127, 0, 0, bytes.fromhex(rgb),
                    2 if magic == b"HMI3D002" else 0)
        for (x, z), rgb in zip(((0, 0), (0, 1), (1, 0)), colors)
    )
    devices = (struct.pack("<I32s3I", 1, b"top", 0, 0, 0)
               if magic == b"HMI3D002" else b"")
    return header + group + camera + vertices + struct.pack("<3I", 0, 1, 2) + devices


class RecolorTests(unittest.TestCase):
    def test_only_vertex_rgb_changes_without_cascading(self):
        for version in (b"HMI3D001", b"HMI3D002"):
            with self.subTest(version=version):
                original = triangle(version, ["746f70", "abcdef", "012345"])
                expected = triangle(version, ["ABCDEF", "123456", "012345"])
                self.assertEqual(recolor(original, {"746F70": "ABCDEF", "abcdef": "123456"}),
                                 expected)

    def test_invalid_palette(self):
        original = triangle(b"HMI3D001", ["abcdef"] * 3)
        for palette in ({}, [], {"abc": "ffffff"}, {"abcdef": "#ffffff"},
                        {"abcdef": 0}, {"abcdef": "gggggg"}):
            with self.subTest(palette=palette), self.assertRaisesRegex(ValueError, "RRGGBB"):
                recolor(original, palette)
        with self.assertRaisesRegex(ValueError, "duplicate"):
            recolor(original, {"abcdef": "123456", "ABCDEF": "123456"})
        with self.assertRaisesRegex(ValueError, "unmatched colors: 746f70"):
            recolor(original, {"abcdef": "123456", "746f70": "ffffff"})

    def test_invalid_mesh(self):
        original = triangle(b"HMI3D001", ["abcdef"] * 3)
        for invalid in (original[:43], b"HMI3D003" + original[8:], original[:-1],
                        original[:8] + bytes(4) + original[12:]):
            with self.subTest(size=len(invalid)), self.assertRaisesRegex(ValueError, "HMI3D"):
                recolor(invalid, {"abcdef": "123456"})

    def test_preserve_model_data(self):
        original = triangle(b"HMI3D002", ["abcdef", "012345", "abcdef"])
        result = recolor(original, {"abcdef": "654321"})
        self.assertEqual(len(result), len(original))
        self.assertNotEqual(result, original)
        # Preserve geometry, flags, indices, devices and the baked visibility table.
        nv, _, ng, nc = struct.unpack_from("<4I", original, 8)
        start = 44 + 20 * ng + 40 * nc
        restored = bytearray(result)
        for channel in (16, 17, 18):
            offsets = slice(start + channel, start + 20 * nv, 20)
            restored[offsets] = original[offsets]
        self.assertTrue(restored == original)


if __name__ == "__main__":
    unittest.main()
