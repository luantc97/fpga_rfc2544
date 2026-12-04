package slowpath

import (
	"encoding/binary"
	"net/netip"
)

// PTBInfo là thông tin ICMP frag-needed (v4) / packet-too-big (v6).
type PTBInfo struct {
	IPVersion int
	MTU       int
	Dst       netip.Addr // IP đích của gói gốc
}

// ParsePTB nhận diện ICMP PTB trong một khung Ethernet (không VLAN, IPv6 không extension header).
func ParsePTB(f []byte) (PTBInfo, bool) {
	if len(f) < 14 {
		return PTBInfo{}, false
	}
	switch binary.BigEndian.Uint16(f[12:14]) {
	case 0x0800:
		ip := f[14:]
		if len(ip) < 20 || ip[0]>>4 != 4 || ip[9] != 1 {
			return PTBInfo{}, false
		}
		ihl := int(ip[0]&0xF) * 4
		if len(ip) < ihl+8+20 {
			return PTBInfo{}, false
		}
		icmp := ip[ihl:]
		if icmp[0] != 3 || icmp[1] != 4 {
			return PTBInfo{}, false
		}
		inner := icmp[8:]
		dst, _ := netip.AddrFromSlice(inner[16:20])
		return PTBInfo{IPVersion: 4, MTU: int(binary.BigEndian.Uint16(icmp[6:8])), Dst: dst}, true
	case 0x86DD:
		ip := f[14:]
		if len(ip) < 40+8+40 || ip[0]>>4 != 6 || ip[6] != 58 {
			return PTBInfo{}, false
		}
		icmp := ip[40:]
		if icmp[0] != 2 {
			return PTBInfo{}, false
		}
		inner := icmp[8:]
		dst, _ := netip.AddrFromSlice(inner[24:40])
		return PTBInfo{IPVersion: 6, MTU: int(binary.BigEndian.Uint32(icmp[4:8])), Dst: dst}, true
	}
	return PTBInfo{}, false
}
