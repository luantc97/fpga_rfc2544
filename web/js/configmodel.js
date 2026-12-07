// Mô hình cấu hình bài đo (C5, schema/test_config.schema.json; mặc định theo docs/05 §1).
// Không phụ thuộc DOM. Web không tự kiểm hợp lệ thay daemon: mọi lỗi lấy từ POST /tests/validate; ở đây chỉ chuyển giữa
// form và JSON cho đúng kiểu.

export const MODE_LIST = ['throughput', 'latency', 'frame_loss', 'back_to_back', 'recovery', 'reset', 'burst'];

/** Bộ khung RFC 2544 (05 §1.1); IPv6 dùng 82 thay 64. */
export function rfcFrameSizes(ipVersion) {
  return [ipVersion === 6 ? 82 : 64, 128, 256, 512, 1024, 1280, 1518];
}

/** Mặc định các trường chung theo profile (05 §1.1). */
export function commonDefaults(profile) {
  const rfc = profile === 'rfc2544';
  return {
    trial_s: rfc ? 60 : 30,
    loss_max_pct: 0,
    learn_wait_s: rfc ? 2 : 0,
    settle_s: rfc ? 5 : 0,
    broadcast_pct: 0,
    rate: { start: 10, step: 10, max: 100, step_fine: null },
  };
}

/** Mặc định khối riêng từng mode (05 §1.2). */
export function modeDefaults(mode, profile) {
  switch (mode) {
    case 'throughput':
      return { search: profile === 'rfc2544' ? 'binary' : 'linear', resolution_pct: 0.1, search_trial_s: null };
    case 'latency':
      return { rate_from: 'throughput', rate_pct: null, repeats: 20, latency_s: 120, dut_type: 'store_and_forward' };
    case 'frame_loss':
      return {};
    case 'back_to_back':
      return { b2b_max_s: 2, repeats: 50, resolution_frames: null };
    case 'recovery':
      return { throughput_pct: null, overload_s: 60, recover_s: 30, repeats: 5 };
    case 'reset':
      return { throughput_pct: null, reset_types: ['hardware', 'software', 'power'], reset_timeout_s: 300, stable_s: 5 };
    case 'burst':
      return { burst_sizes: [16, 64, 256, 1024], burst_max_period_us: 1000, resolution_pct: 1 };
    default:
      return {};
  }
}

/** Cấu hình mới với mặc định của profile và mode. */
export function newConfig(profile = 'basic', mode = 'throughput') {
  const c = {
    name: '',
    profile,
    mode,
    ip_version: 4,
    direction: 'bidir',
    frame_sizes: rfcFrameSizes(4),
    ...commonDefaults(profile),
  };
  c.throughput = modeDefaults('throughput', profile);
  if (mode !== 'throughput' && mode !== 'frame_loss') c[mode] = modeDefaults(mode, profile);
  return c;
}

/** Những mode cần đo throughput trước (dùng khối throughput). */
export function needsThroughput(cfg) {
  const m = cfg.mode || 'throughput';
  if (m === 'throughput') return true;
  if (m === 'latency') return ((cfg.latency || {}).rate_from || 'throughput') === 'throughput';
  if (m === 'recovery' || m === 'reset') {
    const v = (cfg[m] || {}).throughput_pct;
    return v === null || v === undefined;
  }
  return false;
}

/** "64, 128 512" → [64, 128, 512]; trả {values, bad} với bad là các mảnh không phải số nguyên. */
export function parseIntList(s) {
  const values = [];
  const bad = [];
  for (const part of String(s || '').split(/[\s,;]+/).filter(Boolean)) {
    if (/^\d+$/.test(part)) values.push(Number(part));
    else bad.push(part);
  }
  return { values, bad };
}

export function formatIntList(a) {
  return Array.isArray(a) ? a.join(', ') : '';
}

/** Ô nhập số → số hoặc null (ô trống). Chuỗi không phải số giữ nguyên để daemon báo lỗi đúng trường. */
export function parseNum(s) {
  const t = String(s ?? '').trim().replace(',', '.');
  if (t === '') return null;
  const n = Number(t);
  return Number.isFinite(n) ? n : t;
}

/**
 * Làm sạch cấu hình trước khi gửi: bỏ khối của mode khác (giữ throughput khi cần đo trước), bỏ trường null không được
 * phép null, bỏ ip_sizes/frame_sizes rỗng.
 */
