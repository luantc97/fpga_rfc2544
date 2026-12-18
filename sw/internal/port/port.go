// Package port cấu hình một cổng đo qua thanh ghi (docs/04 §2): template header, checksum header IPv4, inc của shaper,
// MAC next-hop, multicast cho NDP, và đọc trạng thái cổng.
package port

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"net"
	"net/netip"
	"strconv"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

// Mặc định theo docs/03, docs/04 §0.
const (
	DefaultTTL     = 64
	DefaultSrcPort = 50001
	DefaultDstPort = 50000
)

// Config là cấu hình tĩnh của cổng (không nằm trong cấu hình bài đo, docs/05 §1).
type Config struct {
	MAC     net.HardwareAddr
	IPv4    netip.Prefix // IP cổng + độ dài prefix; zero = chưa đặt
	GW4     netip.Addr   // gateway IPv4; zero = cùng subnet với cổng kia
	IPv6    netip.Prefix
	GW6     netip.Addr
	TOS     uint8 // DSCP/ECN hoặc Traffic Class
	TTL     uint8 // 0 = mặc định 64
	SrcPort uint16
	DstPort uint16
}

// Normalize điền giá trị mặc định.
func (c Config) Normalize() Config {
	if c.TTL == 0 {
		c.TTL = DefaultTTL
	}
	if c.SrcPort == 0 {
		c.SrcPort = DefaultSrcPort
	}
	if c.DstPort == 0 {
		c.DstPort = DefaultDstPort
	}
	return c
}

// DefaultMAC là MAC tự quản cho cổng p (Q-09): 02:00:00:00:00:0p.
func DefaultMAC(p int) net.HardwareAddr { return net.HardwareAddr{0x02, 0, 0, 0, 0, byte(p)} }

// Base trả offset gốc của cổng p trong tp_regs.
func Base(p int) uint32 { return uint32(regs.PortBaseP1 + (p-1)*regs.PortSize) }

// Regs trả Region của cổng p.
func Regs(top hal.Region, p int) hal.Region { return hal.Offset(top, Base(p)) }

// ---- tính toán thuần ----

// FracBits là số bit lẻ của inc (UQ8.32).
const FracBits = 32

// Inc tính inc = rate_pct/100 × LINE_RATE_BPS / 8 / PORT_CLK_HZ ở dạng UQ8.32, làm tròn gần nhất, nửa lên (T-1).
// Kết quả 40 bit: [39:32] → RATE_INC_INT, [31:0] → RATE_INC_FRAC. Trùng model/tx.py rate_to_inc.
func Inc(ratePct float64, lineRateMbps, portClkHz uint32) (uint64, error) {
	if portClkHz == 0 || lineRateMbps == 0 {
		return 0, errors.New("port: LINE_RATE_MBPS hoặc PORT_CLK_HZ = 0")
	}
	if math.IsNaN(ratePct) || ratePct < 0 || ratePct > 100 {
		return 0, fmt.Errorf("port: rate_pct %v ngoài [0, 100]", ratePct)
	}
	r, ok := new(big.Rat).SetString(strconv.FormatFloat(ratePct, 'f', -1, 64))
	if !ok {
		return 0, fmt.Errorf("port: rate_pct %v", ratePct)
	}
	r.Quo(r, big.NewRat(100, 1))
	r.Mul(r, new(big.Rat).SetInt64(int64(lineRateMbps)*1_000_000))
	r.Quo(r, new(big.Rat).SetInt64(8*int64(portClkHz)))
	r.Mul(r, new(big.Rat).SetInt(new(big.Int).Lsh(big.NewInt(1), FracBits)))
	r.Add(r, big.NewRat(1, 2))
	v := new(big.Int).Quo(r.Num(), r.Denom()) // floor (r ≥ 0)
	if v.BitLen() > 40 {
		return 0, errors.New("port: inc vượt UQ8.32")
	}
	return v.Uint64(), nil
}

// IncRegs tách inc thành (INT, FRAC).
func IncRegs(inc uint64) (intPart, frac uint32) { return uint32(inc >> FracBits), uint32(inc) }

// WireBytes là số byte chiếm chỗ trên dây của một gói (gồm preamble, IFG, FCS): ip_size + 38.
func WireBytes(ipSize int) int { return ipSize + 38 }

// FramesPerSecond là số khung/s ở ratePct của line rate.
func FramesPerSecond(ratePct float64, lineRateMbps uint32, ipSize int) float64 {
	return ratePct / 100 * float64(lineRateMbps) * 1e6 / 8 / float64(WireBytes(ipSize))
}

func onesSum(b []byte, s uint32) uint32 {
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(b[i])<<8 | uint32(b[i+1])
	}
	if len(b)%2 == 1 {
		s += uint32(b[len(b)-1]) << 8
	}
	for s>>16 != 0 {
		s = s&0xFFFF + s>>16
	}
	return s
}

