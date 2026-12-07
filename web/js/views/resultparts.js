// Phần hiển thị kết quả dùng chung cho Đang chạy, Kết quả, Báo cáo. Chỉ hiển thị số daemon đã tính (06 §6.2: web không
// tự tính lại kết luận); biểu đồ chỉ vẽ lại các trường có sẵn trong result.json (C5).

import { h, table } from '../dom.js';
import { lineChart, histogram, legend, DIR_COLOR, SERIES } from '../charts.js';
import { big, label, mbps, ns, num, pct, DIRS, FLAGS, PHASES, RESET_TYPES, VERDICT } from '../fmt.js';

export function dirsOf(r) {
  return Object.keys((r && r.directions) || {}).sort();
}

export function sizeLabel(r) {
  return `${r.frame_size} B${r.broadcast ? ' + bcast' : ''}`;
}

export function flagsText(flags) {
  return (flags || []).map((f) => label(FLAGS, f)).join(', ');
}

export function statusPill(st) {
  const cls = { ok: 'ok', at_max: 'ok', line_rate: 'ok', invalid: 'bad', no_path: 'bad', below_start: 'warn', mtu_exceeded: 'bad',
    no_recovery: 'bad', reset_not_observed: 'warn', not_found: 'warn', not_overloaded: 'warn', skipped: 'muted', not_measured: 'muted',
    not_applicable: 'muted' }[st] || '';
  return h('span', { class: 'pill ' + cls }, label(VERDICT, st));
}

/** Bảng tóm tắt (summary của result.json). */
export function summaryTable(res) {
  const rows = res.summary || [];
  const anyThroughput = rows.some((s) => s.max_pass_pct !== null && s.max_pass_pct !== undefined);
  const cols = [
    { label: 'Khung', get: (s) => `${s.frame_size} B` },
    { label: 'Gói IP', get: (s) => `${s.ip_size} B` },
    { label: 'Chiều', get: (s) => label(DIRS, s.direction) },
    { label: 'Kết luận', get: (s) => statusPill(s.status) },
  ];
  if (anyThroughput) {
    cols.push(
      { label: 'Throughput', class: 'num', get: (s) => pct(s.max_pass_pct) },
      { label: 'L1', class: 'num', get: (s) => mbps(s.l1_mbps) },
      { label: 'IP', class: 'num', get: (s) => mbps(s.ip_mbps) },
      { label: 'Khung/s', class: 'num', get: (s) => big(s.fps) },
      { label: 'Latency TB', class: 'num', get: (s) => ns(s.lat_avg_ns_at_max) },
    );
  }
  cols.push({ label: 'Cờ', get: (s) => flagsText(s.flags) });
  return table(cols, rows, { class: 'summary', empty: 'Chưa có kết luận' });
}

/** Danh sách mọi lần thử (mỗi dòng một lần thử × chiều), mới nhất cuối. */
export function allTrials(res) {
  const out = [];
  for (const r of res.results || []) {
    for (const d of dirsOf(r)) {
      for (const t of r.directions[d].trials || []) out.push({ r, d, t });
    }
  }
  out.sort((a, b) => a.t.seq_no - b.t.seq_no || a.d.localeCompare(b.d));
  return out;
}

export function trialTable(rows, opts = {}) {
  const lat = (t) => t.latency_ns && (t.latency_ns.calibrated || t.latency_ns.raw);
  return table([
    { label: '#', class: 'num', get: (x) => x.t.seq_no },
    opts.noSize ? null : { label: 'Khung', get: (x) => sizeLabel(x.r) },
    { label: 'Chiều', get: (x) => label(DIRS, x.d) },
    { label: 'Pha', get: (x) => label(PHASES, x.t.phase) },
    { label: 'Mức', class: 'num', get: (x) => pct(x.t.rate_pct) },
    { label: 'Phát', class: 'num', get: (x) => big((x.t.counters || {}).tx_pkts) },
    { label: 'Nhận tốt', class: 'num', get: (x) => big((x.t.derived || {}).rx_good) },
    { label: 'Mất', class: 'num', get: (x) => big((x.t.derived || {}).lost) },
    { label: 'Mất %', class: 'num', get: (x) => pct((x.t.derived || {}).loss_pct, 4) },
    { label: 'Latency TB', class: 'num', get: (x) => (lat(x.t) ? ns(lat(x.t).avg) : '—') },
    { label: 'Kết quả', get: (x) => trialVerdict(x.t) },
  ].filter(Boolean), rows, { class: 'trials', empty: 'Chưa có lần thử', rowClass: (x) => (x.t.counted === false ? 'uncounted' : '') });
}

