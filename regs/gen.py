#!/usr/bin/env python3
"""Bộ sinh từ regs/tp_regs.yaml (nguồn duy nhất của hợp đồng C2, ADR-008).

Sinh:
  hw/rtl/core/tp_regs_pkg.sv        package SystemVerilog
  hw/rtl/core/tp_regs_rw_pkg.sv     kiểu + hàm reset/ghi/đọc các thanh ghi RW (dùng trong tp_regs, A4)
  sw/internal/regs/regs_gen.go      hằng Go
  regs/generated/tp_regs.h          header C
  regs/generated/REGISTER_MAP.md    bản người đọc (sinh tự động)

Cách dùng:
  python3 regs/gen.py            ghi lại mọi file sinh ra
  python3 regs/gen.py --check    kiểm (1) YAML hợp lệ, (2) YAML khớp docs/04_REGISTER_MAP.md,
                                 (3) file sinh ra trùng với nội dung sinh lại; lỗi → mã thoát 1
"""

from __future__ import annotations

import argparse
import ast
import re
import sys
from dataclasses import dataclass, field
from pathlib import Path

import yaml  # PyYAML (ADR-014)

ROOT = Path(__file__).resolve().parent.parent
YAML_PATH = ROOT / "regs" / "tp_regs.yaml"
DOC_PATH = ROOT / "docs" / "04_REGISTER_MAP.md"

OUT_SV = Path("hw/rtl/core/tp_regs_pkg.sv")
OUT_SV_RW = Path("hw/rtl/core/tp_regs_rw_pkg.sv")
OUT_GO = Path("sw/internal/regs/regs_gen.go")
OUT_C = Path("regs/generated/tp_regs.h")
OUT_MD = Path("regs/generated/REGISTER_MAP.md")

ACCESS = {"RO", "RW", "WO", "W1C", "RO+W1C"}
HEADER = "Generated from regs/tp_regs.yaml by regs/gen.py -- DO NOT EDIT"


# ---------------------------------------------------------------------------
# Mô hình dữ liệu
# ---------------------------------------------------------------------------

@dataclass
class Field:
    name: str
    lsb: int
    width: int
    access: str
    reset: int | None
    reset_expr: str | None
    desc: str

    @property
    def msb(self) -> int:
        return self.lsb + self.width - 1

    @property
    def bits_str(self) -> str:
        return f"[{self.lsb}]" if self.width == 1 else f"[{self.msb}:{self.lsb}]"