// IPv4Header dựng header IPv4 20 B của gói test (docs/03 §1) với checksum đúng.
func IPv4Header(ipSize int, tos, ttl uint8, src, dst netip.Addr) []byte {
	h := make([]byte, 20)
	h[0] = 0x45
	h[1] = tos
	h[2], h[3] = byte(ipSize>>8), byte(ipSize)
	h[6] = 0x40 // DF
	h[8] = ttl
	h[9] = 17
	s4, d4 := src.As4(), dst.As4()
	copy(h[12:16], s4[:])
	copy(h[16:20], d4[:])
	c := ^onesSum(h, 0) & 0xFFFF
	h[10], h[11] = byte(c>>8), byte(c)
	return h
}

// IPv4HdrCsum là giá trị ghi vào IPV4_HDR_CSUM cho ip_size.
func IPv4HdrCsum(ipSize int, tos, ttl uint8, src, dst netip.Addr) uint16 {
	h := IPv4Header(ipSize, tos, ttl, src, dst)
	return uint16(h[10])<<8 | uint16(h[11])
}

// MACToU64 đổi MAC sang giá trị 48 bit (byte cuối ở bit [7:0], docs/04 DST_MAC).
func MACToU64(m net.HardwareAddr) uint64 {
	var v uint64
	for _, b := range m {
		v = v<<8 | uint64(b)
	}
	return v
}

// U64ToMAC là phép ngược của MACToU64.
func U64ToMAC(v uint64) net.HardwareAddr {
	m := make(net.HardwareAddr, 6)
	for i := 5; i >= 0; i-- {
		m[i] = byte(v)
		v >>= 8
	}
	return m
}

// SolicitedNodeMAC là MAC multicast 33:33:ff:xx:xx:xx của địa chỉ solicited-node của a (NDP).
func SolicitedNodeMAC(a netip.Addr) net.HardwareAddr {
	b := a.As16()
	return net.HardwareAddr{0x33, 0x33, 0xff, b[13], b[14], b[15]}
}

// LinkLocal trả fe80::/64 theo EUI-64 của mac (kernel tự đặt khi addr_gen_mode = eui64).
func LinkLocal(mac net.HardwareAddr) netip.Addr {
	var b [16]byte
	b[0], b[1] = 0xfe, 0x80
	b[8] = mac[0] ^ 0x02
	b[9], b[10] = mac[1], mac[2]
	b[11], b[12] = 0xff, 0xfe
	b[13], b[14], b[15] = mac[3], mac[4], mac[5]
	return netip.AddrFrom16(b)
}

// MulticastMACs là 4 khe MCAST_MAC cổng nhận: all-nodes, solicited-node của IPv6 cổng và của link-local, PAUSE.
// Khe nào không dùng thì nil.
func MulticastMACs(c Config) [4]net.HardwareAddr {
	var m [4]net.HardwareAddr
	m[0] = net.HardwareAddr{0x33, 0x33, 0, 0, 0, 1}
	if c.IPv6.IsValid() {
		m[1] = SolicitedNodeMAC(c.IPv6.Addr())
	}
	if len(c.MAC) == 6 {
		m[2] = SolicitedNodeMAC(LinkLocal(c.MAC))
	}
	m[3] = net.HardwareAddr{0x01, 0x80, 0xc2, 0, 0, 1} // để IP MAC không lọc mất PAUSE (Q-15)
	return m
}

// ---- ghi thanh ghi ----

// WriteStatic ghi phần cấu hình không phụ thuộc lần thử: MAC cổng, IP cổng, IP đầu kia (cổng còn lại), TOS/TTL,
// UDP ports, multicast. peer là cấu hình cổng nhận (IP đích của gói test).
func WriteStatic(r hal.Region, c, peer Config) {
	c = c.Normalize()
	if len(c.MAC) == 6 {
		hal.Write64(r, regs.PSrcMac, MACToU64(c.MAC))
	}
	if c.IPv4.IsValid() {
		a := c.IPv4.Addr().As4()
		r.Write32(regs.PIpv4Src, uint32(a[0])<<24|uint32(a[1])<<16|uint32(a[2])<<8|uint32(a[3]))
	}
	if peer.IPv4.IsValid() {
		a := peer.IPv4.Addr().As4()
		r.Write32(regs.PIpv4Dst, uint32(a[0])<<24|uint32(a[1])<<16|uint32(a[2])<<8|uint32(a[3]))
	}
	if c.IPv6.IsValid() {
		writeV6(r, regs.PIpv6SrcBase, c.IPv6.Addr())
	}
	if peer.IPv6.IsValid() {
		writeV6(r, regs.PIpv6DstBase, peer.IPv6.Addr())
	}
	r.Write32(regs.PTosTtl, uint32(c.TOS)<<8|uint32(c.TTL))
	r.Write32(regs.PUdpPorts, uint32(c.SrcPort)<<16|uint32(c.DstPort))
	var en uint32
	for i, m := range MulticastMACs(c) {
		if m == nil {
			continue
		}
		hal.Write64(r, uint32(regs.PMcastMacBase+i*regs.PMcastMacStride), MACToU64(m))
		en |= 1 << i
	}
	r.Write32(regs.PMcastEn, en)
}

