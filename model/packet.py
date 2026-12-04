"""Dựng gói test UDP/IPv4 và UDP/IPv6 theo hợp đồng C1 (docs/03_PACKET_FORMAT.md, C1 v1.0).

Mọi hàm ở đây là thuần (không trạng thái) và là chuẩn bit-exact cho RTL (ADR-009).
Khung trả về là `bytes` của luồng AXIS: không có preamble, không có FCS.
"""

from __future__ import annotations

import ipaddress
from dataclasses import dataclass, replace

MASK32 = 0xFFFFFFFF
MASK64 = 0xFFFFFFFFFFFFFFFF

ETH_HDR_LEN = 14
TEST_HDR_LEN = 16
MAGIC = 0x5450
HDR_VER = 1

ETHERTYPE_IPV4 = 0x0800
ETHERTYPE_IPV6 = 0x86DD
ETHERTYPE_ARP = 0x0806
ETHERTYPE_PAUSE = 0x8808
ETHERTYPE_VLAN = 0x8100

BROADCAST_MAC = 0xFFFFFFFFFFFF

# Offset trong khung (03 §1, §2).
V4_UDP_OFF = 34
V4_TEST_OFF = 42
V4_PAYLOAD_OFF = 58
V6_UDP_OFF = 54
V6_TEST_OFF = 62
V6_PAYLOAD_OFF = 78

IP_SIZE_MIN = {4: 46, 6: 64}
IP_SIZE_MAX = 1600

# Overhead L1 ngoài gói IP: 14 header + 4 FCS + 8 preamble + 12 IFG (03 §7, 02 §3.2).
L1_OVERHEAD = 38


# ---------------------------------------------------------------------------
# Tiện ích
# ---------------------------------------------------------------------------

def mac_to_int(mac: str | int) -> int:
    if isinstance(mac, int):
        return mac & 0xFFFFFFFFFFFF
    return int(mac.replace(":", "").replace("-", ""), 16)


def mac_bytes(mac: str | int) -> bytes:
    return mac_to_int(mac).to_bytes(6, "big")


def ip_bytes(addr: str | int, version: int) -> bytes:
    if isinstance(addr, int):
        return addr.to_bytes(4 if version == 4 else 16, "big")
    ip = ipaddress.ip_address(addr)
    if ip.version != version:
        raise ValueError(f"{addr} không phải IPv{version}")
    return ip.packed


def ones_sum16(data: bytes, acc: int = 0) -> int:
    """Tổng bù một 16 bit (chưa lấy bù), đã gập carry. Byte lẻ cuối được đệm 0."""
    if len(data) % 2:
        data = data + b"\x00"
    for i in range(0, len(data), 2):
        acc += (data[i] << 8) | data[i + 1]
    while acc >> 16:
        acc = (acc & 0xFFFF) + (acc >> 16)
    return acc


def fold16(acc: int) -> int:
    while acc >> 16:
        acc = (acc & 0xFFFF) + (acc >> 16)
    return acc


def wire_bytes(ip_size: int) -> int:
    """Số byte L1 một khung chiếm trên dây (gồm preamble, FCS, IFG)."""
    return ip_size + L1_OVERHEAD


# ---------------------------------------------------------------------------
# Payload xorshift64 (03 §5)
# ---------------------------------------------------------------------------

def xorshift_state0(seq: int) -> int:
    seq &= MASK32
    return ((seq << 32) | (~seq & MASK32)) & MASK64


def xorshift_step(x: int) -> int:
    x ^= (x << 13) & MASK64
    x ^= x >> 7
    x ^= (x << 17) & MASK64
    return x & MASK64


def payload_words(seq: int, n_words: int) -> list[int]:
    x = xorshift_state0(seq)
    out = []
    for _ in range(n_words):
        x = xorshift_step(x)
        out.append(x)
    return out


