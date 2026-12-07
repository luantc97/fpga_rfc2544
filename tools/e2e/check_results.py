"""Kiểm các result.json lấy từ tputd -sim theo schema/result.schema.json (E2E-2b, docs/07 §5).

    python3 -m tools.e2e.check_results [--require-completed] r1.json r2.json ...

In mỗi file: mode, trạng thái, số lỗi schema. Thoát 1 nếu có file sai schema, hoặc (với --require-completed) trạng
thái khác completed.
"""

import json
import sys

from tools.ref.validate import validator


def main(args):
    need = "--require-completed" in args
    paths = [a for a in args if a != "--require-completed"]
    v = validator("result")
    bad = 0
    for p in paths:
        r = json.load(open(p))
        errs = ["/".join(str(x) for x in e.absolute_path) + ": " + e.message[:120] for e in v.iter_errors(r)]
        st = r.get("test", {}).get("status")
        mode = r.get("test", {}).get("config", {}).get("mode")
        ok = not errs and (st == "completed" or not need)
        bad += not ok
        print(f"{'OK ' if ok else 'SAI'} {mode:<14} {st:<10} lỗi schema {len(errs)}  {p}")
        for e in errs[:5]:
            print("    ", e)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