@dataclass
class Reg:
    name: str
    doc: str
    offset: int
    width: int
    count: int
    stride: int
    access: str
    reset: int | None
    reset_expr: str | None
    desc: str
    counter: bool
    fields: list = field(default_factory=list)
    scope: str = "global"

    def addresses(self) -> list[int]:
        """Mọi offset 32 bit mà thanh ghi chiếm."""
        out = []
        for i in range(self.count):
            base = self.offset + i * self.stride
            out.extend(base + 4 * w for w in range(self.width // 32))
        return out

    def words(self) -> list[tuple[str, int]]:
        """(tên word, offset): X, X_LO/X_HI, X_0…, X_LO_0/X_HI_0 …"""
        out = []
        for i in range(self.count):
            base = self.offset + i * self.stride
            suffix = f"_{i}" if self.count > 1 else ""
            if self.width == 64:
                out.append((f"{self.name}_LO{suffix}", base))
                out.append((f"{self.name}_HI{suffix}", base + 4))
            else:
                out.append((f"{self.name}{suffix}", base))
        return out


@dataclass
class RegMap:
    contract: str
    version: str
    block_name: str
    block_size: int
    base_default: int
    params: list
    constants: dict
    global_regs: list
    port_instances: dict
    port_size: int
    port_regs: list

    def all_regs(self):
        return self.global_regs + self.port_regs


class SpecError(Exception):
    pass


def _parse_bits(bits) -> tuple[int, int]:
    if isinstance(bits, int):
        return bits, 1
    m = re.fullmatch(r"\s*(\d+)\s*:\s*(\d+)\s*", str(bits))
    if not m:
        raise SpecError(f"bits không hợp lệ: {bits!r}")
    hi, lo = int(m.group(1)), int(m.group(2))
    if hi < lo:
        raise SpecError(f"bits hi < lo: {bits!r}")
    return lo, hi - lo + 1


def _reg(d: dict, scope: str) -> Reg:
    for k in ("name", "doc", "offset", "access"):
        if k not in d:
            raise SpecError(f"thanh ghi thiếu '{k}': {d}")
    known = {"name", "doc", "offset", "width", "count", "stride", "access", "reset", "reset_expr", "desc", "counter", "fields"}
    extra = set(d) - known
    if extra:
        raise SpecError(f"{d['name']}: khóa lạ {sorted(extra)}")
    r = Reg(
        name=d["name"],
        doc=str(d["doc"]),
        offset=int(d["offset"]),
        width=int(d.get("width", 32)),
        count=int(d.get("count", 1)),
        stride=int(d.get("stride", 0)),
        access=d["access"],
        reset=d.get("reset"),
        reset_expr=d.get("reset_expr"),
        desc=d.get("desc", ""),
        counter=bool(d.get("counter", False)),
        scope=scope,
    )
    for fd in d.get("fields", []) or []:
        lsb, width = _parse_bits(fd["bits"])
        r.fields.append(
            Field(
                name=fd["name"],
                lsb=lsb,
                width=width,
                access=fd.get("access", r.access),
                reset=fd.get("reset"),
                reset_expr=fd.get("reset_expr"),
                desc=fd.get("desc", ""),
            )
        )
    return r


def load(path: Path = YAML_PATH) -> RegMap:
    with open(path, encoding="utf-8") as f:
        y = yaml.safe_load(f)
    return RegMap(
        contract=y["contract"],
        version=str(y["version"]),
        block_name=y["block"]["name"],
        block_size=int(y["block"]["size"]),
        base_default=int(y["block"]["base_default"]),
        params=y.get("params", []),
        constants=dict(y.get("constants", {})),
        global_regs=[_reg(d, "global") for d in y["global"]],
        port_instances={k: int(v) for k, v in y["port"]["instances"].items()},
        port_size=int(y["port"]["size"]),
        port_regs=[_reg(d, "port") for d in y["port"]["registers"]],
    )


# ---------------------------------------------------------------------------
# Kiểm tra nội tại
# ---------------------------------------------------------------------------

def eval_expr(expr: str, params: dict) -> int:
    """Tính reset_expr với tham số build. Chỉ cho phép số, tên tham số, + - * // %, so sánh, if-else."""
    tree = ast.parse(expr, mode="eval")
    allowed = (
        ast.Expression, ast.BinOp, ast.Add, ast.Sub, ast.Mult, ast.FloorDiv, ast.Mod, ast.Constant, ast.Name,
        ast.Load, ast.IfExp, ast.Compare, ast.Eq, ast.NotEq, ast.Lt, ast.Gt, ast.LtE, ast.GtE,
    )
    for node in ast.walk(tree):
        if not isinstance(node, allowed):
            raise SpecError(f"biểu thức không cho phép: {expr!r}")
        if isinstance(node, ast.Name) and node.id not in params:
            raise SpecError(f"tham số lạ trong {expr!r}: {node.id}")
    return int(eval(compile(tree, "<reset_expr>", "eval"), {"__builtins__": {}}, dict(params)))  # noqa: S307


def reset_value(reg: Reg, params: dict) -> int:
    """Giá trị reset của word 32 bit thấp (hoặc cả 64 bit) với tham số build cho trước."""
    if reg.reset is not None:
        return int(reg.reset)
    if reg.reset_expr is not None:
        return eval_expr(reg.reset_expr, params)
    v = 0
    for f in reg.fields:
        if f.reset is not None:
            fv = int(f.reset)
        elif f.reset_expr is not None:
            fv = eval_expr(f.reset_expr, params)
        else:
            fv = 0
        v |= (fv & ((1 << f.width) - 1)) << f.lsb
    return v


def validate(m: RegMap) -> list[str]:
    errs = []
    pnames = {p["name"] for p in m.params}
    sample = {p: 1 for p in pnames}
    sample.update({"TB_FREQ_HZ": 156_250_000, "DW": 8, "VARIANT": 1})

    def check_scope(regs, size, label):
        names, used = set(), {}
        for r in regs:
            where = f"{label}.{r.name}"
            if r.name in names:
                errs.append(f"{where}: trùng tên")
            names.add(r.name)
            if not re.fullmatch(r"[A-Z][A-Z0-9_]*", r.name):
                errs.append(f"{where}: tên phải chữ hoa/số/_")
            if r.access not in ACCESS:
                errs.append(f"{where}: access lạ {r.access}")
            if r.width not in (32, 64):
                errs.append(f"{where}: width phải 32 hoặc 64")
            if r.offset % 4:
                errs.append(f"{where}: offset không căn 4")
            if r.width == 64 and r.offset % 4:
                errs.append(f"{where}: offset 64 bit không căn")
            if r.count > 1 and r.stride < r.width // 8:
                errs.append(f"{where}: stride nhỏ hơn độ rộng")
            if r.reset is not None and r.reset_expr is not None:
                errs.append(f"{where}: có cả reset và reset_expr")
            if r.reset is not None and not 0 <= int(r.reset) < (1 << r.width):
                errs.append(f"{where}: reset vượt độ rộng")
            for a in r.addresses():
                if a >= size:
                    errs.append(f"{where}: offset 0x{a:X} vượt khối 0x{size:X}")
                if a in used:
                    errs.append(f"{where}: chồng lên {used[a]} tại 0x{a:X}")
                used[a] = r.name
            fnames, bits = set(), 0
            for f in r.fields:
                if f.name in fnames:
                    errs.append(f"{where}.{f.name}: trùng tên trường")
                fnames.add(f.name)
                if f.msb >= r.width:
                    errs.append(f"{where}.{f.name}: bit vượt độ rộng")
                mask = ((1 << f.width) - 1) << f.lsb
                if bits & mask:
                    errs.append(f"{where}.{f.name}: chồng bit")
                bits |= mask
                if f.access not in ACCESS:
                    errs.append(f"{where}.{f.name}: access lạ")
                if f.reset is not None and not 0 <= int(f.reset) < (1 << f.width):
                    errs.append(f"{where}.{f.name}: reset vượt độ rộng trường")
                if f.reset_expr is not None:
                    try:
                        eval_expr(f.reset_expr, sample)
                    except SpecError as e:
                        errs.append(f"{where}.{f.name}: {e}")
            if r.reset_expr is not None:
                try:
                    eval_expr(r.reset_expr, sample)
                except SpecError as e:
                    errs.append(f"{where}: {e}")
            if r.fields and r.reset is not None:
                errs.append(f"{where}: có trường thì đặt reset ở trường")

    check_scope(m.global_regs, min(m.port_instances.values()), "global")
    check_scope(m.port_regs, m.port_size, "port")
    for name, base in m.port_instances.items():
        if base % m.port_size or base + m.port_size > m.block_size:
            errs.append(f"port {name}: gốc 0x{base:X} không hợp lệ")
    return errs


# ---------------------------------------------------------------------------
# Đối chiếu với docs/04_REGISTER_MAP.md
# ---------------------------------------------------------------------------

_ROW = re.compile(r"^\|\s*(\+?0x[0-9A-Fa-f]+)\s*\|(.*)\|\s*$")
_FIELD = re.compile(r"`\[(\d+)(?::(\d+))?\]`\s*([A-Za-z][A-Za-z0-9_]*)")


def parse_doc(path: Path = DOC_PATH) -> list[dict]:
    """Đọc các hàng bảng có cột đầu là offset. Trả {scope, offset, label, access, desc}."""
    rows = []
    section = ""
    for line in path.read_text(encoding="utf-8").splitlines():
        if line.startswith("## "):
            section = line
        mrow = _ROW.match(line)
        if not mrow:
            continue
        off_s, rest = mrow.groups()
        cells = [c.strip() for c in rest.split("|")]
        # Nhãn: phần đầu của ô thứ hai, bỏ chú thích trong ngoặc (bảng 3.2 viết "rx_total (mọi khung từ MAC)").
        label = re.sub(r"\s*\(.*\)\s*$", "", cells[0]).strip("` ")
        if len(cells) > 1 and cells[1] in ACCESS:
            access, desc = cells[1], " | ".join(cells[2:])
        else:  # bảng bộ đếm không có cột kiểu → RO
            access, desc = "RO", " | ".join(cells[1:])
        scope = "port" if off_s.startswith("+") else "global"
        rows.append(
            {
                "scope": scope,
                "offset": int(off_s.lstrip("+"), 16),
                "label": label,
                "access": access,
                "desc": desc,
                "section": section,
            }
        )
    return rows


def doc_fields(desc: str) -> dict[str, tuple[int, int]]:
    """`[hi:lo]` NAME trong mô tả → {NAME_UPPER: (lsb, width)} (chỉ tên dạng định danh)."""
    out = {}
    for hi, lo, name in _FIELD.findall(desc):
        hi_i = int(hi)
        lo_i = int(lo) if lo else hi_i
        out[name.upper()] = (lo_i, hi_i - lo_i + 1)
    return out


def check_against_doc(m: RegMap, rows: list[dict]) -> list[str]:
    errs = []
    yregs = {(r.scope, r.offset): r for r in m.all_regs()}
    seen = set()
    for row in rows:
        key = (row["scope"], row["offset"])
        r = yregs.get(key)
        where = f"04 {row['scope']} 0x{row['offset']:03X} {row['label']}"
        if r is None:
            errs.append(f"{where}: có trong tài liệu nhưng không có trong YAML")
            continue
        seen.add(key)
        if r.doc != row["label"]:
            errs.append(f"{where}: nhãn YAML '{r.doc}' khác tài liệu")
        if r.access != row["access"]:
            errs.append(f"{where}: access YAML {r.access} khác tài liệu {row['access']}")
        yfields = {f.name.upper(): (f.lsb, f.width) for f in r.fields}
        for name, bits in doc_fields(row["desc"]).items():
            if name in yfields and yfields[name] != bits:
                errs.append(f"{where}: trường {name} YAML {yfields[name]} khác tài liệu {bits}")
    for key, r in yregs.items():
        if key not in seen:
            errs.append(f"YAML {r.scope}.{r.name} (0x{r.offset:03X}) không có trong tài liệu")
    return errs


# ---------------------------------------------------------------------------
# Bộ sinh
# ---------------------------------------------------------------------------

def _word_list(m: RegMap):
    for r in m.all_regs():
        for wname, off in r.words():
            yield r, wname, off


def gen_sv(m: RegMap) -> str:
    L = [f"// {HEADER}", f"// Hợp đồng {m.contract} v{m.version}", "", "package tp_regs_pkg;", ""]
    L.append(f"  localparam logic [31:0] TP_REGS_SIZE = 32'h{m.block_size:08X};")
    L.append(f"  localparam logic [31:0] TP_REGS_BASE_DEFAULT = 32'h{m.base_default:08X};")
    L.append(f"  localparam logic [15:0] PORT_SIZE = 16'h{m.port_size:04X};")
    for name, base in m.port_instances.items():
        L.append(f"  localparam logic [15:0] PORT_BASE_{name.upper()} = 16'h{base:04X};")
    L.append("")
    L.append("  // Hằng")
    for k, v in m.constants.items():
        L.append(f"  localparam int unsigned {k} = {v};")
    L.append("")
    for scope, regs in (("Toàn cục (offset từ gốc khối)", m.global_regs), ("Cổng (offset từ gốc cổng)", m.port_regs)):
        L.append(f"  // {scope}")
        for r in regs:
            pfx = "G_" if r.scope == "global" else "P_"
            L.append(f"  // {r.doc}: {r.access}, {r.width} bit" + (f", {r.count} phần tử" if r.count > 1 else ""))
            if r.count > 1:
                L.append(f"  localparam logic [15:0] {pfx}{r.name}_BASE = 16'h{r.offset:04X};")
                L.append(f"  localparam int unsigned {pfx}{r.name}_COUNT = {r.count};")
                L.append(f"  localparam int unsigned {pfx}{r.name}_STRIDE = {r.stride};")
            else:
                for wname, off in r.words():
                    L.append(f"  localparam logic [15:0] {pfx}{wname} = 16'h{off:04X};")
            if r.reset is not None:
                w = r.width
                L.append(f"  localparam logic [{w - 1}:0] {pfx}{r.name}_RST = {w}'h{int(r.reset):0{w // 4}X};")
            if r.reset_expr is not None:
                L.append(f"  // {pfx}{r.name} reset = {r.reset_expr}")
            for f in r.fields:
                L.append(f"  localparam int unsigned {pfx}{r.name}_{f.name}_LSB = {f.lsb};")
                L.append(f"  localparam int unsigned {pfx}{r.name}_{f.name}_W = {f.width};")
                if f.reset is not None:
                    L.append(f"  localparam logic [{f.width - 1}:0] {pfx}{r.name}_{f.name}_RST = {f.width}'d{int(f.reset)};")
                if f.reset_expr is not None:
                    L.append(f"  // {pfx}{r.name}_{f.name} reset = {f.reset_expr}")
        L.append("")
    L.append("endpackage")
    L.append("")
    return "\n".join(L)


def sv_expr(expr: str) -> str:
    """Dịch reset_expr (cú pháp Python con, xem eval_expr) sang biểu thức SystemVerilog (số học longint)."""
    ops = {ast.Add: "+", ast.Sub: "-", ast.Mult: "*", ast.FloorDiv: "/", ast.Mod: "%",
           ast.Eq: "==", ast.NotEq: "!=", ast.Lt: "<", ast.Gt: ">", ast.LtE: "<=", ast.GtE: ">="}

    def conv(n) -> str:
        if isinstance(n, ast.Expression):
            return conv(n.body)
        if isinstance(n, ast.Constant):
            return str(int(n.value))
        if isinstance(n, ast.Name):
            return n.id
        if isinstance(n, ast.BinOp):
            return f"({conv(n.left)} {ops[type(n.op)]} {conv(n.right)})"
        if isinstance(n, ast.Compare) and len(n.ops) == 1:
            return f"({conv(n.left)} {ops[type(n.ops[0])]} {conv(n.comparators[0])})"
        if isinstance(n, ast.IfExp):
            return f"({conv(n.test)} ? {conv(n.body)} : {conv(n.orelse)})"
        raise SpecError(f"không dịch được sang SV: {expr!r}")

    return conv(ast.parse(expr, mode="eval"))


def _rw_regs(regs):
    return [r for r in regs if r.access == "RW"]


def _rw_mask(r: Reg) -> int:
    """Bit ghi được của một word 32 bit (thanh ghi không có trường: mọi bit)."""
    if not r.fields:
        return (1 << 32) - 1 if r.width == 32 else (1 << 64) - 1
    v = 0
    for f in r.fields:
        if f.access == "RW":
            v |= ((1 << f.width) - 1) << f.lsb
    return v


def _rw_reset_sv(r: Reg) -> str:
    if r.reset is not None:
        return f"{r.width}'h{int(r.reset):X}"
    if r.reset_expr is not None:
        return f"{r.width}'({sv_expr(r.reset_expr)})"
    parts = []
    for f in r.fields:
        if f.reset is not None:
            parts.append(f"({r.width}'({int(f.reset)}) << {f.lsb})")
        elif f.reset_expr is not None:
            parts.append(f"({r.width}'({sv_expr(f.reset_expr)}) << {f.lsb})")
    return " | ".join(parts) if parts else f"{r.width}'h0"


def gen_sv_rw(m: RegMap) -> str:
    """Package kiểu + hàm cho các thanh ghi RW. tp_regs (viết tay) gọi các hàm này; thêm/bớt thanh ghi RW trong YAML
    thì tp_regs tự theo, chỉ các quy tắc đặc biệt (kiểm khoảng IP_SIZE, TRIAL_ID ≠ 0, khóa khi BUSY) viết tay."""
    pnames = [p["name"] for p in m.params]
    args = ", ".join(f"input longint {n}" for n in pnames)
    L = [f"// {HEADER}", f"// Hợp đồng {m.contract} v{m.version}. Thanh ghi RW: kiểu lưu trữ, reset, ghi, đọc.", "",
         "/* verilator lint_off UNUSEDSIGNAL */  // hàm reset nhận mọi tham số build, không phải hàm nào cũng dùng hết",
         "package tp_regs_rw_pkg;", ""]
    for scope, regs, tname, pfx in (("global", m.global_regs, "tp_gcfg_t", "tp_gcfg"),
                                    ("port", m.port_regs, "tp_pcfg_t", "tp_pcfg")):
        rws = _rw_regs(regs)
        L.append(f"  // Thanh ghi RW {'toàn cục' if scope == 'global' else 'mỗi cổng'}")
        L.append("  typedef struct packed {")
        for r in rws:
            arr = f"[{r.count - 1}:0]" if r.count > 1 else ""
            L.append(f"    logic {arr}[{r.width - 1}:0] {r.name.lower()};  // {r.doc}")
        L.append(f"  }} {tname};")
        L.append("")
        # reset
        L.append(f"  function automatic {tname} {pfx}_reset({args});")
        L.append(f"    {tname} c;")
        for r in rws:
            if r.count > 1:
                L.append(f"    for (int i = 0; i < {r.count}; i++) c.{r.name.lower()}[i] = {_rw_reset_sv(r)};")
            else:
                L.append(f"    c.{r.name.lower()} = {_rw_reset_sv(r)};")
        L.append("    return c;")
        L.append("  endfunction")
        L.append("")
        # write
        L.append(f"  // Ghi một word 32 bit (byte enable strb) vào thanh ghi RW ở offset addr; trả 1 nếu addr là thanh ghi RW.")
        L.append(f"  function automatic bit {pfx}_write(inout {tname} c, input logic [15:0] addr, input logic [31:0] data,")
        L.append("                                     input logic [3:0] strb);")
        L.append("    logic [31:0] be;")
        L.append("    for (int b = 0; b < 4; b++) be[8*b +: 8] = {8{strb[b]}};")
        L.append("    case (addr)")
        for r in rws:
            mask = _rw_mask(r)
            for i in range(r.count):
                base = r.offset + i * r.stride
                idx = f"[{i}]" if r.count > 1 else ""
                for w in range(r.width // 32):
                    sl = f"[{32 * w + 31}:{32 * w}]" if r.width == 64 else ""
                    wm = (mask >> (32 * w)) & 0xFFFFFFFF
                    tgt = f"c.{r.name.lower()}{idx}{sl}"
                    L.append(f"      16'h{base + 4 * w:04X}: begin {tgt} = ({tgt} & ~(be & 32'h{wm:08X})) | "
                             f"(data & be & 32'h{wm:08X}); return 1'b1; end")
        L.append("      default: return 1'b0;")
        L.append("    endcase")
        L.append("  endfunction")
        L.append("")
        # read
        L.append(f"  // Đọc word 32 bit của thanh ghi RW ở offset addr; trả 1 nếu addr là thanh ghi RW.")
        L.append(f"  function automatic bit {pfx}_read(input {tname} c, input logic [15:0] addr, output logic [31:0] data);")
        L.append("    data = '0;")
        L.append("    case (addr)")
        for r in rws:
            for i in range(r.count):
                base = r.offset + i * r.stride
                idx = f"[{i}]" if r.count > 1 else ""
                for w in range(r.width // 32):
                    sl = f"[{32 * w + 31}:{32 * w}]" if r.width == 64 else ""
                    L.append(f"      16'h{base + 4 * w:04X}: begin data = c.{r.name.lower()}{idx}{sl}; return 1'b1; end")
        L.append("      default: return 1'b0;")
        L.append("    endcase")
        L.append("  endfunction")
        L.append("")
    L.append("endpackage")
    L.append("/* verilator lint_on UNUSEDSIGNAL */")
    L.append("")
    return "\n".join(L)


def _go_ident(name: str) -> str:
    return "".join(p.capitalize() for p in name.lower().split("_"))


def gen_go(m: RegMap) -> str:
    L = [f"// Code generated by regs/gen.py from regs/tp_regs.yaml. DO NOT EDIT.", "",
         f"// Package regs chứa hằng thanh ghi của hợp đồng {m.contract} v{m.version}.", "package regs", ""]
    L.append("const (")
    L.append(f'\tContractVersion = "{m.version}"')
    L.append(f"\tBlockSize = 0x{m.block_size:X}")
    L.append(f"\tBaseDefault = 0x{m.base_default:X}")
    L.append(f"\tPortSize = 0x{m.port_size:X}")
    for name, base in m.port_instances.items():
        L.append(f"\tPortBase{name.upper()} = 0x{base:X}")
    for k, v in m.constants.items():
        L.append(f"\t{_go_ident(k)} = {v}")
    L.append(")")
    L.append("")
    for regs, pfx, label in ((m.global_regs, "G", "toàn cục, offset từ gốc khối"), (m.port_regs, "P", "cổng, offset từ gốc cổng")):
        L.append(f"// Thanh ghi {label}.")
        L.append("const (")
        for r in regs:
            ident = pfx + _go_ident(r.name)
            L.append(f"\t// {ident}: {r.doc}, {r.access}, {r.width} bit.")
            if r.count > 1:
                L.append(f"\t{ident}Base = 0x{r.offset:03X}")
                L.append(f"\t{ident}Count = {r.count}")
                L.append(f"\t{ident}Stride = {r.stride}")
            else:
                L.append(f"\t{ident} = 0x{r.offset:03X}")
            for f in r.fields:
                L.append(f"\t{ident}{_go_ident(f.name)}Shift = {f.lsb}")
                L.append(f"\t{ident}{_go_ident(f.name)}Mask = 0x{(1 << f.width) - 1:X}")
        L.append(")")
        L.append("")
    src = "\n".join(L)
    return _gofmt_align(src)


def _gofmt_align(src: str) -> str:
    """Căn '=' trong khối const giống gofmt (các dòng liền nhau không bị chú thích ngắt)."""
    out, block = [], []

    def flush():
        if block:
            w = max(len(n) for n, _ in block)
            out.extend(f"\t{n.ljust(w)} = {v}" for n, v in block)
            block.clear()

    for line in src.split("\n"):
        mm = re.fullmatch(r"\t([A-Za-z0-9_]+) = (.*)", line)
        if mm:
            block.append((mm.group(1), mm.group(2)))
        else:
            flush()
            out.append(line)
    flush()
    return "\n".join(out)


def gen_c(m: RegMap) -> str:
    g = "TP_REGS_H"
    L = [f"/* {HEADER} */", f"/* Hợp đồng {m.contract} v{m.version} */", f"#ifndef {g}", f"#define {g}", ""]
    L.append(f"#define TP_REGS_SIZE 0x{m.block_size:X}u")
    L.append(f"#define TP_REGS_BASE_DEFAULT 0x{m.base_default:X}u")
    L.append(f"#define TP_PORT_SIZE 0x{m.port_size:X}u")
    for name, base in m.port_instances.items():
        L.append(f"#define TP_PORT_BASE_{name.upper()} 0x{base:X}u")
    for k, v in m.constants.items():
        L.append(f"#define TP_{k} {v}u")
    L.append("")
    for regs, pfx in ((m.global_regs, "TP_G_"), (m.port_regs, "TP_P_")):
        for r in regs:
            L.append(f"/* {r.doc}: {r.access}, {r.width} bit */")
            if r.count > 1:
                L.append(f"#define {pfx}{r.name}_BASE 0x{r.offset:03X}u")
                L.append(f"#define {pfx}{r.name}_COUNT {r.count}u")
                L.append(f"#define {pfx}{r.name}_STRIDE {r.stride}u")
            else:
                for wname, off in r.words():
                    L.append(f"#define {pfx}{wname} 0x{off:03X}u")
            for f in r.fields:
                L.append(f"#define {pfx}{r.name}_{f.name}_SHIFT {f.lsb}u")
                mask = (1 << f.width) - 1
                L.append(f"#define {pfx}{r.name}_{f.name}_MASK 0x{mask:X}{'ull' if mask > 0xFFFFFFFF else 'u'}")
        L.append("")
    L.append(f"#endif /* {g} */")
    L.append("")
    return "\n".join(L)


def gen_md(m: RegMap) -> str:
    L = [f"<!-- {HEADER} -->", "", "# REGISTER_MAP (sinh tự động)", ""]
    L.append(f"Hợp đồng {m.contract} v{m.version}. Khối `{m.block_name}` {m.block_size // 1024} KB, gốc mặc định "
             f"`0x{m.base_default:08X}`. Cổng: " + ", ".join(f"{k} = `0x{v:04X}`" for k, v in m.port_instances.items())
             + ". Bản người đọc của hợp đồng là `docs/04_REGISTER_MAP.md`; file này sinh từ YAML để đối chiếu.")
    L.append("")
    for title, regs, sign in (("Toàn cục", m.global_regs, ""), ("Cổng (offset từ gốc cổng)", m.port_regs, "+")):
        L.append(f"## {title}")
        L.append("")
        L.append("| Offset | Tên | Kiểu | Bit | Reset | Mô tả |")
        L.append("|---|---|---|---|---|---|")
        for r in regs:
            arr = f" ×{r.count} (bước {r.stride})" if r.count > 1 else ""
            rst = ""
            if r.reset is not None:
                rst = f"`0x{int(r.reset):X}`"
            elif r.reset_expr is not None:
                rst = f"`{r.reset_expr}`"
            L.append(f"| {sign}0x{r.offset:03X} | `{r.name}`{arr} | {r.access} | {r.width} | {rst} | {r.desc} |")
            for f in r.fields:
                frst = f"`{f.reset}`" if f.reset is not None else (f"`{f.reset_expr}`" if f.reset_expr else "")
                acc = f.access if f.access != r.access else ""
                L.append(f"| | ↳ `{f.name}` | {acc} | `{f.bits_str}` | {frst} | {f.desc} |")
        L.append("")
    return "\n".join(L)


def outputs(m: RegMap) -> dict[Path, str]:
    return {OUT_SV: gen_sv(m), OUT_SV_RW: gen_sv_rw(m), OUT_GO: gen_go(m), OUT_C: gen_c(m), OUT_MD: gen_md(m)}


def run_check(root: Path = ROOT, yaml_path: Path = YAML_PATH, doc_path: Path = DOC_PATH) -> list[str]:
    m = load(yaml_path)
    errs = [f"YAML: {e}" for e in validate(m)]
    errs += [f"DOC: {e}" for e in check_against_doc(m, parse_doc(doc_path))]
    for rel, content in outputs(m).items():
        p = root / rel
        if not p.exists():
            errs.append(f"GEN: thiếu {rel} (chạy python3 regs/gen.py)")
        elif p.read_text(encoding="utf-8") != content:
            errs.append(f"GEN: {rel} khác nội dung sinh lại (bị sửa tay hoặc chưa sinh lại)")
    return errs


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--check", action="store_true", help="chỉ kiểm, không ghi")
    a = ap.parse_args(argv)
    if a.check:
        errs = run_check()
        for e in errs:
            print(e, file=sys.stderr)
        print("regs/gen.py --check: " + ("SẠCH" if not errs else f"{len(errs)} lỗi"))
        return 1 if errs else 0
    m = load()
    errs = validate(m)
    if errs:
        for e in errs:
            print(e, file=sys.stderr)
        return 1
    for rel, content in outputs(m).items():
        p = ROOT / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_text(content, encoding="utf-8")
        print(f"đã ghi {rel}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
