#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

count=${RENDER_PERF_COUNT:-5}
tol=${RENDER_PERF_TOLERANCE:-0.10}
baseline=${RENDER_PERF_BASELINE:-scripts/render-baseline.txt}

if [ ! -f "$baseline" ]; then
  echo "missing render baseline: $baseline" >&2
  exit 2
fi

log=$(mktemp)
trap 'rm -f "$log"' EXIT
go test ./render/ -run=^$ -bench 'BenchmarkRender(Vector|TilesVector|Text|TextSharedCache|Image|ImageSharedCache|Transparency)$' -benchmem -count="$count" | tee "$log"

python3 - "$log" "$baseline" "$tol" <<'PY'
import re, sys, statistics
from pathlib import Path

log, basefile, tol = Path(sys.argv[1]), Path(sys.argv[2]), float(sys.argv[3])
samples, bytes_samples = {}, {}
pat = re.compile(r'^(Benchmark\S+?)-\d+\s+\d+\s+(\d+) ns/op\s+(\d+) B/op')
for line in log.read_text().splitlines():
    m = pat.match(line.strip())
    if not m:
        continue
    name, ns, b = m.group(1), int(m.group(2)), int(m.group(3))
    samples.setdefault(name, []).append(ns)
    bytes_samples.setdefault(name, []).append(b)

base = {}
for line in basefile.read_text().splitlines():
    line = line.strip()
    if not line or line.startswith('#'):
        continue
    parts = line.split()
    if len(parts) >= 3:
        base[parts[0]] = (int(parts[1]), int(parts[2]))

failed = False
print(f"{'benchmark':38} {'ns/op':>12} {'limit':>12} {'B/op':>10} {'limit':>10} status")
for name in sorted(samples):
    if name not in base:
        continue
    ns = statistics.median(samples[name])
    by = statistics.median(bytes_samples[name])
    lim_ns = int(base[name][0] * (1 + tol))
    lim_by = int(base[name][1] * (1 + tol))
    ok = ns <= lim_ns and by <= lim_by
    status = 'ok' if ok else 'FAIL'
    if not ok:
        failed = True
    print(f"{name:38} {int(ns):12d} {lim_ns:12d} {int(by):10d} {lim_by:10d} {status}")

print("render perf gate:", "FAIL" if failed else "ok")
if failed:
    sys.exit(1)
PY