function trialVerdict(t) {
  if (t.valid === false) return h('span.pill.bad', 'không hợp lệ');
  if (t.aborted) return h('span.pill.muted', 'bị dừng');
  const p = t.pass ? h('span.pill.ok', 'đạt') : h('span.pill.bad', 'rớt');
  return t.counted === false ? h('span', p, h('small', ' (không chấm)')) : p;
}

// ---------- 4 biểu đồ chuẩn (06 §3.3) ----------

function sizes(res) {
  return (res.results || []).filter((r) => !r.broadcast);
}

/** 1a. max_pass_pct theo kích thước; 1b. Mb/s IP kèm đường line rate lý thuyết (panel riêng, không hai trục y). */
export function chartThroughput(res) {
  const rs = sizes(res);
  const dirs = [...new Set(rs.flatMap(dirsOf))];
  const cats = rs.map((r) => `${r.frame_size}`);
  const mk = (field, fmtFn) => dirs.map((d) => ({
    name: label(DIRS, d), color: DIR_COLOR[d],
    points: rs.filter((r) => r.directions[d]).map((r) => {
      const v = r.directions[d].verdict || {};
      return { x: `${r.frame_size}`, y: v[field], tip: `${label(DIRS, d)}, khung ${r.frame_size} B: ${fmtFn(v[field])}` };
    }),
  }));
  const s1 = mk('max_pass_pct', (v) => pct(v));
  const s2 = mk('ip_mbps', (v) => mbps(v));
  const theory = { name: 'Lý thuyết (line rate)', color: SERIES[2],
    points: rs.map((r) => ({ x: `${r.frame_size}`, y: r.theory ? r.theory.max_ip_mbps : null, tip: `Tối đa lý thuyết, khung ${r.frame_size} B: ${mbps(r.theory && r.theory.max_ip_mbps)}` })) };
  const has = s1.some((s) => s.points.some((p) => p.y !== null && p.y !== undefined));
  if (!has) return null;
  return h('div.chart-box',
    h('div', { html: lineChart({ title: 'Throughput theo kích thước khung', xType: 'category', categories: cats, series: s1,
      xLabel: 'Kích thước khung (byte)', yLabel: '% line rate', yMin: 0, yMax: 100 }) }),
    h('div', { html: legend(s1) }),
    h('div', { html: lineChart({ title: 'Mb/s IP tại throughput', xType: 'category', categories: cats, series: [...s2, theory],
      xLabel: 'Kích thước khung (byte)', yLabel: 'Mb/s IP', yMin: 0 }) }),
    h('div', { html: legend([...s2, theory]) }));
}

/** 2. loss_pct theo rate_pct, mỗi kích thước một đường, mỗi chiều một hình. Tối đa 8 kích thước một hình. */
export function chartLoss(res) {
  const rs = sizes(res);
  const dirs = [...new Set(rs.flatMap(dirsOf))];
  const boxes = [];
  for (const d of dirs) {
    const series = rs.slice(0, 8).map((r, i) => {
      const trials = ((r.directions[d] || {}).trials || []).filter((t) => t.valid !== false && t.phase !== 'probe' && t.derived);
      const byRate = new Map();
      for (const t of trials) byRate.set(t.rate_pct, t); // lần sau cùng ở mỗi mức
      return { name: `${r.frame_size} B`, color: SERIES[i],
        points: [...byRate.values()].map((t) => ({ x: t.rate_pct, y: t.derived.loss_pct, tip: `${r.frame_size} B, mức ${pct(t.rate_pct)}: mất ${pct(t.derived.loss_pct, 4)}` })) };
    }).filter((s) => s.points.length);
    if (!series.length) continue;
    boxes.push(h('div.chart-box',
      h('div', { html: lineChart({ title: `Tỉ lệ mất gói theo mức tải — ${label(DIRS, d)}`, series, xLabel: 'Mức tải (% line rate)', yLabel: 'Mất gói (%)', yMin: 0 }) }),
      h('div', { html: legend(series) }),
      rs.length > 8 ? h('p.muted', 'Chỉ vẽ 8 kích thước đầu; xem bảng lần thử cho các kích thước còn lại.') : null));
  }
  return boxes.length ? h('div', boxes) : null;
}

