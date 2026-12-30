#!/usr/bin/env python3
"""Standalone ROCK 3C touch recorder, replay planner and DRM correlator."""
import argparse
import bisect
import contextlib
import csv
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import select
import signal
import struct
import subprocess
import sys
import time

ROOT = Path("/var/lib/rock3c-lvgl-hmi")
EVENT = struct.Struct("=qqHHi")  # Linux 64-bit input_event
SLOT, X, Y, TRACK, TOUCH = 47, 53, 54, 57, 330
KEYS = {TOUCH, 325, 333, 334, 335, 328}
SYNC = (0, 0, 0)
MAX_BYTES = 16 << 20


def check(ok, why):
    if not ok:
        raise ValueError(why)


def now():
    return time.monotonic_ns() // 1000


def digest(b):
    return hashlib.sha256(b).hexdigest()


def save(path, data):
    with path.open("x", encoding="utf8") as out:
        json.dump(data, out, ensure_ascii=False, separators=(",", ":"), allow_nan=False)


def table(path, rows, fields):
    with path.open("x", newline="", encoding="utf8") as out:
        writer = csv.DictWriter(out, fieldnames=fields.split())
        writer.writeheader()
        writer.writerows(rows)


def board():
    pid = int(subprocess.check_output(["pidof", "rock3c-lvgl-hmi"]))
    proc = Path("/proc") / str(pid)
    paths = {os.path.realpath(p) for p in (proc / "fd").iterdir()}
    devices = [p for p in paths if re.fullmatch(r"/dev/input/event\d+", p)]
    check(len(devices) == 1, "expected one touchscreen opened by LVGL")
    layout = (ROOT / "layout.json").read_bytes()
    gestures = ROOT / "gestures.json"
    gateway = Path("/proc") / str(int(subprocess.check_output(["pidof", "hmi-gateway"])))
    return dict(pid=pid, device=devices[0], boot=Path("/proc/sys/kernel/random/boot_id").read_text().strip(),
                gateway=digest((gateway/"exe").read_bytes()),
                revision=json.loads(layout).get("revision"), layout=digest(layout),
                gestures=digest(gestures.read_bytes()) if gestures.exists() else None,
                version=Path("/opt/rock3c-lvgl-hmi/VERSION").read_text().strip(),
                renderer=digest((proc / "exe").read_bytes()), brightness=brightness())


def brightness():
    return [int(p.read_text()) for p in sorted(Path("/sys/class/backlight").glob("*/actual_brightness"))]


def ioctl_read(fd, nr, n, prefix=b""):
    import fcntl
    buf = bytearray(n)
    buf[:len(prefix)] = prefix
    fcntl.ioctl(fd, 0x80004500 | n << 16 | nr, buf)
    return buf


def device_state(fd):
    def axis(code):
        return struct.unpack("=6i", ioctl_read(fd, 0x40 + code, 24))

    def mt(code):
        return list(struct.unpack(f"={count+1}i", ioctl_read(
            fd, 0x0a, (count+1)*4, struct.pack("=i", code)))[1:])

    bits = int.from_bytes(ioctl_read(fd, 0x23, 8), "little")
    check(all(bits >> k & 1 for k in (X, Y, SLOT, TRACK)), "requires a type B MT touchscreen")
    axes = {str(k): axis(k) for k in range(64) if bits >> k & 1}
    count = axes[str(SLOT)][2] + 1
    check(1 <= count <= 64 and axes[str(SLOT)][1] == 0, "invalid MT slots")
    keys = int.from_bytes(ioctl_read(fd, 0x18, 96), "little")
    check(not any(keys >> k & 1 for k in KEYS) and all(t == -1 for t in mt(TRACK)),
          "release all contacts before starting")
    return dict(name=ioctl_read(fd, 0x06, 128).split(b"\0")[0].decode(errors="replace"),
                limits={k: list(v[1:3]) for k, v in axes.items()},
                slot=axes[str(SLOT)][0], x=mt(X), y=mt(Y))


