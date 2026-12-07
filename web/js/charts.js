// Biểu đồ SVG tự vẽ (06 §3.3, ADR-011: không thư viện ngoài). Sinh chuỗi SVG đã escape, không phụ thuộc DOM.
//
// Quy ước: một trục y mỗi hình (không hai trục y); màu theo thực thể cố định (chiều p1 → p2 luôn màu 1, p2 → p1 màu 2);
// đường 2 px, điểm ≥ 8 px; mỗi điểm có <title> làm tooltip và vùng bấm lớn hơn điểm; chú giải luôn có khi ≥ 2 dãy.

export const SERIES = ['#257de0', '#f47230', '#00b894', '#f2a600', '#ee7fac', '#008a17', '#6a4ce2', '#ec4647'];
export const DIR_COLOR = { p1_to_p2: SERIES[0], p2_to_p1: SERIES[1] };

export function esc(s) {
  return String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);
}

/** Bước chia trục "đẹp" (1, 2, 2,5, 5 × 10^n). */
export function niceTicks(min, max, count = 5) {
  if (!Number.isFinite(min) || !Number.isFinite(max)) return [0, 1];
  if (min === max) {
    const d = Math.abs(min) || 1;
    min -= d / 2;
    max += d / 2;
  }
  const raw = (max - min) / count;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) || 10 * mag;
  const start = Math.floor(min / step) * step;
  const ticks = [];
  for (let v = start; v <= max + step * 1e-9; v += step) ticks.push(Number(v.toPrecision(12)));
  if (ticks[ticks.length - 1] < max) ticks.push(Number((ticks[ticks.length - 1] + step).toPrecision(12)));
  return ticks;
}

function fmtTick(v) {
  const a = Math.abs(v);
  let s;
  if (a >= 1e9) s = (v / 1e9).toPrecision(3) + 'G';
  else if (a >= 1e6) s = (v / 1e6).toPrecision(3) + 'M';
  else if (a >= 1e4) s = (v / 1e3).toPrecision(3) + 'k';
  else s = String(Number(v.toPrecision(6)));
  return s.replace(/\.0+([A-Za-z]*)$/, '$1').replace(/(\.\d*?)0+([A-Za-z]*)$/, '$1$2').replace('.', ',');
}

/**
 * Biểu đồ đường.
 * opts: {title, xLabel, yLabel, xType: 'linear'|'category', categories, series: [{name, color, points: [{x, y, lo, hi, tip}]}],
 *        yMin, yMax, refLines: [{y, label}], width, height, band (vẽ vùng lo–hi), empty}
 */
