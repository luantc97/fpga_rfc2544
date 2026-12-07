package sim

import (
	"math"
)

// DUT là mô hình thiết bị cần đo cho một chiều (cổng phát → DUT → cổng nhận).
//
// Mô hình là hàng đợi chất lỏng (fluid) tail-drop, tất định, để engine và tools/ref có cùng giá trị kỳ vọng:
//   - DUT chuyển tối đa μ khung/s: μ = min(CapacityPct/100 × khung/s ở line rate, MaxFPS).
//   - Bộ đệm BufferFrames khung; khi đầy, phần đến vượt μ bị bỏ.
//   - Độ trễ một gói = LatencyNs + (hàng đợi lúc gói tới)/μ.
//   - Gói có ip_size > MTU bị bỏ và DUT gửi ICMP PTB / frag-needed.
//   - Trong lúc DUT reset (Device.DUTReset) mọi gói tới bị bỏ, hàng đợi bị xóa.
//
// Kỳ vọng cho engine: throughput = CapacityPct (nếu MaxFPS = 0); back-to-back ở 100 % mất gói khi
// N × (1 − CapacityPct/100) > BufferFrames; recovery ≈ 0 (R-08).
type DUT struct {
	Disconnected     bool    // true = không có đường (learn_rx = 0 → no_path)
	CapacityPct      float64 // % line rate L1 của cổng nhận; 0 = 100
	MaxFPS           float64 // giới hạn khung/s (0 = không)
	BufferFrames     float64
	LatencyNs        float64
	MTU              int  // ip_size tối đa DUT chuyển (0 = không giới hạn)
	ForwardBroadcast bool // DUT chuyển khung broadcast (switch) hay không (router)
}

func (d DUT) mu(lineFps float64) float64 {
	c := d.CapacityPct
	if c <= 0 {
		c = 100
	}
	mu := c / 100 * lineFps
	if d.MaxFPS > 0 && d.MaxFPS < mu {
		mu = d.MaxFPS
	}
	return mu
}

// flow mô tả luồng phát của một cổng trong một trial (đơn vị: giây, khung).
type flow struct {
	rate1, rate2 float64 // khung/s pha 1, pha 2 (gồm broadcast)
	phase2       float64 // s; 0 = tắt
	tend         float64 // s: thời điểm phát xong (DURATION hoặc đủ PKT_LIMIT)
	burstN       float64 // khung mỗi chùm; 0 = tắt
	period       float64 // s
	outages      []interval
	base         float64 // s, độ trễ nền
	mu           float64 // khung/s
	buffer       float64
	tb           float64 // Hz
	histOff      float64 // tick
	histShift    uint
}

type interval struct{ a, b float64 }

// acc gom kết quả tới một thời điểm.
type acc struct {
	arr, lost, out    float64 // khung tới DUT, bị bỏ, đã ra (nhận được)
	latSum            float64 // s × khung
	latMin, latMax    float64 // s
	jitSum, jitMax    float64 // s
	gapEvents         float64
	lastLoss          float64 // s (-1 = chưa)
	firstOut, lastOut float64 // s (-1 = chưa)
	iatMax, iatMaxEnd float64 // s
	hist              [64]float64
	lastLat           float64 // độ trễ gói gần nhất (cho jitter), -1 = chưa
	idleSince         float64 // s, lúc đầu ra bắt đầu rỗi (-1 = đang ra)
	lastOutRate       float64
}

func newAcc() acc {
	return acc{latMin: math.Inf(1), lastLoss: -1, firstOut: -1, lastOut: -1, lastLat: -1, idleSince: 0}
}

// addScaled cộng k lần phần tăng (b − a) vào x (cho ngoại suy chu kỳ chùm).
func (x *acc) addScaled(a, b acc, k float64, dt float64) {
	x.arr += k * (b.arr - a.arr)
	x.lost += k * (b.lost - a.lost)
	x.out += k * (b.out - a.out)
	x.latSum += k * (b.latSum - a.latSum)
	x.jitSum += k * (b.jitSum - a.jitSum)
	x.gapEvents += k * (b.gapEvents - a.gapEvents)
	for i := range x.hist {
		x.hist[i] += k * (b.hist[i] - a.hist[i])
	}
	shift := k * dt
	if b.lastLoss >= 0 && b.lastLoss > a.lastLoss {
		x.lastLoss = b.lastLoss + shift
	}
	if b.lastOut >= 0 {
		x.lastOut = b.lastOut + shift
	}
	if b.iatMaxEnd > a.iatMaxEnd && b.iatMax >= x.iatMax {
		x.iatMaxEnd = b.iatMaxEnd + shift
	}
	if b.idleSince >= 0 {
		x.idleSince = b.idleSince + shift
	} else {
		x.idleSince = -1
	}
}