def frames(raw, initial):
    # Hold a complete report together. Slot and coordinate deltas persist across contacts.
    check(len(raw) <= MAX_BYTES and len(raw) % EVENT.size == 0, "invalid event stream size")
    slot = initial["slot"]
    xs, ys = list(initial["x"]), list(initial["y"])
    limits = initial["limits"]
    active, keys, events = set(), set(), []
    last = 0
    for sec, us, kind, code, val in EVENT.iter_unpack(raw):
        stamp = sec*1000000 + us
        check(0 <= us < 1000000 and stamp >= last, "non-monotonic evdev clock")
        last = stamp
        if not events:
            initial_slot = slot
        if kind == 3:
            check(str(code) in limits and (code in (0, 1, 24, 28) or 47 <= code <= 61),
                  f"unsupported ABS {code}")
            lo, hi = limits[str(code)]
            check(lo <= val <= hi or (code == TRACK and val == -1), "out-of-range ABS")
            if code == SLOT:
                slot = val
            elif code == X:
                xs[slot] = val
            elif code == Y:
                ys[slot] = val
            elif code == TRACK:
                if val == -1:
                    check(slot in active, "orphan release")
                    active.remove(slot)
                else:
                    check(slot not in active, "overlapping tracking IDs")
                    active.add(slot)
        elif kind == 1:
            check(code in KEYS and val in (0, 1), "non-touch key")
            (keys.add if val else keys.discard)(code)
        elif kind == 4 and code == 5:
            pass  # MSC_TIMESTAMP retained in recording, not injected into the device
        else:
            check(kind == 0 and code == 0, "SYN_DROPPED or unsupported event")
        events.append((kind, code, val))
        if kind == 0:
            yield dict(t=stamp, events=events, slot=initial_slot, down=bool(active or TOUCH in keys),
                       busy=bool(active or keys), points={s: (xs[s], ys[s]) for s in active})
            events = []
    check(not events, "incomplete SYN_REPORT")


def gestures(reports):
    groups = []
    start = None
    for i, r in enumerate(reports):
        if start is None and r["busy"]:
            start = i
        if start is not None and not r["busy"]:
            groups.append((start, i))
            start = None
    return groups, start


def window(reports, start, end):
    groups, _ = gestures(reports)
    return [(a, b) for a, b in groups if reports[a]["t"] <= end and reports[b]["t"] >= start]


def read_stream(fd, until):
    data = bytearray()
    while True:
        remaining = until - now()
        if remaining <= 0 or not select.select([fd], [], [], remaining/1e6)[0]:
            break
        block = os.read(fd, EVENT.size * 1024)
        check(block and len(data)+len(block) <= MAX_BYTES, "input disconnected or buffer full")
        data.extend(block)
    return data


def perf(path, body=None):
    conn = http.client.HTTPConnection("127.0.0.1", 8765, timeout=4)
    try:
        conn.request("POST" if body else "GET", "/api/"+path, json.dumps(body) if body else None,
                     {"X-HMI-Display-Key": (ROOT/"display-key").read_text().strip(),
                      "Content-Type": "application/json"})
        res = conn.getresponse()
        check(res.status == 200, f"panel API HTTP {res.status}")
        if body:
            check(json.load(res)["ok"], "performance capture failed")
            return
        for line in res:
            if line.startswith(b"data:"):
                return json.loads(line[5:])["entities"]["panel.performance_status"]
        raise ValueError("no performance status")
    finally:
        conn.close()


@contextlib.contextmanager
def trace(out, seconds):
    # Never touch global tracing options. No trace_pipe reader in the measurement loop.
    base = Path("/sys/kernel/tracing/instances") / f"hmi-touch-{os.getpid()}"
    base.mkdir()
    def put(key, value):
        (base / key).write_text(str(value))
    try:
        put("tracing_on", 0)
        put("trace_clock", "mono")
        put("buffer_size_kb", max(1024, seconds*16))
        for event in ("drm_vblank_event", "drm_vblank_event_delivered"):
            put("events/drm/"+event+"/enable", 1)
        put("tracing_on", 1)
        yield
    finally:
        try:
            put("tracing_on", 0)
            put("events/enable", 0)
            stats = "\n".join(p.read_text() for p in sorted(base.glob("per_cpu/cpu*/stats")))
            (out/"stats.txt").write_text(stats)
            (out/"drm.txt").write_bytes((base/"trace").read_bytes())
        finally:
            base.rmdir()


