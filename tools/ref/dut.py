"""Mô hình DUT tất định, trùng từng phép tính nguyên với sw/internal/engine/fakehw (Compute).

Mọi tốc độ là số nguyên đơn vị 0,001 % ("milli"). Không dùng thư viện ngoài.
"""


def cap(dm, ip_size):
    return dm.get("cap_by_size", {}).get(str(ip_size), dm.get("cap_milli", 0))


def compute(model, dm, ip_size, rate, dur_ms, pkt_limit=0, bcast_n=0, burst_n=0, burst_period_ns=0):
    """Trả dict tx_pkts, bcast_tx, lost, rx_extra, pause, anomaly cho một chiều (xem fakehw.Compute)."""
    wire_bits = (ip_size + 38) * 8
    line = model["line_rate_mbps"]
    F = line * rate * dur_ms // (100 * wire_bits)
    eff = rate
    lost = 0
    cp = cap(dm, ip_size)
    buf = dm.get("buffer_frames", 0)
    if burst_n > 0 and burst_period_ns > 0:
        dur_ns = dur_ms * 1000000
        periods = (dur_ns + burst_period_ns - 1) // burst_period_ns
        fb = periods * burst_n
        if fb < F:
            F = fb
        bt = (burst_n * wire_bits * 1000 + line - 1) // line
        eff = min(bt * 100000 // burst_period_ns, 100000)
        per = 0
        if cp < 100000:
            x = burst_n * (100000 - cp) // 100000 - buf
            if x > 0:
                per = x
        if per > 0:
            lost += per * periods
    bc = F // (bcast_n + 1) if bcast_n > 0 else 0
    tx = F - bc
    if pkt_limit > 0 and tx > pkt_limit:
        tx = pkt_limit
    if pkt_limit > 0 and burst_n == 0 and rate == 100000:
        if cp < 100000:
            x = tx * (100000 - cp) // 100000 - buf
            if x > 0:
                lost = x
    elif eff > cp and rate not in dm.get("extra_pass", []):
        lost += tx - tx * cp // eff
    if lost > tx:
        lost = tx
    anomaly = rate in dm.get("anomaly_at", [])
    rx_extra = 0
    if anomaly:
        rx_extra, lost = 3, 0
    return {"tx_pkts": tx, "bcast_tx": bc, "lost": lost, "rx_extra": rx_extra,
            "pause": 1 if dm.get("pause") else 0, "anomaly": anomaly}
