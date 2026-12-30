"""Run the offline encoder benchmark in an isolated temp directory on ROCK 3C."""
import json
import os
from pathlib import Path
import resource
import time

os.environ["OMP_NUM_THREADS"] = "1"
os.environ["OPENBLAS_NUM_THREADS"] = "1"
import numpy as np
from rknnlite.api import RKNNLite
from local import ChineseInput


def interrupts():
    for line in Path("/proc/interrupts").read_text().splitlines():
        if "fde40000.npu" in line:
            return sum(int(x) for x in line.split()[1:] if x.isdecimal())
    raise RuntimeError("NPU IRQ not found")


def main():
    texts = json.loads(Path("sentences.json").read_text())
    reference = np.load("ids.npy", allow_pickle=False)
    npu = RKNNLite()
    timings, outputs, prep = [], [], []
    start_irq = interrupts()
    try:
        start = time.perf_counter_ns()
        tokenizer = ChineseInput()
        if npu.load_rknn("encoder.rknn") or npu.init_runtime():
            raise RuntimeError("RKNN init failed")
        init_ms = (time.perf_counter_ns()-start)/1e6
        start_cpu = time.process_time()
        for j in [-1, *range(len(texts))]:
            i = max(j, 0)
            start = time.perf_counter_ns()
            ids, x, mask = tokenizer.encode(texts[i])
            if not np.array_equal(ids, reference[i]):
                raise ValueError("mismatched tokens at index %d" % i)
            prep.append((time.perf_counter_ns()-start)/1e6)
            y, = npu.inference(inputs=[x, mask], data_format=["nchw", "nhwc"])
            timings.append((time.perf_counter_ns()-start)/1e6)
            assert y.size == 512 and np.isfinite(y).all()
            if j >= 0:
                outputs.append(y.reshape(-1).copy())
            time.sleep(.02)
        cpu_ms = (time.process_time()-start_cpu)*1000/len(timings)
    finally:
        npu.release()
    stats = dict(init_ms=init_ms, calls=len(timings), cold_ms=timings[0],
                 prep_p50_ms=float(np.median(prep[1:])),
                 p50_ms=float(np.median(timings[1:])), p95_ms=float(np.percentile(timings[1:], 95)),
                 max_ms=max(timings[1:]), process_cpu_ms_per_call=cpu_ms, irq_delta=interrupts()-start_irq,
                 peak_rss_kib=resource.getrusage(resource.RUSAGE_SELF).ru_maxrss)
    print(json.dumps(stats))
    np.save("actual.npy", np.stack(outputs))
    Path("runtime.json").write_text(json.dumps(stats))


if __name__ == "__main__":
    main()
