"""Mô hình `tp_classifier` (docs/02_ARCHITECTURE.md §4.1).

Phân loại theo nội dung, khớp điều kiện đầu tiên theo đúng thứ tự bảng §4.1. Kết quả gồm loại, bộ đếm phân loại cần
tăng và đích (`drop`, `linux`, `checker`, `bcast`). Diễn giải của mô hình cho chỗ tài liệu chưa nói rõ được ghi ở
`model/README.md` §Diễn giải và `docs/09_OPEN_QUESTIONS.md` (Q-14).
"""

from __future__ import annotations

from dataclasses import dataclass, field

from . import packet as P

# Bit của thanh ghi CLS_TO_LINUX (04 §2).
MASK_BITS = {"mac_mismatch": 0, "frag": 1, "ip_opt": 2, "wrong_port": 3, "bad_magic": 4, "other": 5}

# Next header IPv6 coi là extension header (02 §4.1 hàng 7: "0, 43, 60, …"). 44 (fragment) xét trước ở hàng 6.
IPV6_EXT_HEADERS = frozenset({0, 43, 50, 51, 60, 135, 139, 140, 253, 254})

# Tên bộ đếm phân loại (04 §3.2) ứng với từng loại.
COUNTER_OF = {
    "rx_err": "rx_err",
    "mac_mismatch": "cls_mac_mismatch",
    "pause": "pause_rx",
    "ctrl": "cls_ctrl",
    "frag": "cls_frag",
    "ip_opt": "cls_ip_opt",
    "wrong_port": "cls_wrong_port",
    "test": "cls_test",
    "bad_magic": "cls_bad_magic",
    "other": "cls_other",
}

CLS_COUNTERS = [
    "rx_total",
    "rx_err",
    "pause_rx",
    "cls_ctrl",
    "cls_mac_mismatch",
    "cls_frag",
    "cls_ip_opt",
    "cls_wrong_port",
    "cls_bad_magic",
    "cls_other",
    "cls_test",
    "slow_rx_pkts",
    "slow_rx_overflow",
]


@dataclass
class RxPortCfg:
    """Thanh ghi cấu hình phía nhận của một cổng (04 §2)."""

    ip_ver: int = 4  # PORT_CTRL.IP_VER
    port_mac: str | int = "02:00:00:00:00:02"  # SRC_MAC (MAC cổng)
    ipv4: str = "10.0.2.10"  # IPV4_SRC (IP cổng)
    ipv6: str = "fd00:2::10"  # IPV6_SRC0..3
    test_port: int = 50000  # UDP_PORTS[15:0]
    mcast_macs: tuple = ()  # tối đa 4 MAC multicast đã bật (MCAST_MAC + MCAST_EN)
    cls_to_linux: int = 0  # CLS_TO_LINUX

    def accepted_macs(self) -> set[int]:
        if len(self.mcast_macs) > 4:
            raise ValueError("tối đa 4 MAC multicast")
        return {P.mac_to_int(self.port_mac), P.BROADCAST_MAC} | {P.mac_to_int(m) for m in self.mcast_macs}


@dataclass(frozen=True)
class ClsResult:
    category: str
    dest: str  # drop | linux | checker | bcast


def _u16(frame: bytes, off: int) -> int | None:
    if off + 2 > len(frame):
        return None
    return (frame[off] << 8) | frame[off + 1]