/** 3. Latency trung bình (vùng min–max) theo rate_pct, mỗi chiều một đường, cho từng kích thước được chọn. */
export function chartLatency(res, ipSize) {
  const r = (res.results || []).find((x) => x.ip_size === ipSize && !x.broadcast) || sizes(res)[0];
  if (!r) return null;
  const series = dirsOf(r).map((d) => {
    const byRate = new Map();
    for (const t of r.directions[d].trials || []) {
      const l = t.latency_ns && (t.latency_ns.calibrated || t.latency_ns.raw);
      if (t.valid === false || !l || !l.avg) continue;
      byRate.set(t.rate_pct, { x: t.rate_pct, y: l.avg, lo: l.min, hi: l.max,
        tip: `${label(DIRS, d)}, mức ${pct(t.rate_pct)}: TB ${ns(l.avg)} (min ${ns(l.min)}, max ${ns(l.max)})` });
    }
    return { name: label(DIRS, d), color: DIR_COLOR[d], points: [...byRate.values()] };
  }).filter((s) => s.points.length);
  if (!series.length) return null;
  return h('div.chart-box',
    h('div', { html: lineChart({ title: `Latency theo mức tải — khung ${r.frame_size} B`, series, band: true,
      xLabel: 'Mức tải (% line rate)', yLabel: 'Latency (ns)' }) }),
    h('div', { html: legend(series) }),
    h('p.muted', 'Đường: trung bình; vùng mờ: min–max.'));
}

/** Lần thử đạt có mức cao nhất của (kích thước, chiều), để vẽ histogram. */
export function bestTrial(r, d) {
  const ts = ((r.directions[d] || {}).trials || []).filter((t) => t.valid !== false && t.pass && t.histogram);
  ts.sort((a, b) => b.rate_pct - a.rate_pct || b.seq_no - a.seq_no);
  return ts[0] || null;
}

/** 4. Histogram latency của lần thử đạt cao nhất mỗi (kích thước, chiều). */
export function chartHistogram(r) {
  const boxes = dirsOf(r).map((d) => {
    const t = bestTrial(r, d);
    if (!t) return null;
    return h('div', { html: histogram({ ...t.histogram, color: DIR_COLOR[d],
      title: `Histogram latency — khung ${r.frame_size} B, ${label(DIRS, d)}, mức ${pct(t.rate_pct)}` }) });
  }).filter(Boolean);
  return boxes.length ? h('div.chart-box.hist', boxes) : null;
}

// ---------- khối theo mode (06 §2.1) ----------

