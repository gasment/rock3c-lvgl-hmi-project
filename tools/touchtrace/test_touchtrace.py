import argparse
import contextlib
import csv
import gzip
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest import mock

import touchtrace as tt

INITIAL = dict(slot=1, x=[100, 300], y=[200, 400], name="touch",
               limits={"47":[0,1], "53":[0,799], "54":[0,1279], "57":[0,65535]})
DOWN = [(3,57,9), (3,54,420), (1,330,1)]
UP = [(3,57,-1), (1,330,0)]


def report(t, values):
    return tt.pack(values+[tt.SYNC], t)


def options(**kw):
    return argparse.Namespace(**(dict(speed=1, loops=1, clip=None, range=None,
                                      before=1.5, after=0.5) | kw))


def recording(src, raw, start=0, end=1000000):
    tt.save(src/"meta.json", dict(sha256=tt.digest(raw), start=start, end=end, format=1,
                                  initial=INITIAL, trace=True, page="test"))
    (src/"touch.bin").write_bytes(raw)
    return tt.load(src)


def perf_rows(samples, gaps=()):
    prev = None
    for t, seq, render, demand in samples:
        gap = seq in gaps
        active = bool(prev and prev[2] and not gap)
        yield dict(elapsed_us=t, vblank_seq=seq, render_us=render, interval_us=t-prev[0] if prev and not gap else 0,
                   continuous_next=str(bool(demand)).lower(), active_interval=str(active).lower(),
                   missed_vblank=((seq-prev[1]) & 0xffffffff)-1 if active else 0,
                   gap_before=str(gap).lower(), budget_ns=16644571, dropped_total=len(gaps))
        prev = t, seq, demand