export function cleanConfig(cfg) {
  const out = {};
  const keep = new Set(['name', 'profile', 'mode', 'ip_version', 'direction', 'ip_sizes', 'frame_sizes', 'rate', 'trial_s',
    'loss_max_pct', 'learn_wait_s', 'settle_s', 'broadcast_pct']);
  for (const k of keep) {
    if (cfg[k] === undefined || cfg[k] === null || cfg[k] === '') continue;
    if (Array.isArray(cfg[k]) && cfg[k].length === 0) continue;
    out[k] = cfg[k];
  }
  if (out.rate) {
    const r = {};
    for (const [k, v] of Object.entries(out.rate)) {
      if (v === null && k !== 'step_fine') continue;
      if (v === undefined || v === '') continue;
      r[k] = v;
    }
    out.rate = r;
  }
  const mode = cfg.mode || 'throughput';
  const nullable = {
    latency: ['rate_pct'],
    back_to_back: ['resolution_frames'],
    recovery: ['throughput_pct'],
    reset: ['throughput_pct'],
    throughput: [],
    burst: [],
  };
  const block = (name) => {
    const src = cfg[name] || {};
    const b = {};
    for (const [k, v] of Object.entries(src)) {
      if (v === undefined || v === '') continue;
      if (v === null && !(nullable[name] || []).includes(k)) continue;
      b[k] = v;
    }
    return b;
  };
  if (needsThroughput(cfg) && cfg.throughput) out.throughput = block('throughput');
  if (mode !== 'throughput' && mode !== 'frame_loss' && cfg[mode]) out[mode] = block(mode);
  if (mode === 'frame_loss') out.frame_loss = {};
  return out;
}

/** Tách phần config từ file đã lưu hoặc nhận cấu hình trần. */
export function unwrapSaved(doc) {
  if (doc && doc.kind === 'tput_test_config' && doc.config) return doc.config;
  return doc;
}

/**
 * Chuẩn hóa đường dẫn lỗi (JSON Pointer) về đường dẫn trong cấu hình: bỏ tiền tố /config, bỏ chỉ số phần tử mảng cuối
 * (lỗi /ip_sizes/2 gắn vào ô ip_sizes).
 */
export function fieldKey(path) {
  let p = String(path || '');
  // Dạng chấm ("rate.start", "ip_sizes[2]") mà engine có thể trả: đổi về JSON Pointer (C4 v1.1 quy định JSON Pointer).
  if (p && !p.startsWith('/')) p = '/' + p.replace(/\[(\d+)\]/g, '.$1').split('.').filter(Boolean).join('/');
  if (p.startsWith('/config/')) p = p.slice(7);
  else if (p === '/config') p = '';
  p = p.replace(/\/\d+$/, '');
  return p || '/';
}

/** Gom lỗi theo fieldKey: {"/rate/start": ["…"], …}. */
export function groupErrors(errors) {
  const m = {};
  for (const e of errors || []) {
    const k = fieldKey(e.path);
    (m[k] = m[k] || []).push(e.message);
  }
  return m;
}

/** Đọc giá trị theo JSON Pointer đơn giản (không có ~0/~1 trong tên trường của C5). */
export function getPath(obj, path) {
  return String(path).split('/').filter(Boolean).reduce((o, k) => (o == null ? undefined : o[k]), obj);
}

/** Đặt giá trị theo JSON Pointer, tạo object trung gian khi thiếu. */
export function setPath(obj, path, value) {
  const keys = String(path).split('/').filter(Boolean);
  let o = obj;
  for (const k of keys.slice(0, -1)) {
    if (o[k] === null || typeof o[k] !== 'object') o[k] = {};
    o = o[k];
  }
  o[keys[keys.length - 1]] = value;
  return obj;
}

/** Bản sao sâu (cấu hình là JSON thuần). */
export function clone(o) {
  return JSON.parse(JSON.stringify(o));
}

/** Bổ sung mặc định khi mở một cấu hình thiếu trường (để form có đủ ô), không ghi đè giá trị có sẵn. */
export function withDefaults(cfg) {
  const c = clone(cfg || {});
  c.profile = c.profile || 'basic';
  c.mode = c.mode || 'throughput';
  c.ip_version = c.ip_version || 4;
  c.direction = c.direction || 'bidir';
  const d = commonDefaults(c.profile);
  for (const k of ['trial_s', 'loss_max_pct', 'learn_wait_s', 'settle_s', 'broadcast_pct']) if (c[k] === undefined) c[k] = d[k];
  c.rate = { ...d.rate, ...(c.rate || {}) };
  if (!c.ip_sizes && !c.frame_sizes) c.frame_sizes = rfcFrameSizes(c.ip_version);
  c.throughput = { ...modeDefaults('throughput', c.profile), ...(c.throughput || {}) };
  if (c.mode !== 'throughput' && c.mode !== 'frame_loss') c[c.mode] = { ...modeDefaults(c.mode, c.profile), ...(c[c.mode] || {}) };
  return c;
}