export function modeBlock(mode, r) {
  const mr = r.mode_result;
  if (!mr) return null;
  if (mode === 'reset') {
    return h('div.mode-block',
      h('p', 'Mức tải khi reset: ', pct(mr.rate_pct)),
      table([
        { label: 'Kiểu reset', get: (x) => label(RESET_TYPES, x.type) },
        { label: 'Kết quả', get: (x) => statusPill(x.status) },
        { label: 'Thời gian reset', class: 'num', get: (x) => ns(x.reset_ns) },
        { label: 'Cờ', get: (x) => flagsText(x.flags) },
      ], mr.types || []));
  }
  const parts = Object.keys(mr).sort().map((d) => {
    const m = mr[d] || {};
    let body;
    switch (mode) {
      case 'latency':
        body = h('div',
          h('dl.kv',
            h('dt', 'Kết quả'), h('dd', statusPill(m.status || 'ok')),
            h('dt', 'Mức đo'), h('dd', pct(m.rate_pct)),
            h('dt', 'Latency (định nghĩa)'), h('dd', h('strong', ns(m.lat_avg_ns)), ' · ', m.definition === 'bit_forwarding' ? 'bit-forwarding' : 'store-and-forward'),
            h('dt', 'Bit-forwarding'), h('dd', ns(m.bit_forwarding_ns)),
            h('dt', 'Store-and-forward'), h('dd', ns(m.store_and_forward_ns))),
          table([
            { label: '#', get: (x) => x.seq_no },
            { label: 'Min', class: 'num', get: (x) => ns(x.lat_min_ns) },
            { label: 'TB', class: 'num', get: (x) => ns(x.lat_avg_ns) },
            { label: 'Max', class: 'num', get: (x) => ns(x.lat_max_ns) },
            { label: 'Jitter TB', class: 'num', get: (x) => ns(x.jit_avg_ns) },
            { label: 'Mẫu', class: 'num', get: (x) => big(x.samples) },
          ], m.repeats || []));
        break;
      case 'frame_loss':
        body = table([
          { label: 'Mức tải', class: 'num', get: (x) => pct(x.rate_pct) },
          { label: 'Mất gói', class: 'num', get: (x) => pct(x.loss_pct, 4) },
        ], m.points || []);
        break;
      case 'back_to_back':
        body = h('div',
          h('dl.kv',
            h('dt', 'Chùm TB'), h('dd', h('strong', big(m.avg_frames)), ' khung'),
            h('dt', 'Độ lệch chuẩn'), h('dd', num(m.stdev_frames, 1)),
            h('dt', 'Min / Max'), h('dd', `${big(m.min_frames)} / ${big(m.max_frames)}`),
            h('dt', 'Chạm trần'), h('dd', m.at_max ? 'có (DUT nhận hết chùm dài nhất)' : 'không'),
            m.n_max !== undefined ? [h('dt', 'N_max'), h('dd', big(m.n_max))] : null),
          table([{ label: 'Lần', get: (x, i) => i + 1 }, { label: 'Khung', class: 'num', get: (x) => big(x.frames) },
            { label: 'Số lần thử', class: 'num', get: (x) => x.trials }], m.repeats || []));
        break;
      case 'recovery':
        body = h('div',
          h('dl.kv',
            h('dt', 'Kết quả'), h('dd', statusPill(m.status)),
            h('dt', 'Thời gian hồi phục'), h('dd', h('strong', ns(m.recovery_ns))),
            h('dt', 'Throughput / quá tải'), h('dd', `${pct(m.throughput_pct)} / ${pct(m.overload_pct)}`),
            (m.flags || []).length ? [h('dt', 'Cờ'), h('dd', flagsText(m.flags))] : null),
          table([{ label: '#', get: (x) => x.seq_no }, { label: 'Kết quả', get: (x) => statusPill(x.status) },
            { label: 'Hồi phục', class: 'num', get: (x) => ns(x.recovery_ns) }, { label: 'Cờ', get: (x) => flagsText(x.flags) }], m.repeats || []));
        break;
      case 'burst':
        body = table([
          { label: 'Cỡ chùm', class: 'num', get: (x) => big(x.burst_size) },
          { label: 'Kết quả', get: (x) => statusPill(x.status) },
          { label: 'Thời gian chùm', class: 'num', get: (x) => ns(x.burst_time_ns) },
          { label: 'Chu kỳ nhỏ nhất', class: 'num', get: (x) => ns(x.min_period_ns) },
          { label: 'Khoảng nghỉ nhỏ nhất', class: 'num', get: (x) => ns(x.min_gap_ns) },
        ], m.sizes || []);
        break;
      default:
        body = h('pre', JSON.stringify(m, null, 2));
    }
    return h('div.mode-dir', h('h4', label(DIRS, d)), body);
  });
  return h('div.mode-block.cols', parts);
}

/** Biểu đồ loss theo rate cho frame_loss (từ mode_result.points), mỗi chiều một đường. */
export function chartFrameLoss(r) {
  const mr = r.mode_result;
  if (!mr) return null;
  const series = Object.keys(mr).sort().map((d) => ({ name: label(DIRS, d), color: DIR_COLOR[d],
    points: (mr[d].points || []).map((p) => ({ x: p.rate_pct, y: p.loss_pct, tip: `${label(DIRS, d)}, mức ${pct(p.rate_pct)}: mất ${pct(p.loss_pct, 4)}` })) }));
  return h('div.chart-box',
    h('div', { html: lineChart({ title: `Frame loss — khung ${r.frame_size} B`, series, xLabel: 'Mức tải (% line rate)', yLabel: 'Mất gói (%)', yMin: 0 }) }),
    h('div', { html: legend(series) }));
}