// sim lan truyền hàng đợi.
type fluidState struct {
	t float64
	q float64
	a acc
}

func (f *flow) binOf(lat float64) int {
	tick := lat * f.tb
	if tick < f.histOff {
		return 0
	}
	b := 1 + int((tick-f.histOff)/math.Ldexp(1, int(f.histShift)))
	if b > 63 {
		b = 63
	}
	return b
}

// accept ghi n khung được nhận vào hàng với độ trễ chạy tuyến tính d0 → d1, trong [t0, t1].
func (f *flow) accept(s *fluidState, n, d0, d1, t0, t1 float64) {
	if n <= 0 {
		return
	}
	a := &s.a
	a.latSum += n * (d0 + d1) / 2
	lo, hi := math.Min(d0, d1), math.Max(d0, d1)
	a.latMin = math.Min(a.latMin, lo)
	a.latMax = math.Max(a.latMax, hi)
	if a.lastLat >= 0 {
		j := math.Abs(d0 - a.lastLat)
		a.jitSum += j
		a.jitMax = math.Max(a.jitMax, j)
	}
	a.jitSum += math.Abs(d1 - d0)
	if n > 1 {
		a.jitMax = math.Max(a.jitMax, math.Abs(d1-d0)/(n-1))
	}
	a.lastLat = d1
	// histogram: chia đều n khung trên [d0, d1]
	b0, b1 := f.binOf(lo), f.binOf(hi)
	if b0 == b1 || hi == lo {
		a.hist[b0] += n
	} else {
		span := hi - lo
		for b := b0; b <= b1; b++ {
			l, h := f.binEdges(b)
			l, h = math.Max(l, lo), math.Min(h, hi)
			if h > l {
				a.hist[b] += n * (h - l) / span
			}
		}
	}
	_ = t0
	_ = t1
}

func (f *flow) binEdges(b int) (float64, float64) {
	w := math.Ldexp(1, int(f.histShift)) / f.tb
	off := f.histOff / f.tb
	switch {
	case b == 0:
		return math.Inf(-1), off
	case b == 63:
		return off + 62*w, math.Inf(1)
	}
	return off + float64(b-1)*w, off + float64(b)*w
}

// output ghi đầu ra với tốc độ r trong [t0, t1] (r = 0: rỗi).
func (f *flow) output(s *fluidState, r, t0, t1 float64) {
	a := &s.a
	if t1 <= t0 {
		return
	}
	if r <= 0 {
		if a.idleSince < 0 {
			a.idleSince = t0
		}
		return
	}
	first := t0 + f.base
	if a.firstOut < 0 {
		a.firstOut = first
	} else if a.idleSince >= 0 {
		gap := t0 - a.idleSince
		if a.lastOutRate > 0 {
			gap += 1 / a.lastOutRate
		}
		if gap > a.iatMax {
			a.iatMax, a.iatMaxEnd = gap, first
		}
	}
	if iat := 1 / r; iat > a.iatMax {
		a.iatMax, a.iatMaxEnd = iat, t0+f.base+iat
	}
	a.idleSince = -1
	a.lastOutRate = r
	a.out += r * (t1 - t0)
	a.lastOut = t1 + f.base
}