def payload_bytes(seq: int, length: int) -> bytes:
    """`length` byte payload cho `seq` (word i = step^(i+1)(state0), big-endian)."""
    if length <= 0:
        return b""
    words = payload_words(seq, (length + 7) // 8)
    return b"".join(w.to_bytes(8, "big") for w in words)[:length]


# ---------------------------------------------------------------------------
# Cấu hình cổng phát (tương ứng các thanh ghi cấu hình cổng, 04 §2)
# ---------------------------------------------------------------------------

@dataclass(frozen=True)
class StreamCfg:
    """Thông số template của một chiều phát. Giá trị mặc định theo 03 §1–§2 và vector chuẩn 03 §6."""

    ip_ver: int = 4
    ip_size: int = 64
    dst_mac: str | int = "02:00:00:00:00:02"
    src_mac: str | int = "02:00:00:00:00:01"
    ipv4_src: str = "10.0.1.10"
    ipv4_dst: str = "10.0.2.10"
    ipv6_src: str = "fd00:1::10"
    ipv6_dst: str = "fd00:2::10"
    udp_src: int = 50001
    udp_dst: int = 50000
    tos: int = 0  # DSCP/ECN (v4) hoặc Traffic Class (v6)
    ttl: int = 64  # TTL (v4) hoặc Hop limit (v6)
    udp_csum_v4: bool = True  # PORT_CTRL.UDP_CSUM_V4
    src_port_bit: int = 0  # 0 = p1, 1 = p2 (info[9])

    def with_(self, **kw) -> "StreamCfg":
        return replace(self, **kw)

    def validate(self) -> None:
        if self.ip_ver not in (4, 6):
            raise ValueError("ip_ver phải là 4 hoặc 6")
        if not IP_SIZE_MIN[self.ip_ver] <= self.ip_size <= IP_SIZE_MAX:
            raise ValueError(f"ip_size {self.ip_size} ngoài khoảng IPv{self.ip_ver}")


def test_header(seq: int, tx_ts: int, trial_id: int, learning: bool, src_port_bit: int) -> bytes:
    info = (HDR_VER << 12) | ((src_port_bit & 1) << 9) | ((1 if learning else 0) << 8) | (trial_id & 0xFF)
    return (
        MAGIC.to_bytes(2, "big")
        + info.to_bytes(2, "big")
        + (seq & MASK32).to_bytes(4, "big")
        + (tx_ts & MASK64).to_bytes(8, "big")
    )


def ipv4_header(cfg: StreamCfg, csum: int | None = None) -> bytes:
    """Header IPv4 20 B. `csum=None` → tự tính (giá trị phần mềm nạp vào IPV4_HDR_CSUM)."""
    h = bytearray(20)
    h[0] = 0x45
    h[1] = cfg.tos & 0xFF
    h[2:4] = cfg.ip_size.to_bytes(2, "big")
    h[4:6] = b"\x00\x00"
    h[6:8] = (0x4000).to_bytes(2, "big")
    h[8] = cfg.ttl & 0xFF
    h[9] = 17
    h[12:16] = ip_bytes(cfg.ipv4_src, 4)
    h[16:20] = ip_bytes(cfg.ipv4_dst, 4)
    if csum is None:
        csum = (~ones_sum16(bytes(h))) & 0xFFFF
    h[10:12] = csum.to_bytes(2, "big")
    return bytes(h)


def ipv4_hdr_csum(cfg: StreamCfg) -> int:
    """Giá trị phần mềm ghi vào thanh ghi IPV4_HDR_CSUM cho `ip_size` hiện tại."""
    return int.from_bytes(ipv4_header(cfg)[10:12], "big")


def ipv6_header(cfg: StreamCfg) -> bytes:
    h = bytearray(40)
    first = (6 << 28) | ((cfg.tos & 0xFF) << 20)  # flow label = 0
    h[0:4] = first.to_bytes(4, "big")
    h[4:6] = (cfg.ip_size - 40).to_bytes(2, "big")
    h[6] = 17
    h[7] = cfg.ttl & 0xFF
    h[8:24] = ip_bytes(cfg.ipv6_src, 6)
    h[24:40] = ip_bytes(cfg.ipv6_dst, 6)
    return bytes(h)


def pseudo_header(cfg: StreamCfg) -> bytes:
    if cfg.ip_ver == 4:
        udp_len = cfg.ip_size - 20
        return ip_bytes(cfg.ipv4_src, 4) + ip_bytes(cfg.ipv4_dst, 4) + bytes([0, 17]) + udp_len.to_bytes(2, "big")
    udp_len = cfg.ip_size - 40
    return (
        ip_bytes(cfg.ipv6_src, 6)
        + ip_bytes(cfg.ipv6_dst, 6)
        + udp_len.to_bytes(4, "big")
        + bytes([0, 0, 0, 17])
    )


def udp_len(cfg: StreamCfg) -> int:
    return cfg.ip_size - (20 if cfg.ip_ver == 4 else 40)


def payload_len(cfg: StreamCfg) -> int:
    return cfg.ip_size - (44 if cfg.ip_ver == 4 else 64)


def udp_partial_sum(cfg: StreamCfg, seq: int, trial_id: int, learning: bool = False) -> int:
    """Tổng một bù từng phần của pha build (02 §3.1, 03 §4): pseudo-header + UDP header (checksum = 0)
    + test header **không gồm** 8 byte tx_ts + payload. Đã gập về 16 bit, chưa lấy bù."""
    ulen = udp_len(cfg)
    udp_hdr = cfg.udp_src.to_bytes(2, "big") + cfg.udp_dst.to_bytes(2, "big") + ulen.to_bytes(2, "big") + b"\x00\x00"
    th = test_header(seq, 0, trial_id, learning, cfg.src_port_bit)
    acc = ones_sum16(pseudo_header(cfg))
    acc = ones_sum16(udp_hdr, acc)
    acc = ones_sum16(th, acc)  # tx_ts = 0 nên không đóng góp
    # Payload luôn bắt đầu ở offset chẵn trong UDP (8 + 16 = 24), nên đệm byte lẻ cuối bằng 0 là đúng.
    acc = ones_sum16(payload_bytes(seq, payload_len(cfg)), acc)
    return fold16(acc)


def udp_csum_finalize(partial: int, tx_ts: int) -> int:
    """Pha emit: cộng 4 word 16 bit của tx_ts, lấy bù, 0x0000 → 0xFFFF."""
    acc = partial
    for i in range(4):
        acc += (tx_ts >> (48 - 16 * i)) & 0xFFFF
    c = (~fold16(acc)) & 0xFFFF
    return 0xFFFF if c == 0 else c


def udp_checksum(cfg: StreamCfg, seq: int, tx_ts: int, trial_id: int, learning: bool = False) -> int:
    """Checksum UDP cuối cùng trong khung (gồm quy tắc UDP_CSUM_V4 = 0 → 0x0000)."""
    if cfg.ip_ver == 4 and not cfg.udp_csum_v4:
        return 0
    return udp_csum_finalize(udp_partial_sum(cfg, seq, trial_id, learning), tx_ts)


def build_frame(
    cfg: StreamCfg,
    seq: int,
    tx_ts: int,
    trial_id: int,
    learning: bool = False,
    dst_mac: str | int | None = None,
) -> bytes:
    """Khung AXIS (không FCS) của một gói test. `dst_mac` ghi đè MAC đích (khung broadcast 03 §8)."""
    cfg.validate()
    eth = mac_bytes(cfg.dst_mac if dst_mac is None else dst_mac) + mac_bytes(cfg.src_mac)
    if cfg.ip_ver == 4:
        eth += ETHERTYPE_IPV4.to_bytes(2, "big")
        iph = ipv4_header(cfg)
    else:
        eth += ETHERTYPE_IPV6.to_bytes(2, "big")
        iph = ipv6_header(cfg)
    csum = udp_checksum(cfg, seq, tx_ts, trial_id, learning)
    udp = (
        cfg.udp_src.to_bytes(2, "big")
        + cfg.udp_dst.to_bytes(2, "big")
        + udp_len(cfg).to_bytes(2, "big")
        + csum.to_bytes(2, "big")
    )
    frame = eth + iph + udp + test_header(seq, tx_ts, trial_id, learning, cfg.src_port_bit) + payload_bytes(
        seq, payload_len(cfg)
    )
    assert len(frame) == cfg.ip_size + ETH_HDR_LEN
    return frame


def field_offsets(ip_ver: int) -> dict[str, int]:
    """Offset (byte trong khung) của các trường mà testbench TX cần che hoặc so riêng."""
    if ip_ver == 4:
        return {"udp_csum": V4_UDP_OFF + 6, "test_hdr": V4_TEST_OFF, "tx_ts": V4_TEST_OFF + 8, "payload": V4_PAYLOAD_OFF}
    return {"udp_csum": V6_UDP_OFF + 6, "test_hdr": V6_TEST_OFF, "tx_ts": V6_TEST_OFF + 8, "payload": V6_PAYLOAD_OFF}
