"""Dựng các loại gói "lạ" cho kiểm classifier (02 §4.1, AC-12)."""

from __future__ import annotations

from . import packet as P


def _eth(dst, src, etype: int) -> bytes:
    return P.mac_bytes(dst) + P.mac_bytes(src) + etype.to_bytes(2, "big")


def _pad60(b: bytes) -> bytes:
    return b.ljust(60, b"\x00")


def ipv4_packet(
    src: str,
    dst: str,
    proto: int,
    l4: bytes,
    ihl: int = 5,
    flags_off: int = 0x4000,
    version: int = 4,
) -> bytes:
    opts = b"\x01" * (4 * (ihl - 5))  # NOP options
    total = 4 * ihl + len(l4)
    h = bytearray(20)
    h[0] = (version << 4) | ihl
    h[2:4] = total.to_bytes(2, "big")
    h[6:8] = flags_off.to_bytes(2, "big")
    h[8] = 64
    h[9] = proto
    h[12:16] = P.ip_bytes(src, 4)
    h[16:20] = P.ip_bytes(dst, 4)
    hdr = bytes(h) + opts
    csum = (~P.ones_sum16(hdr)) & 0xFFFF
    hdr = hdr[:10] + csum.to_bytes(2, "big") + hdr[12:]
    return hdr + l4


def ipv6_packet(src: str, dst: str, nh: int, l4: bytes) -> bytes:
    h = bytearray(40)
    h[0] = 0x60
    h[4:6] = len(l4).to_bytes(2, "big")
    h[6] = nh
    h[7] = 64
    h[8:24] = P.ip_bytes(src, 6)
    h[24:40] = P.ip_bytes(dst, 6)
    return bytes(h) + l4


def udp(sport: int, dport: int, data: bytes) -> bytes:
    return sport.to_bytes(2, "big") + dport.to_bytes(2, "big") + (8 + len(data)).to_bytes(2, "big") + b"\x00\x00" + data


def test_like_payload(magic: int = P.MAGIC, hdr_ver: int = P.HDR_VER, size: int = 40) -> bytes:
    th = magic.to_bytes(2, "big") + ((hdr_ver << 12) | 1).to_bytes(2, "big") + bytes(12)
    return (th + bytes(max(0, size - len(th))))[:size]


def foreign_frames(port_mac, peer_mac, port_ip4, peer_ip4, port_ip6, peer_ip6, test_port=50000):
    """Danh sách (tên, khung, err, loại kỳ vọng). Cổng nhận có MAC `port_mac`, IP `port_ip4`/`port_ip6`."""
    E4 = lambda: _eth(port_mac, peer_mac, P.ETHERTYPE_IPV4)  # noqa: E731
    E6 = lambda: _eth(port_mac, peer_mac, P.ETHERTYPE_IPV6)  # noqa: E731
    good_udp4 = udp(50001, test_port, test_like_payload())
    out = [
        ("rx_err_fcs", E4() + ipv4_packet(peer_ip4, port_ip4, 17, good_udp4), True, "rx_err"),
        ("mac_mismatch", _eth("02:00:00:00:00:99", peer_mac, P.ETHERTYPE_IPV4)
         + ipv4_packet(peer_ip4, port_ip4, 17, good_udp4), False, "mac_mismatch"),
        ("pause", _pad60(_eth("01:80:c2:00:00:01", peer_mac, P.ETHERTYPE_PAUSE) + bytes([0, 1, 0xFF, 0xFF])),
         False, "mac_mismatch"),
        ("pause_to_port", _pad60(_eth(port_mac, peer_mac, P.ETHERTYPE_PAUSE) + bytes([0, 1, 0xFF, 0xFF])),
         False, "pause"),
        ("arp_bcast", _pad60(_eth("ff:ff:ff:ff:ff:ff", peer_mac, P.ETHERTYPE_ARP) + bytes(28)), False, "ctrl"),
        ("icmp_v4", _pad60(E4() + ipv4_packet(peer_ip4, port_ip4, 1, bytes([8, 0]) + bytes(30))), False, "ctrl"),
        ("icmp_v6_ns", E6() + ipv6_packet(peer_ip6, port_ip6, 58, bytes([135, 0]) + bytes(22)), False, "ctrl"),
        ("frag_v4_mf", E4() + ipv4_packet(peer_ip4, port_ip4, 17, good_udp4, flags_off=0x2000), False, "frag"),
        ("frag_v4_off", E4() + ipv4_packet(peer_ip4, port_ip4, 17, good_udp4, flags_off=0x0010), False, "frag"),
        ("frag_v6", E6() + ipv6_packet(peer_ip6, port_ip6, 44, bytes(8) + good_udp4), False, "frag"),
        ("ip_opt_v4", E4() + ipv4_packet(peer_ip4, port_ip4, 17, good_udp4, ihl=6), False, "ip_opt"),
        ("ip_ext_v6_hbh", E6() + ipv6_packet(peer_ip6, port_ip6, 0, bytes(8) + good_udp4), False, "ip_opt"),
        ("ip_ext_v6_rt", E6() + ipv6_packet(peer_ip6, port_ip6, 43, bytes(8) + good_udp4), False, "ip_opt"),
        ("wrong_port_v4", E4() + ipv4_packet(peer_ip4, port_ip4, 17, udp(50001, 12345, test_like_payload())),
         False, "wrong_port"),
        ("bad_magic_v4", E4() + ipv4_packet(peer_ip4, port_ip4, 17, udp(50001, test_port, test_like_payload(0x1234))),
         False, "bad_magic"),
        ("bad_hdr_ver_v4", E4() + ipv4_packet(peer_ip4, port_ip4, 17,
                                              udp(50001, test_port, test_like_payload(hdr_ver=2))), False, "bad_magic"),
        ("udp_short_v4", _pad60(E4() + ipv4_packet(peer_ip4, port_ip4, 17, udp(50001, test_port, b"TP"))),
         False, "bad_magic"),
        ("udp_other_ip_v4", E4() + ipv4_packet(peer_ip4, "10.9.9.9", 17, good_udp4), False, "other"),
        ("udp_v6_to_v4_port", E6() + ipv6_packet(peer_ip6, port_ip6, 17, good_udp4), False, "other"),
        ("tcp_v4", _pad60(E4() + ipv4_packet(peer_ip4, port_ip4, 6, bytes(20))), False, "other"),
        ("v4_bad_version", E4() + ipv4_packet(peer_ip4, port_ip4, 17, good_udp4, version=5), False, "other"),
        ("vlan", _pad60(_eth(port_mac, peer_mac, P.ETHERTYPE_VLAN) + bytes(46)), False, "other"),
        ("ethertype_lldp", _pad60(_eth(port_mac, peer_mac, 0x88CC) + bytes(46)), False, "other"),
        ("mcast_accepted_other", _pad60(_eth("01:00:5e:00:00:fb", peer_mac, 0x88B5) + bytes(46)), False, "other"),
        ("mcast_not_enabled", _pad60(_eth("01:00:5e:00:00:fc", peer_mac, 0x88B5) + bytes(46)), False,
         "mac_mismatch"),
    ]
    return out