export function lineChart(opts) {
  const W = opts.width || 640;
  const H = opts.height || 300;
  const m = { l: 64, r: 16, t: opts.title ? 30 : 12, b: 46 };
  const series = (opts.series || []).filter((s) => s.points && s.points.length);
  const allPts = series.flatMap((s) => s.points.filter((p) => p.y !== null && p.y !== undefined && Number.isFinite(p.y)));
  const head = `<svg class="chart" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(opts.title || opts.yLabel || 'biểu đồ')}" xmlns="http://www.w3.org/2000/svg">`;
  const title = opts.title ? `<text class="ch-title" x="${m.l}" y="18">${esc(opts.title)}</text>` : '';
  if (!allPts.length) {
    return `${head}${title}<text class="ch-empty" x="${W / 2}" y="${H / 2}" text-anchor="middle">${esc(opts.empty || 'Chưa có số liệu')}</text></svg>`;
  }
  const cat = opts.xType === 'category';
  const cats = cat ? opts.categories || [...new Set(allPts.map((p) => p.x))] : null;
  const xs = allPts.map((p) => p.x);
  let ys = allPts.flatMap((p) => [p.y, p.lo, p.hi]).filter((v) => v !== null && v !== undefined && Number.isFinite(v));
  for (const r of opts.refLines || []) ys.push(r.y);
  let yMin = opts.yMin !== undefined ? opts.yMin : Math.min(...ys);
  let yMax = opts.yMax !== undefined ? opts.yMax : Math.max(...ys);
  if (opts.yMin === undefined && yMin > 0 && yMin < yMax * 0.5) yMin = 0;
  const yt = niceTicks(yMin, yMax);
  yMin = opts.yMin !== undefined ? opts.yMin : yt[0];
  yMax = opts.yMax !== undefined ? opts.yMax : yt[yt.length - 1];
  const yTicks = yt.filter((v) => v >= yMin - 1e-9 && v <= yMax + 1e-9);
  const pw = W - m.l - m.r;
  const ph = H - m.t - m.b;
  let X;
  let xTicks;
  if (cat) {
    const step = pw / Math.max(cats.length, 1);
    X = (v) => m.l + step * (cats.indexOf(v) + 0.5);
    xTicks = cats;
  } else {
    let x0 = Math.min(...xs);
    let x1 = Math.max(...xs);
    const xt = niceTicks(x0, x1);
    x0 = xt[0];
    x1 = xt[xt.length - 1];
    X = (v) => m.l + ((v - x0) / (x1 - x0 || 1)) * pw;
    xTicks = xt;
  }
  const Y = (v) => m.t + ph - ((v - yMin) / (yMax - yMin || 1)) * ph;
  const out = [head, title];
  // lưới + trục
  for (const t of yTicks) {
    out.push(`<line class="ch-grid" x1="${m.l}" x2="${W - m.r}" y1="${Y(t).toFixed(1)}" y2="${Y(t).toFixed(1)}"/>`);
    out.push(`<text class="ch-tick" x="${m.l - 6}" y="${(Y(t) + 4).toFixed(1)}" text-anchor="end">${esc(fmtTick(t))}</text>`);
  }
  const every = Math.ceil(xTicks.length / Math.max(1, Math.floor(pw / 48)));
  xTicks.forEach((t, i) => {
    if (i % every) return;
    out.push(`<text class="ch-tick" x="${X(t).toFixed(1)}" y="${H - m.b + 16}" text-anchor="middle">${esc(cat ? t : fmtTick(t))}</text>`);
  });
  out.push(`<line class="ch-axis" x1="${m.l}" x2="${W - m.r}" y1="${m.t + ph}" y2="${m.t + ph}"/>`);
  if (opts.xLabel) out.push(`<text class="ch-label" x="${m.l + pw / 2}" y="${H - 8}" text-anchor="middle">${esc(opts.xLabel)}</text>`);
  if (opts.yLabel) out.push(`<text class="ch-label" transform="translate(14 ${m.t + ph / 2}) rotate(-90)" text-anchor="middle">${esc(opts.yLabel)}</text>`);
  for (const r of opts.refLines || []) {
    out.push(`<line class="ch-ref" x1="${m.l}" x2="${W - m.r}" y1="${Y(r.y).toFixed(1)}" y2="${Y(r.y).toFixed(1)}"/>`);
    if (r.label) out.push(`<text class="ch-reflabel" x="${W - m.r - 4}" y="${(Y(r.y) - 5).toFixed(1)}" text-anchor="end">${esc(r.label)}</text>`);
  }
  // dãy số liệu
  series.forEach((s, si) => {
    const color = s.color || SERIES[si % SERIES.length];
    const pts = s.points.filter((p) => p.y !== null && p.y !== undefined && Number.isFinite(p.y)).sort((a, b) => (cat ? 0 : a.x - b.x));
    if (opts.band) {
      const bp = pts.filter((p) => Number.isFinite(p.lo) && Number.isFinite(p.hi));
      if (bp.length > 1) {
        const top = bp.map((p) => `${X(p.x).toFixed(1)},${Y(p.hi).toFixed(1)}`);
        const bot = bp.slice().reverse().map((p) => `${X(p.x).toFixed(1)},${Y(p.lo).toFixed(1)}`);
        out.push(`<polygon class="ch-band" fill="${color}" points="${top.concat(bot).join(' ')}"/>`);
      }
    }
    if (pts.length > 1) {
      out.push(`<polyline class="ch-line" stroke="${color}" points="${pts.map((p) => `${X(p.x).toFixed(1)},${Y(p.y).toFixed(1)}`).join(' ')}"/>`);
    }
    for (const p of pts) {
      const cx = X(p.x).toFixed(1);
      const cy = Y(p.y).toFixed(1);
      const tip = p.tip || `${s.name}: ${fmtTick(p.y)}`;
      out.push(`<g class="ch-pt"><title>${esc(tip)}</title><circle class="ch-hit" cx="${cx}" cy="${cy}" r="10"/>` +
        `<circle class="ch-dot" cx="${cx}" cy="${cy}" r="4" fill="${color}"/></g>`);
    }
  });
  out.push('</svg>');
  return out.join('');
}