def classify(frame: bytes, cfg: RxPortCfg, err: bool = False) -> ClsResult:
    def masked(cat: str) -> ClsResult:
        return ClsResult(cat, "linux" if (cfg.cls_to_linux >> MASK_BITS[cat]) & 1 else "drop")

    # 1. Lỗi do MAC báo ở beat cuối.
    if err:
        return ClsResult("rx_err", "drop")
    if len(frame) < P.ETH_HDR_LEN:
        return masked("other")
    dst = int.from_bytes(frame[0:6], "big")
    etype = _u16(frame, 12)
    # 2. Khung điều khiển MAC (0x8808, gồm PAUSE), bất kể MAC đích (Q-15).
    if etype == P.ETHERTYPE_PAUSE:
        return ClsResult("pause", "drop")
    # 3. MAC đích không được chấp nhận.
    if dst not in cfg.accepted_macs():
        return masked("mac_mismatch")
    # 4. ARP.
    if etype == P.ETHERTYPE_ARP:
        return ClsResult("ctrl", "linux")

    if etype == P.ETHERTYPE_IPV4 and len(frame) >= 34 and frame[14] >> 4 == 4:
        ihl = frame[14] & 0x0F
        proto = frame[23]
        flags_off = _u16(frame, 20)
        # 5. ICMP.
        if proto == 1:
            return ClsResult("ctrl", "linux")
        # 6. Phân mảnh: MF = 1 hoặc offset ≠ 0.
        if flags_off & 0x2000 or flags_off & 0x1FFF:
            return masked("frag")
        # 7. Có IP option.
        if ihl != 5:
            return masked("ip_opt")
        if proto == 17:
            ip_dst = frame[30:34]
            to_port_ip = cfg.ip_ver == 4 and ip_dst == P.ip_bytes(cfg.ipv4, 4)
            return _udp_rules(frame, cfg, to_port_ip, P.V4_UDP_OFF, P.V4_TEST_OFF, masked)
        return masked("other")

    if etype == P.ETHERTYPE_IPV6 and len(frame) >= 54 and frame[14] >> 4 == 6:
        nh = frame[20]
        if nh == 58:  # 5. ICMPv6 (gồm NDP)
            return ClsResult("ctrl", "linux")
        if nh == 44:  # 6. Fragment header
            return masked("frag")
        if nh in IPV6_EXT_HEADERS:  # 7. Extension header
            return masked("ip_opt")
        if nh == 17:
            ip_dst = frame[38:54]
            to_port_ip = cfg.ip_ver == 6 and ip_dst == P.ip_bytes(cfg.ipv6, 6)
            return _udp_rules(frame, cfg, to_port_ip, P.V6_UDP_OFF, P.V6_TEST_OFF, masked)
        return masked("other")

    # 10. Còn lại (EtherType lạ, VLAN, IPv4/IPv6 cụt hoặc sai version).
    return masked("other")


def _udp_rules(frame, cfg, to_port_ip, udp_off, test_off, masked) -> ClsResult:
    if not to_port_ip:
        return masked("other")
    dport = _u16(frame, udp_off + 2)
    if dport != cfg.test_port:
        return masked("wrong_port")  # 8b
    magic = _u16(frame, test_off)
    info = _u16(frame, test_off + 2)
    if magic != P.MAGIC or info is None or (info >> 12) != P.HDR_VER:
        return masked("bad_magic")  # 9b
    dst = int.from_bytes(frame[0:6], "big")
    return ClsResult("test", "bcast" if dst == P.BROADCAST_MAC else "checker")  # 9


@dataclass
class Classifier:
    """Classifier có trạng thái bộ đếm và bộ đệm slow RX (commit/hủy ở EOP)."""

    cfg: RxPortCfg = field(default_factory=RxPortCfg)
    slow_capacity_bytes: int | None = None  # None = không giới hạn
    counters: dict = field(default_factory=lambda: {k: 0 for k in CLS_COUNTERS})
    slow_used_bytes: int = 0
    to_linux: list = field(default_factory=list)

    def process(self, frame: bytes, err: bool = False) -> ClsResult:
        r = classify(frame, self.cfg, err)
        c = self.counters
        c["rx_total"] += 1
        c[COUNTER_OF[r.category]] += 1
        if r.dest == "linux":
            if self.slow_capacity_bytes is not None and self.slow_used_bytes + len(frame) > self.slow_capacity_bytes:
                c["slow_rx_overflow"] += 1
            else:
                self.slow_used_bytes += len(frame)
                c["slow_rx_pkts"] += 1
                self.to_linux.append(frame)
        return r

    def drain_slow(self) -> list:
        """Mô phỏng phần mềm đọc hết bộ đệm slow RX."""
        out, self.to_linux, self.slow_used_bytes = self.to_linux, [], 0
        return out

    def clear(self) -> None:
        for k in self.counters:
            self.counters[k] = 0