// step lan truyền một đoạn [s.t, s.t+T] với tốc độ tới lam, phục vụ mu (mu = 0: DUT đang reset).
func (f *flow) step(s *fluidState, lam, T float64, down bool) {
	if T <= 0 {
		return
	}
	t0 := s.t
	a := &s.a
	a.arr += lam * T
	if down {
		if lam > 0 {
			a.lost += lam*T + s.q
			a.gapEvents++
			a.lastLoss = t0 + T
		} else if s.q > 0 {
			a.lost += s.q
		}
		s.q = 0
		f.output(s, 0, t0, t0+T)
		s.t += T
		return
	}
	mu := f.mu
	if lam > mu {
		// hàng tăng tới đầy sau tf, sau đó bỏ phần dư
		tf := (f.buffer - s.q) / (lam - mu)
		if tf < 0 {
			tf = 0
		}
		if tf >= T {
			q1 := s.q + (lam-mu)*T
			f.accept(s, lam*T, f.base+s.q/mu, f.base+q1/mu, t0, t0+T)
			f.output(s, mu, t0, t0+T)
			s.q = q1
		} else {
			q1 := f.buffer
			if tf > 0 {
				f.accept(s, lam*tf, f.base+s.q/mu, f.base+q1/mu, t0, t0+tf)
			}
			rest := T - tf
			acc := mu * rest
			lost := (lam - mu) * rest
			f.accept(s, acc, f.base+q1/mu, f.base+q1/mu, t0+tf, t0+T)
			a.lost += lost
			a.gapEvents += math.Min(lost, acc)
			a.lastLoss = t0 + T
			f.output(s, mu, t0, t0+T)
			s.q = q1
		}
	} else {
		// hàng giảm (hoặc rỗng): ra mu tới khi rỗng, sau đó ra lam
		te := math.Inf(1)
		if mu > lam {
			te = s.q / (mu - lam)
		}
		if te >= T {
			q1 := s.q - (mu-lam)*T
			f.accept(s, lam*T, f.base+s.q/mu, f.base+q1/mu, t0, t0+T)
			if s.q > 0 {
				f.output(s, mu, t0, t0+T)
			} else {
				f.output(s, lam, t0, t0+T)
			}
			s.q = math.Max(q1, 0)
		} else {
			if te > 0 {
				f.accept(s, lam*te, f.base+s.q/mu, f.base, t0, t0+te)
				f.output(s, mu, t0, t0+te)
			}
			f.accept(s, lam*(T-te), f.base, f.base, t0+te, t0+T)
			f.output(s, lam, t0+te, t0+T)
			s.q = 0
		}
	}
	s.t += T
}

// segment là một đoạn tốc độ tới không đổi.
type segment struct {
	t0, t1 float64
	lam    float64
}

// arrivalsUntil trả các đoạn tốc độ tới trong [from, to] (không tính chùm).
func (f *flow) plainSegments(from, to float64) []segment {
	var out []segment
	add := func(a, b, lam float64) {
		a, b = math.Max(a, from), math.Min(b, to)
		if b > a {
			out = append(out, segment{a, b, lam})
		}
	}
	end := f.tend
	if f.phase2 > 0 && f.phase2 < end {
		add(0, f.phase2, f.rate1)
		add(f.phase2, end, f.rate2)
	} else {
		add(0, end, f.rate1)
	}
	add(end, math.Inf(1), 0)
	return out
}

// splitDown tách đoạn theo các khoảng DUT reset rồi lan truyền.
func (f *flow) run(s *fluidState, seg segment) {
	t := seg.t0
	for _, o := range f.outages {
		if o.b <= t || o.a >= seg.t1 {
			continue
		}
		if o.a > t {
			f.step(s, seg.lam, o.a-t, false)
			t = o.a
		}
		e := math.Min(o.b, seg.t1)
		f.step(s, seg.lam, e-t, true)
		t = e
	}
	if seg.t1 > t {
		f.step(s, seg.lam, seg.t1-t, false)
	}
}

// evaluate trả trạng thái tại thời điểm h (giây từ start_tb).
func (f *flow) evaluate(h float64) fluidState {
	s := fluidState{a: newAcc()}
	if f.burstN <= 0 || f.period <= 0 {
		for _, seg := range f.plainSegments(0, h) {
			f.run(&s, seg)
		}
		return s
	}
	// Chùm: mỗi chu kỳ [kP, kP + burstN/rate1) phát ở rate1, còn lại rỗi. Ngoại suy khi trạng thái lặp.
	if f.rate1 <= 0 {
		return s
	}
	on := f.burstN / f.rate1
	if on > f.period {
		on = f.period
	}
	end := math.Min(f.tend, h)
	nPer := math.Floor(end / f.period)
	var prevQ = -1.0
	var k float64
	for k = 0; k < nPer; k++ {
		start := k * f.period
		before := s
		f.run(&s, segment{start, start + on, f.rate1})
		f.run(&s, segment{start + on, start + f.period, 0})
		if len(f.outages) == 0 && k >= 2 && math.Abs(s.q-prevQ) < 1e-9 && math.Abs(s.q-before.q) < 1e-9 {
			// trạng thái lặp: cộng phần còn lại
			rem := nPer - k - 1
			if rem > 0 {
				s.a.addScaled(before.a, s.a, rem, f.period)
				s.t += rem * f.period
			}
			k = nPer
			break
		}
		prevQ = s.q
		if k > 1e6 {
			break
		}
	}
	start := s.t
	if start < end {
		on2 := math.Min(on, end-start)
		f.run(&s, segment{start, start + on2, f.rate1})
		if end > start+on2 {
			f.run(&s, segment{start + on2, end, 0})
		}
	}
	if h > s.t {
		f.run(&s, segment{s.t, h, 0})
	}
	return s
}
