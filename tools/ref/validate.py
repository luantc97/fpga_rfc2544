"""Kiểm cấu hình bài đo theo schema/test_config.schema.json (jsonschema) cộng các ràng buộc chéo mà schema không
diễn tả được (docs/05 §1.1). Bộ kiểm Go (result.ParseConfig) phải cho cùng kết luận hợp lệ/không hợp lệ
(sw/internal/result/corpus_test.go).

    python3 -m tools.ref.validate config.json
"""

import json
import math
import pathlib
import sys

import jsonschema
from referencing import Registry, Resource

ROOT = pathlib.Path(__file__).resolve().parents[2]
SCHEMA_DIR = ROOT / "schema"


def load_schemas():
    reg = Registry()
    out = {}
    for name in ["test_config", "saved_config", "result"]:
        s = json.loads((SCHEMA_DIR / f"{name}.schema.json").read_text())
        out[name] = s
        reg = reg.with_resource(s["$id"], Resource.from_contents(s))
    return out, reg


SCHEMAS, REGISTRY = load_schemas()


def validator(name):
    return jsonschema.Draft202012Validator(SCHEMAS[name], registry=REGISTRY, format_checker=jsonschema.FormatChecker())


def milli(x):
    return int(math.floor(x * 1000 + 0.5))


def cross_errors(cfg):
    """Ràng buộc chéo ngoài schema; chỉ gọi khi cấu hình đã hợp lệ schema."""
    errs = []
    rfc = cfg.get("profile") == "rfc2544"
    rate = cfg.get("rate", {})
    start = rate.get("start", 10 if rfc or "rate" not in cfg else None)
    mx = rate.get("max", 100)
    step = rate.get("step", 10)
    if start is not None and milli(start) > milli(mx):
        errs.append("rate.start")
    if "step" in rate and milli(rate["step"]) <= 0:
        errs.append("rate.step")
    fine = rate.get("step_fine")
    if fine is not None:
        if milli(fine) <= 0:
            errs.append("rate.step_fine")
        elif milli(fine) >= milli(step):
            errs.append("rate.step_fine")
    for block, key in [("throughput", "resolution_pct"), ("burst", "resolution_pct")]:
        v = cfg.get(block, {}).get(key)
        if v is not None and milli(v) <= 0:
            errs.append(f"{block}.{key}")
    return errs


def validate(cfg):
    """Trả danh sách đường dẫn lỗi (rỗng = hợp lệ)."""
    errs = [".".join(str(p) for p in e.absolute_path) or "" for e in validator("test_config").iter_errors(cfg)]
    if errs:
        return errs
    return cross_errors(cfg)


def main(argv):
    cfg = json.loads(pathlib.Path(argv[1]).read_text())
    errs = validate(cfg)
    print("hợp lệ" if not errs else "không hợp lệ: " + ", ".join(errs))
    return 1 if errs else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
