#!/usr/bin/env bash
# E2E-2b (docs/07 §5): chạy tputd -sim và dùng tputctl chạy một bài mẫu mỗi mode RFC (schema/examples/config.*.json),
# lấy result.json qua API rồi kiểm theo JSON Schema. Không cần board, không cần root.
#
#   tools/e2e/sim_e2e.sh [thư mục ra]
#
# Mô hình DUT: 64 % line rate, đệm 500 khung, trễ 3 µs; bài reset được mô phỏng tự reset DUT 500 ms và tự xác nhận.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
OUT="${1:-$(mktemp -d)}"
mkdir -p "$OUT/bin"
(cd "$ROOT/sw" && go build -o "$OUT/bin/tputd" ./cmd/tputd && go build -o "$OUT/bin/tputctl" ./cmd/tputctl)

SOCK="$OUT/tputd.sock"
"$OUT/bin/tputd" -sim -data "$OUT/data" -config "$OUT/tputd.json" -plain -listen 127.0.0.1:0 -socket "$SOCK" \
  -sim-capacity-pct 64 -sim-buffer-frames 500 -sim-latency-ns 3000 -sim-reset 500ms -sim-auto-ack \
  >"$OUT/tputd.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null || true' EXIT
for _ in $(seq 100); do [ -S "$SOCK" ] && break; sleep 0.1; done
CTL=("$OUT/bin/tputctl" --socket "$SOCK")

"${CTL[@]}" status
"${CTL[@]}" selftest --output json >"$OUT/selftest.json"
grep -q '"pass": true' "$OUT/selftest.json" || { echo "selftest FAIL"; exit 1; }

files=()
for cfg in "$ROOT"/schema/examples/config.*.json; do
  name="$(basename "$cfg" .json)"; name="${name#config.}"
  start=$(date +%s.%N)
  rc=0
  "${CTL[@]}" test run "$cfg" --follow >"$OUT/run.$name.log" 2>&1 || rc=$?
  id="$(grep -o '"id":"[^"]*"' "$OUT/run.$name.log" | tail -1 | cut -d'"' -f4)"
  if [ "$rc" -ne 0 ] || [ -z "$id" ]; then
    echo "$name: tputctl exit $rc, id '$id'"; tail -5 "$OUT/run.$name.log"; exit 1
  fi
  "${CTL[@]}" test get "$id" --json "$OUT/result.$name.json" >/dev/null
  printf '%-18s tputctl exit %d  %5.2f s  %s\n' "$name" "$rc" "$(echo "$(date +%s.%N) - $start" | bc)" "$id"
  files+=("$OUT/result.$name.json")
done
"${CTL[@]}" test list
cd "$ROOT" && python3 -m tools.e2e.check_results --require-completed "${files[@]}"
echo "Kết quả trong $OUT"