def read_trace(out):
    stats = (out/"stats.txt").read_text()
    check("entries:" in stats and not re.search(r"(?:overrun|dropped events):\s*[1-9]", stats),
          "trace buffer lost events")
    delivered, ticks = {}, {}
    crtcs = set()
    for line in (out/"drm.txt").read_text(errors="replace").splitlines():
        if not line or line.startswith("#"):
            continue
        m = re.search(r"(\d+)\.(\d+): drm_vblank_event(_delivered)?: (.*)", line)
        check(m, "unsupported DRM trace format")
        sec, frac, sent, body = m.groups()
        t = int(sec)*1000000 + int((frac+"000000")[:6])
        args = dict(re.findall(r"(\w+)=(\d+)", body))
        crtcs.add(args.get("crtc"))
        seq = int(args["seq"])
        if sent:
            delivered[seq] = t
        else:
            ticks[seq] = int(args["time"])//1000
    check(len(crtcs - {None}) <= 1, "multiple DRM CRTCs")
    return ticks, delivered


def load(src):
    meta = json.loads((src/"meta.json").read_text())
    raw = (src/"touch.bin").read_bytes()
    check(meta["format"] == 1 and digest(raw) == meta["sha256"], "recording checksum mismatch")
    reports = list(frames(raw, meta["initial"]))
    if reports:
        check(meta["start"] <= reports[0]["t"] <= reports[-1]["t"] <= meta["end"],
              "touch timestamps outside capture")
    return meta, reports