/** Chú giải (HTML) cho các dãy. */
export function legend(series) {
  if (!series || series.length < 2) return '';
  return `<div class="legend">${series
    .map((s, i) => `<span class="lg-item"><span class="lg-sw" data-c="${Math.max(0, SERIES.indexOf(s.color || SERIES[i % SERIES.length]))}"></span>${esc(s.name)}</span>`)
    .join('')}</div>`;
}

/**
 * Histogram latency 62 bin (06 §2): bin k (1…62) phủ [offset + (k-1)·bin_ns, offset + k·bin_ns).
 * opts: {title, color, offset_ns, bin_ns, bins, underflow, overflow, width, height}
 */
export function histogram(opts) {
  const W = opts.width || 640;
  const H = opts.height || 240;
  const m = { l: 64, r: 16, t: opts.title ? 30 : 12, b: 46 };
  const bins = opts.bins || [];
  const all = [opts.underflow || 0, ...bins, opts.overflow || 0];
  const head = `<svg class="chart" viewBox="0 0 ${W} ${H}" role="img" aria-label="${esc(opts.title || 'histogram')}" xmlns="http://www.w3.org/2000/svg">`;
  const title = opts.title ? `<text class="ch-title" x="${m.l}" y="18">${esc(opts.title)}</text>` : '';
  const maxV = Math.max(...all, 0);
  if (!bins.length || maxV === 0) {
    return `${head}${title}<text class="ch-empty" x="${W / 2}" y="${H / 2}" text-anchor="middle">Không có mẫu latency</text></svg>`;
  }
  const pw = W - m.l - m.r;
  const ph = H - m.t - m.b;
  const n = all.length;
  const bw = pw / n;
  const yt = niceTicks(0, maxV, 4);
  const yMax = yt[yt.length - 1];
  const Y = (v) => m.t + ph - (v / yMax) * ph;
  const out = [head, title];
  for (const t of yt) {
    out.push(`<line class="ch-grid" x1="${m.l}" x2="${W - m.r}" y1="${Y(t).toFixed(1)}" y2="${Y(t).toFixed(1)}"/>`);
    out.push(`<text class="ch-tick" x="${m.l - 6}" y="${(Y(t) + 4).toFixed(1)}" text-anchor="end">${esc(fmtTick(t))}</text>`);
  }
  const off = opts.offset_ns || 0;
  const bn = opts.bin_ns || 1;
  all.forEach((v, i) => {
    let lbl;
    if (i === 0) lbl = `< ${fmtTick(off)} ns`;
    else if (i === n - 1) lbl = `≥ ${fmtTick(off + bins.length * bn)} ns`;
    else lbl = `${fmtTick(off + (i - 1) * bn)}–${fmtTick(off + i * bn)} ns`;
    const x = m.l + i * bw;
    const y = Y(v);
    const hgt = m.t + ph - y;
    const cls = i === 0 || i === n - 1 ? 'ch-bar edge' : 'ch-bar';
    out.push(`<g class="ch-pt"><title>${esc(`${lbl}: ${v} gói`)}</title><rect class="ch-hit" x="${x.toFixed(1)}" y="${m.t}" width="${bw.toFixed(1)}" height="${ph}"/>` +
      (v > 0 ? `<rect class="${cls}" fill="${opts.color || SERIES[0]}" x="${(x + 1).toFixed(1)}" y="${y.toFixed(1)}" width="${Math.max(bw - 2, 1).toFixed(1)}" height="${Math.max(hgt, 1).toFixed(1)}" rx="1"/>` : '') +
      '</g>');
  });
  out.push(`<line class="ch-axis" x1="${m.l}" x2="${W - m.r}" y1="${m.t + ph}" y2="${m.t + ph}"/>`);
  out.push(`<text class="ch-tick" x="${m.l}" y="${H - m.b + 16}" text-anchor="start">${esc(fmtTick(off))} ns</text>`);
  out.push(`<text class="ch-tick" x="${W - m.r}" y="${H - m.b + 16}" text-anchor="end">${esc(fmtTick(off + bins.length * bn))} ns</text>`);
  out.push(`<text class="ch-label" x="${m.l + pw / 2}" y="${H - 8}" text-anchor="middle">Latency (ns), cột đầu/cuối: dưới/trên khoảng đo</text>`);
  out.push(`<text class="ch-label" transform="translate(14 ${m.t + ph / 2}) rotate(-90)" text-anchor="middle">Số gói</text>`);
  out.push('</svg>');
  return out.join('');
}