func writeV6(r hal.Region, base uint32, a netip.Addr) {
	b := a.As16()
	for i := 0; i < 4; i++ {
		w := uint32(b[4*i])<<24 | uint32(b[4*i+1])<<16 | uint32(b[4*i+2])<<8 | uint32(b[4*i+3])
		r.Write32(base+uint32(4*i), w) // word 0 = 32 bit cao nhất
	}
}

// SetCtrl đặt PORT_CTRL: ENABLE, IP_VER, UDP_CSUM_V4 = 1, giữ DP_RESET như hiện tại.
func SetCtrl(r hal.Region, enable bool, ipVersion int) {
	v := r.Read32(regs.PPortCtrl) & (1 << regs.PPortCtrlDpResetShift)
	if enable {
		v |= 1 << regs.PPortCtrlEnableShift
	}
	if ipVersion == 6 {
		v |= 1 << regs.PPortCtrlIpVerShift
	}
	v |= 1 << regs.PPortCtrlUdpCsumV4Shift
	r.Write32(regs.PPortCtrl, v)
}

// SetDPReset bật/tắt PORT_CTRL.DP_RESET.
func SetDPReset(r hal.Region, on bool) {
	v := r.Read32(regs.PPortCtrl)
	if on {
		v |= 1 << regs.PPortCtrlDpResetShift
	} else {
		v &^= 1 << regs.PPortCtrlDpResetShift
	}
	r.Write32(regs.PPortCtrl, v)
}

// WriteDstMAC ghi MAC next-hop.
func WriteDstMAC(r hal.Region, m net.HardwareAddr) { hal.Write64(r, regs.PDstMac, MACToU64(m)) }

// WriteRate ghi RATE_INC (pha 1) hoặc RATE2_INC (pha 2).
func WriteRate(r hal.Region, inc uint64, phase2 bool) {
	i, f := IncRegs(inc)
	if phase2 {
		r.Write32(regs.PRate2IncFrac, f)
		r.Write32(regs.PRate2IncInt, i)
		return
	}
	r.Write32(regs.PRateIncFrac, f)
	r.Write32(regs.PRateIncInt, i)
}

// Status là PORT_STATUS và các thanh ghi tốc độ của cổng.
type Status struct {
	LinkUp, BlockLock, CfgErr, GenActive bool
	GenUnderrun                          bool // dính, W1C (C2 v1.1, ADR-017)
	ModPresent, ModLOS, ModInfoValid     bool
	SpeedReq, SpeedAct                   uint32 // 0 = 1G, 1 = 10G, 2 = 40G
	SpeedChanges                         uint16
	LineRateMbps, PortClkHz              uint32
	TxClkMeasHz, RxClkMeasHz             uint32
}

// ReadStatus đọc trạng thái cổng.
func ReadStatus(r hal.Region) Status {
	st := r.Read32(regs.PPortStatus)
	act := r.Read32(regs.PPortSpeedAct)
	return Status{
		LinkUp:       hal.Bit(st, regs.PPortStatusLinkUpShift),
		BlockLock:    hal.Bit(st, regs.PPortStatusBlockLockShift),
		CfgErr:       hal.Bit(st, regs.PPortStatusCfgErrShift),
		GenActive:    hal.Bit(st, regs.PPortStatusGenActiveShift),
		GenUnderrun:  hal.Bit(st, regs.PPortStatusGenUnderrunShift),
		ModPresent:   hal.Bit(st, regs.PPortStatusModPresentShift),
		ModLOS:       hal.Bit(st, regs.PPortStatusModLosShift),
		ModInfoValid: hal.Field(st, regs.PPortStatusModInfoValidShift, regs.PPortStatusModInfoValidMask) != 0,
		SpeedReq:     r.Read32(regs.PPortSpeedReq) & 3,
		SpeedAct:     act & 3,
		SpeedChanges: uint16(act >> 16),
		LineRateMbps: r.Read32(regs.PLineRateMbps),
		PortClkHz:    r.Read32(regs.PPortClkHz),
		TxClkMeasHz:  r.Read32(regs.PTxClkMeasHz),
		RxClkMeasHz:  r.Read32(regs.PRxClkMeasHz),
	}
}

// ClearCfgErr xóa CFG_ERR (W1C).
func ClearCfgErr(r hal.Region) { r.Write32(regs.PPortStatus, 1<<regs.PPortStatusCfgErrShift) }

// ClearGenUnderrun xóa GEN_UNDERRUN (W1C).
func ClearGenUnderrun(r hal.Region) { r.Write32(regs.PPortStatus, 1<<regs.PPortStatusGenUnderrunShift) }

// Mã mode PORT_SPEED_REQ/ACT.
const (
	SpeedCode1G  = 0
	SpeedCode10G = 1
	SpeedCode40G = 2
)

// ClockOK cho biết tần số đo được nằm trong ± ppm quanh danh định.
func ClockOK(meas, nominal uint32, ppm float64) bool {
	if nominal == 0 || meas == 0 {
		return false
	}
	d := math.Abs(float64(meas)-float64(nominal)) / float64(nominal) * 1e6
	return d <= ppm
}