class Tests(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.src = Path(work.name)
        self.raw = report(1000, DOWN) + report(2010, [(3,53,360)]) + report(3010, UP)

    def test_multitouch_and_seed(self):
        raw = report(1, DOWN) + report(2, [(3,47,0), (3,57,5)]) + report(3, [
            (3,57,-1), (3,47,1)]) + report(4, UP)
        events = list(tt.frames(raw, INITIAL))
        self.assertEqual(events[1]["points"], {1:(300,420), 0:(100,200)})
        self.assertEqual(tt.gestures(events), ([(0,3)],None))
        replay = list(tt.frames(b"".join(map(tt.encode, events)), INITIAL | dict(slot=0,x=[1,1],y=[1,1])))
        self.assertEqual([r["points"] for r in events], [r["points"] for r in replay])

    def test_schedule(self):
        meta, frames = recording(self.src, self.raw+report(20000, DOWN)+report(50000, UP))
        for rate in (0.5,1,1.5):
            schedule = tt.plan(meta, frames, options(speed=rate,loops=2))
            self.assertEqual([r[0] for r in schedule],
                             [round((i*1000000+v)/rate) for i in range(2) for v in (1000,2010,3010,20000,50000)])
        schedule = tt.plan(meta, frames, options(range=(.0015,.0025)))
        self.assertEqual([r[0] for r in schedule], [0,1010,2010])
        with self.assertRaises(ValueError):
            tt.check_path(schedule, frames, self.src)

    def test_injection_and_cancel(self):
        meta, frames = recording(self.src, self.raw)
        plan = tt.plan(meta, frames, options())
        with mock.patch.object(tt, "ioctl_read", return_value=b"\0"*96), \
             mock.patch.object(tt, "brightness", return_value=[99]), \
             mock.patch.object(tt.os, "write", side_effect=lambda fd,b: len(b)) as w, \
             mock.patch.object(tt, "now", return_value=4000), \
             mock.patch.object(tt.select,"select", return_value=([],[],[])), \
             mock.patch.object(tt.time, "sleep") as sleep:
            observed = []
            def before_write(report):
                observed.append((w.call_count, report))
            _, timing = tt.run_plan(8, plan, 0, 6000, before_write)
            self.assertEqual(observed, [(i, entry[2]) for i, entry in enumerate(plan)])
            self.assertEqual([r["error_us"] for r in timing], [3000,1990,990])
            echo = list(tt.frames(b"".join(c.args[1] for c in w.call_args_list),INITIAL))
            tt.check_path(plan, echo, self.src)
            w.reset_mock()
            w.side_effect = [len(tt.encode(plan[0][2])), KeyboardInterrupt(), 0]
            with self.assertRaises(KeyboardInterrupt):
                tt.run_plan(8, plan, 0, 6000)
            self.assertTrue(w.call_args.args[1].endswith(tt.pack([tt.SYNC])))
            self.assertIn(tt.pack([(3,57,-1)]),w.call_args.args[1])

    @unittest.skipUnless(os.name == "posix", "Linux fd/select")
    def test_capture_pipe(self):
        import fcntl
        rd, wr = os.pipe()
        self.addCleanup(os.close, wr)
        self.addCleanup(os.close, rd)
        target = self.src/"test"
        info = dict(device=f"/proc/self/fd/{rd}",revision=5,layout="a",gestures="b",pid=3,gateway="g")
        def emit(*args, **kwargs):
            if args[0] != "READY 1s  revision=5  page=test":
                return
            start = tt.now()
            os.write(wr, report(start, DOWN)+report(start+1000,UP))
        with mock.patch.object(tt, "board", return_value=info), \
             mock.patch.object(tt, "device_state", return_value=INITIAL), \
             mock.patch.object(tt, "brightness", return_value=[33]), \
             mock.patch.object(fcntl, "ioctl"), mock.patch("builtins.print", side_effect=emit):
            tt.capture(options(seconds=1, page="test", perf=False, touch_only=True,out=target))
        meta, data = tt.load(target)
        self.assertEqual(tt.gestures(data), ([(0,1)],None))
        self.assertLessEqual(meta["start"],data[0]["t"])
        self.assertEqual(target.stat().st_mode & 0o077, 0)

    def test_invalid(self):
        for raw in (self.raw[:-1], self.raw[:-24], report(3, [(0,3,0)]), report(1,[(1,30,1)]),
                    report(1,[(3,53,800)]), report(1,UP), self.raw+report(1,DOWN)):
            with self.assertRaises(ValueError):
                list(tt.frames(raw, INITIAL))
        meta, frames = recording(self.src, self.raw+report(4000,DOWN))
        self.assertEqual(tt.gestures(frames), ([(0,2)],3))
        self.assertEqual(len(tt.plan(meta, frames, options())), 3)
        (self.src/"touch.bin").write_bytes(self.raw)
        with self.assertRaises(ValueError):
            tt.load(self.src)

    def test_guards(self):
        info = dict(brightness=[80], revision=7, layout="a", gestures="b")
        meta, frames = recording(self.src, self.raw)
        args = options(origin=meta | dict(board=info), page="test", plan=tt.plan(meta, frames, options()),
                       region=[290,410,370,430])
        tt.verify(args, info, INITIAL)
        for key,value in [("brightness",[0]), ("layout","changed"), ("gestures","changed")]:
            with self.assertRaises(ValueError):
                tt.verify(args, info | {key:value}, INITIAL)
        args.region[2] = 310
        with self.assertRaises(ValueError):
            tt.verify(args, info, INITIAL)

    def test_gap_idle_wrap(self):
        data = [(20,0xffffffff,1,1), (30,0,1,0), (130,10,1,1), (160,13,1,0)]
        times = {seq:1000000+t for t,seq,_,_ in data}
        rows = list(perf_rows(data, {13}))
        out, start = tt.correlate(rows,times,times)
        self.assertEqual(start,1000000)
        self.assertEqual([f["missed"] for f in out], [0]*4)
        self.assertTrue(out[-1]["gap"])
        with self.assertRaises(ValueError):
            tt.correlate(rows, times | {10:9}, times)
        raw = tt.raw_flips(times,times)
        self.assertTrue(all(f["missed"] is None for f in raw))
        self.assertEqual(raw[2]["candidate"],9)


if __name__ == "__main__":
    unittest.main()