def capture(args, replay=None):
    import fcntl
    info = board()
    out = args.out
    seconds = args.seconds
    if args.perf:
        status = perf("live?mode=panel")
        check(status["state"] != "collecting", "capture already running")
        seconds = int(status["attributes"]["duration"])
    check(1 <= seconds <= 600, "duration must be 1..600 seconds")
    if replay:
        if not args.perf:
            seconds = max(seconds, (replay[-1][0]+1299999)//1000000)
        check(seconds <= 600 and replay[-1][0] < seconds*1000000, "replay exceeds capture window")
    out.mkdir(mode=0o700)
    flags = os.O_RDWR if replay else os.O_RDONLY
    with contextlib.ExitStack() as stack:
        fd = os.open(info["device"], flags | os.O_CLOEXEC | os.O_NONBLOCK)
        stack.callback(os.close, fd)
        fcntl.ioctl(fd, 0x400445a0, struct.pack("=i", time.CLOCK_MONOTONIC))
        dev = device_state(fd)
        if replay:
            verify(args, info, dev)
        if not args.touch_only:
            stack.enter_context(trace(out, seconds))
        start = now()
        check(not select.select([fd], [], [], 0)[0], "input changed during setup")
        meta = dict(format=1, initial=dev, board=info, start=start, page=args.page, seconds=seconds,
                    mode="replay" if replay else "record", trace=not args.touch_only)
        if args.perf:
            perf("command", {"binding":"panel.performance_capture", "action":"button.press"})
            meta["ack"] = now()
        until = meta.get("ack", start) + seconds*1000000 + (250000 if args.perf else 0)
        print(f"READY {seconds}s  revision={info['revision']}  page={args.page}", flush=True)
        if replay:
            meta["source"] = args.origin["sha256"]
            meta["speed"] = args.speed
            meta["loops"] = args.loops
            raw, writes = run_plan(fd, replay, start, until)
        else:
            raw = read_stream(fd, until)
        meta.update(end=now(), sha256=digest(raw), end_brightness=brightness())
        (out/"touch.bin").write_bytes(raw)
        if replay:
            table(out/"timing.csv", writes, "loop source_us target_us write_us done_us error_us")
        save(out/"meta.json", meta)
    observed = list(frames(raw, dev))
    if replay:
        check_path(replay, observed, out)
    if args.perf:
        save(out/"result.json", perf("live?mode=panel"))
    final = board()
    check(all(final[k] == info[k] for k in ("pid", "layout", "gestures", "gateway")),
          "scene changed during recording")
    print("SAVED", out, flush=True)


def check_path(schedule, observed, out):
    # evdev can merge identical reports. Compare contact paths and mark non-identical runs.
    def changes(series):
        previous = (False, {})
        for index, r in enumerate(series):
            state = (r["down"], r["points"])
            if state != previous:
                yield index, state
            previous = state
    expected = list(changes(r for _, _, r in schedule))
    actual = list(changes(observed))
    match = [v for _, v in expected] == [v for _, v in actual]
    save(out/"verification.json", dict(matched=match, expected=len(expected), actual=len(actual)))
    check(match, "injected contact path differs from plan, discard measurement")


def plan(meta, reports, args):
    check(0.25 <= args.speed <= 4 and 1 <= args.loops <= 100, "invalid speed/loops")
    lo, hi = meta["start"], meta["end"]
    if args.clip:
        clip = json.loads(args.clip.read_text())
        check(clip["sha256"] == meta["sha256"] and clip["start"] == lo, "wrong recording")
        lo, hi = clip["from_us"], clip["to_us"]
    elif args.range:
        lo, hi = (lo+round(x*1e6) for x in args.range)
    check(meta["start"] <= lo < hi <= meta["end"], "invalid interval")
    spans = window(reports, lo, hi)
    check(spans, "no complete contacts in interval")
    a, b = spans[0][0], spans[-1][1]
    lo, hi = min(lo, reports[a]["t"]), max(hi, reports[b]["t"])
    check(args.loops == 1 or hi-lo > reports[b]["t"]-reports[a]["t"],
          "loop needs a quiet interval at the boundary")
    # Absolute offsets avoid cumulative sleep drift, including gaps between touches.
    result = []
    for i in range(args.loops):
        for r in reports[a:b+1]:
            offset = round((i*(hi-lo)+r["t"]-lo)/args.speed)
            result.append((offset, i+1, r))
        check(len(result) <= 200000 and result[-1][0] <= 600000000, "plan too long")
    return result


def verify(args, info, dev):
    old = args.origin
    for k in ("revision", "layout", "gestures"):
        check(info[k] == old["board"][k], f"{k} changed")
    for k in ("name", "limits"):
        check(dev[k] == old["initial"][k], f"touch {k} changed")
    check(any(info["brightness"]) and any(old["board"]["brightness"]), "require lit screen")
    check(args.page and args.page.strip(), "confirm start page")
    if not (args.clip or args.range):
        check(args.page == old["page"], "wrong start page")
    check(args.region, "require --region in raw coordinates")
    x1, y1, x2, y2 = args.region
    for _, _, r in args.plan:
        encode(r)
        if r["down"]:
            check(r["points"], "BTN_TOUCH without MT positions")
        for x, y in r["points"].values():
            check(x1 <= x <= x2 and y1 <= y <= y2, "contact outside approved area")
        for kind, code, v in r["events"]:
            if kind == 3 and code in (0, 1, X, Y):
                check(x1 <= v <= x2 if code in (0, X) else y1 <= v <= y2, "axis outside area")


def pack(events, t=0):
    return b"".join(EVENT.pack(t//1000000, t%1000000, *e) for e in events)


def encode(r):
    # evdev elides unchanged axes. Seed both MT axes for every new contact.
    slot = r["slot"]
    ev = [(3, SLOT, slot)]
    for kind, code, val in r["events"]:
        if kind == 4:
            continue
        ev.append((kind, code, val))
        if kind == 3 and code == SLOT:
            slot = val
        if kind == 3 and code == TRACK and val >= 0:
            check(slot in r["points"], "contact began and ended within one report")
            x, y = r["points"][slot]
            ev.extend([(3, X, x), (3, Y, y)])
    check(len(ev) < 128, "oversized report")
    return pack(ev)


def run_plan(fd, schedule, origin, until, before_write=None):
    writes, buf = [], bytearray()
    live = set()
    def drain():
        while select.select([fd], [], [], 0)[0]:
            data = os.read(fd, EVENT.size*1024)
            check(data and len(buf)+len(data) <= MAX_BYTES, "replay input lost")
            buf.extend(data)
    try:
        for offset, loop, r in schedule:
            blob = encode(r)
            due = origin + offset
            remaining = due-now()
            if remaining > 0:
                time.sleep(remaining/1e6)
            if before_write:
                before_write(r)
            check(not select.select([fd], [], [], 0)[0], "unexpected external touch during replay")
            if not live and r["points"]:
                check(any(brightness()), "screen has gone dark")
                check(not int.from_bytes(ioctl_read(fd, 0x18, 96), "little") >> TOUCH & 1,
                      "screen busy")
            t = now()
            check(t < until and t-due < 50000, "injection deadline exceeded")
            live.update(r["points"])
            check(os.write(fd, blob) == len(blob), "short injection")
            done = now()
            live = set(r["points"])
            writes.append(dict(loop=loop, source_us=r["t"], target_us=due,
                               write_us=t, done_us=done, error_us=t-due))
            drain()
        buf.extend(read_stream(fd, until))
        check(len(buf) <= MAX_BYTES, "replay stream exceeded limit")
        return buf, writes
    finally:
        if live:
            release = [e for s in sorted(live) for e in [(3, SLOT, s), (3, TRACK, -1)]]
            os.write(fd, pack(release + [(1, k, 0) for k in sorted(KEYS)] + [SYNC]))


def flag(s):
    check(s in ("true", "false"), "invalid CSV boolean")
    return s == "true"


def correlate(rows, ticks, delivered):
    # On this KMS device the kernel trace is ns and the page-flip event is truncated to us.
    matches = [ticks[seq]-int(row["elapsed_us"]) for row in rows
               if (seq := int(row["vblank_seq"])) in delivered and seq in ticks]
    check(len(matches) >= 2 and max(matches)-min(matches) <= 2, "unmatched or inconsistent DRM timebase")
    epoch = sorted(matches)[len(matches)//2]
    frames_out = []
    prev = None
    for row in rows:
        seq, value = int(row["vblank_seq"]), int(row["elapsed_us"])
        t, active, gap = epoch+value, flag(row["active_interval"]), flag(row["gap_before"])
        missed, interval = int(row["missed_vblank"]), int(row["interval_us"])
        check(seq in delivered and seq in ticks and abs(ticks[seq]-t) <= 2,
              "CSV not fully covered by DRM capture")
        expected = bool(prev and prev["demand"] and not gap)
        check(active == expected, "invalid demand flag")
        delta = (seq-prev["seq"]) & 0xffffffff if prev else 0
        if expected and delta > 1:
            check(delta <= 100000 and not any((prev["seq"]+k) & 0xffffffff in delivered
                  for k in range(1, delta)), "missing rows in performance CSV")
        check(interval == (t-prev["t"] if prev and not gap else 0)
              and (not prev or t > prev["t"]) and missed == (delta-1 if expected else 0),
              "inconsistent interval or vblank counter")
        prev = dict(t=t, seq=seq, render_us=int(row["render_us"]), interval_us=interval,
                    demand=flag(row["continuous_next"]), active=active, gap=gap,
                    missed=missed, candidate=0)
        frames_out.append(prev)
    return frames_out, epoch


def raw_flips(ticks, delivered):
    # Without LVGL demand, retain sequence jumps only as candidates. Never count idle as a miss.
    out = []
    for seq, t in sorted(delivered.items(), key=lambda pair: pair[1]):
        if seq not in ticks:
            continue
        stamp = ticks[seq]
        check(abs(t-stamp) < 1000000, "check monotonic DRM timestamps")
        prev = out[-1] if out else None
        delta = (seq-prev["seq"]) & 0xffffffff if prev else 0
        check(not prev or (stamp > prev["t"] and 0 < delta < 100000), "invalid DRM order")
        out.append(dict(t=stamp, seq=seq, interval_us=stamp-prev["t"] if prev else 0,
                        render_us=None, demand=None, active=None, gap=None, missed=None,
                        candidate=max(0, delta-1)))
    return out


def incidents(meta, reports, flips, ticks, before, after):
    groups, _ = gestures(reports)
    starts = [reports[a]["t"] for a, b in groups]
    ends = [reports[b]["t"] for a, b in groups]
    for i, f in enumerate(flips):
        if not (f["missed"] or f["candidate"]):
            continue
        p = flips[i-1]
        # Anchor on the first unpresented refresh, not the delayed next frame.
        seq = (p["seq"]+1) & 0xffffffff
        t = ticks.get(seq)
        estimate = t is None or not p["t"] < t < f["t"]
        if estimate:
            t = p["t"] + round(f["interval_us"]/((f["missed"] or f["candidate"])+1))
        lo = max(meta["start"], p["t"]-before)
        hi = min(meta["end"], f["t"]+after)
        if hi <= lo:
            continue
        left, right = bisect.bisect_left(ends, lo), bisect.bisect_right(starts, hi)
        if left < right:
            lo, hi = min(lo, starts[left]), max(hi, ends[right-1])
        prior = bisect.bisect_right(ends, t)
        down = bisect.bisect_right(starts, t)
        yield dict(kind="miss" if f["missed"] else "candidate", seq=seq, us=t,
                   estimated=estimate, skipped=f["missed"] or f["candidate"],
                   next_seq=f["seq"], interval_us=f["interval_us"], render_us=f["render_us"],
                   since_up_us=t-ends[prior-1] if prior else None,
                   since_down_us=t-starts[down-1] if down else None,
                   contact=down if down > prior else None, from_us=lo, to_us=hi,
                   first=left+1 if right > left else None, count=max(0, right-left))


def describe(reports):
    groups, _ = gestures(reports)
    last = None
    for i, (a, b) in enumerate(groups, 1):
        down, up = reports[a]["t"], reports[b]["t"]
        pts = [xy for r in reports[a:b+1] for xy in r["points"].values()]
        yield dict(id=i, down_us=down, up_us=up, duration_us=up-down,
                   pause_us=down-last if last else None, reports=b-a+1,
                   fingers=max(len(r["points"]) for r in reports[a:b+1]),
                   start_xy=pts[0] if pts else None, end_xy=pts[-1] if pts else None)
        last = up


def analyze(args):
    meta, reports = load(args.src)
    ticks, delivered = read_trace(args.src) if meta["trace"] else ({}, {})
    check(args.before >= 0 and args.after >= 0, "negative margin")
    summary = dict(contacts=len(gestures(reports)[0]), incomplete=gestures(reports)[1] is not None,
                   reports=len(reports), dropped=None, missed=None)
    if args.csv:
        with args.csv.open(encoding="utf-8-sig", newline="") as f:
            rows = list(csv.DictReader(f))
        flips, epoch = correlate(rows, ticks, delivered)
        check(meta["start"] <= epoch <= meta["end"], "wrong session")
        active = [f for f in flips if f["active"]]
        duration = sum(f["interval_us"] for f in active)
        summary.update(session=epoch, frames=len(flips), dropped=int(rows[-1]["dropped_total"]),
                       missed=sum(f["missed"] for f in active), active_intervals=len(active),
                       active_fps=round(len(active)*1e6/duration, 3) if duration else None)
    else:
        flips = raw_flips(ticks, delivered)
        summary.update(deliveries=len(flips), sequence_jumps=sum(bool(f["candidate"]) for f in flips))
    if (args.src/"result.json").exists():
        status = json.loads((args.src/"result.json").read_text())
        m = status["attributes"]
        summary.update(panel_state=status["state"], panel_missed=m.get("missed_vblank"),
                       panel_dropped=m.get("dropped"), panel_frames=m.get("frames"))
        if args.csv:
            check(status["state"] == "completed" and summary["panel_frames"] == len(flips)
                  and summary["panel_missed"] == summary["missed"], "inconsistent capture result")
    if (args.src/"timing.csv").exists():
        verified = json.loads((args.src/"verification.json").read_text())
        check(verified["matched"], "replay path did not match")
        with (args.src/"timing.csv").open(newline="") as trace_file:
            errors = sorted(abs(int(row["error_us"])) for row in csv.DictReader(trace_file))
        summary.update(injections=len(errors), error_p95_us=errors[(len(errors)*95-1)//100],
                       error_max_us=errors[-1])
    out = args.out
    out.mkdir(mode=0o700)
    table(out/"contacts.csv", describe(reports),
          "id down_us up_us duration_us pause_us reports fingers start_xy end_xy")
    table(out/"reports.csv", (dict(us=r["t"], pressed=r["down"], points=json.dumps(r["points"]))
                              for r in reports), "us pressed points")
    times = [r["t"] for r in reports]
    for f in flips:
        j = bisect.bisect_right(times, f["t"])
        f["last_report"] = j or None
        f["since_touch_us"] = f["t"]-times[j-1] if j else None
    table(out/"frames.csv", flips,
          "t seq render_us interval_us demand active gap missed candidate last_report since_touch_us")
    events = list(incidents(meta, reports, flips, ticks, round(args.before*1e6), round(args.after*1e6)))
    for e in events:
        e["clip"] = ""
        if e["count"]:
            e["clip"] = f"{e['kind']}-{e['seq']}.json"
            save(out/e["clip"], dict(e, start=meta["start"], sha256=meta["sha256"]))
    table(out/"incidents.csv", events, "kind seq us estimated skipped next_seq interval_us render_us "
          "since_up_us since_down_us contact from_us to_us first count clip")
    summary["clips"] = sum(bool(e["clip"]) for e in events)
    save(out/"summary.json", summary)
    print(json.dumps(summary, indent=2))


def main():
    os.umask(0o077)
    p = argparse.ArgumentParser(description=__doc__)
    cmd = p.add_subparsers(dest="action", required=True)
    for action in ("record", "replay", "analyze"):
        q = cmd.add_parser(action)
        if action != "record":
            q.add_argument("src", type=Path)
        q.add_argument("--out", type=Path, required=action != "replay")
        if action == "analyze":
            q.add_argument("--csv", type=Path, help="LVGL performance export from the same run")
            q.add_argument("--before", type=float, default=1.5)
            q.add_argument("--after", type=float, default=0.5)
            continue
        q.add_argument("--page", required=action == "record", help="operator-confirmed start page")
        mode = q.add_mutually_exclusive_group()
        mode.add_argument("--seconds", type=int, default=60)
        mode.add_argument("--perf", action="store_true", help="start LVGL capture at configured duration")
        q.add_argument("--touch-only", action="store_true", help="skip kernel DRM trace")
        if action == "replay":
            q.add_argument("--inject", action="store_true", help="write events to the active panel")
            q.add_argument("--region", nargs=4, type=int, metavar=("X1","Y1","X2","Y2"))
            q.add_argument("--loops", type=int, default=1)
            q.add_argument("--speed", type=float, default=1)
            selection = q.add_mutually_exclusive_group()
            selection.add_argument("--range", nargs=2, type=float, metavar=("START_S","END_S"))
            selection.add_argument("--clip", type=Path)
    a = p.parse_args()
    if a.action == "analyze":
        return analyze(a)
    if hasattr(signal, "SIGHUP"):
        def stop(*_):
            raise KeyboardInterrupt
        for sig in (signal.SIGHUP, signal.SIGTERM):
            signal.signal(sig, stop)
    check(not (a.perf and a.touch_only), "use DRM trace with performance capture")
    if a.action == "record":
        check(a.page.strip(), "start page is required")
        capture(a)
    else:
        a.origin, reports = load(a.src)
        check(not a.inject or a.origin.get("mode") != "synthetic", "synthetic example is offline only")
        a.plan = plan(a.origin, reports, a)
        pts = [xy for _, _, r in a.plan for xy in r["points"].values()]
        check(pts, "empty MT stream")
        xs, ys = zip(*pts)
        print("page", a.origin["page"], "raw bounds", min(xs), min(ys), max(xs), max(ys),
              "reports", len(a.plan), "last_us", a.plan[-1][0])
        if a.inject:
            check(a.out and a.page and a.region, "injection requires --out, --page and --region")
            capture(a, a.plan)
        else:
            print("DRY RUN — no device access")


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError, subprocess.SubprocessError) as error:
        sys.exit(f"touchtrace: {error}")

