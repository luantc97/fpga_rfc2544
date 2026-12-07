// Định dạng số, thời gian và nhãn tiếng Việt. Không phụ thuộc DOM (test được bằng node --test).

const nfCache = new Map();
function nf(digits) {
  if (!nfCache.has(digits)) {
    nfCache.set(digits, new Intl.NumberFormat('vi-VN', { maximumFractionDigits: digits, minimumFractionDigits: 0 }));
  }
  return nfCache.get(digits);
}

/** Số theo kiểu Việt Nam (dấu phẩy thập phân). null/undefined/NaN → "—". */
export function num(v, digits = 3) {
  if (v === null || v === undefined || v === '' || Number.isNaN(Number(v))) return '—';
  return nf(digits).format(Number(v));
}

export function pct(v, digits = 3) {
  const s = num(v, digits);
  return s === '—' ? s : s + ' %';
}

/** Số lớn có đơn vị gọn: 12 345 678 → "12,35 M". */
export function big(v) {
  if (v === null || v === undefined) return '—';
  const a = Math.abs(v);
  if (a >= 1e9) return num(v / 1e9, 2) + ' G';
  if (a >= 1e6) return num(v / 1e6, 2) + ' M';
  if (a >= 1e4) return num(v / 1e3, 1) + ' k';
  return num(v, 0);
}

/** Nano giây → chuỗi có đơn vị phù hợp. */
export function ns(v) {
  if (v === null || v === undefined) return '—';
  const a = Math.abs(v);
  if (a >= 1e9) return num(v / 1e9, 3) + ' s';
  if (a >= 1e6) return num(v / 1e6, 3) + ' ms';
  if (a >= 1e3) return num(v / 1e3, 3) + ' µs';
  return num(v, 1) + ' ns';
}

/** Giây → "1 giờ 02 phút", "3 phút 05 giây", "12 giây". */
export function duration(s) {
  if (s === null || s === undefined || Number.isNaN(Number(s))) return '—';
  s = Math.max(0, Math.round(Number(s)));
  const hh = Math.floor(s / 3600);
  const mm = Math.floor((s % 3600) / 60);
  const ss = s % 60;
  const p2 = (x) => String(x).padStart(2, '0');
  if (hh > 0) return `${hh} giờ ${p2(mm)} phút`;
  if (mm > 0) return `${mm} phút ${p2(ss)} giây`;
  return `${ss} giây`;
}

/** Thời điểm RFC 3339 → giờ địa phương của trình duyệt. */
export function time(t) {
  if (!t) return '—';
  const d = new Date(t);
  if (Number.isNaN(d.getTime())) return String(t);
  return d.toLocaleString('vi-VN', { hour12: false });
}

export function mbps(v) {
  if (v === null || v === undefined) return '—';
  if (Math.abs(v) >= 1000) return num(v / 1000, 3) + ' Gb/s';
  return num(v, 3) + ' Mb/s';
}

export const MODES = {
  throughput: 'Throughput',
  latency: 'Latency',
  frame_loss: 'Frame loss',
  back_to_back: 'Back-to-back',
  recovery: 'System recovery',
  reset: 'Reset',
  burst: 'Chùm (burst)',
};
export const MODE_REF = {
  throughput: 'RFC 2544 §26.1',
  latency: 'RFC 2544 §26.2',
  frame_loss: 'RFC 2544 §26.3',
  back_to_back: 'RFC 2544 §26.4',
  recovery: 'RFC 2544 §26.5',
  reset: 'RFC 2544 §26.6',
  burst: 'RFC 2544 §21',
};

export const TEST_STATUS = {
  running: 'Đang chạy',
  waiting_operator: 'Chờ người vận hành',
  completed: 'Hoàn tất',
  aborted: 'Đã dừng',
  error: 'Lỗi',
};

export const VERDICT = {
  ok: 'Đạt',
  at_max: 'Đạt mức tối đa',
  below_start: 'Rớt ngay mức đầu',
  no_path: 'Không có đường đi',
  mtu_exceeded: 'Vượt MTU',
  invalid: 'Không hợp lệ',
  not_measured: 'Không đo',
  // khối theo mode
  not_applicable: 'Không áp dụng',
  not_overloaded: 'Không quá tải được',
  no_recovery: 'Không hồi phục',
  reset_not_observed: 'Không thấy reset',
  skipped: 'Bỏ qua',
  line_rate: 'Chạy được line rate',
  not_found: 'Không tìm thấy',
};

export const FLAGS = {
  non_monotonic: 'không đơn điệu',
  anomaly: 'bất thường',
  pause_seen: 'có khung PAUSE',
  neighbor_changed: 'MAC next-hop đổi',
  unstable: 'không ổn định',
  mac_limited: 'giới hạn bởi MAC',
  reorder_seen: 'có đảo gói',
  operator_timeout: 'hết giờ chờ người vận hành',
};

export const PHASES = {
  probe: 'thăm dò', coarse: 'thô', fine: 'mịn', search: 'tìm', verify: 'kiểm lại', latency: 'latency',
  frame_loss: 'frame loss', back_to_back: 'back-to-back', recovery: 'recovery', reset: 'reset', burst: 'chùm',
};

export const DIRS = { p1_to_p2: 'p1 → p2', p2_to_p1: 'p2 → p1', bidir: 'Hai chiều' };

export const SPEED_SOURCE = {
  eeprom: 'đọc EEPROM module',
  probe: 'tự thử',
  manual: 'đặt tay',
  fixed: 'cố định',
  '': '—',
};

export const RESET_TYPES = { hardware: 'Reset phần cứng', software: 'Reset phần mềm', power: 'Tắt/bật nguồn' };

export const ROLES = { viewer: 'Xem', operator: 'Vận hành', admin: 'Quản trị' };

export function speedLabel(s) {
  return { '1g': '1 Gb/s', '10g': '10 Gb/s', '40g': '40 Gb/s', auto: 'Tự nhận' }[s] || (s ? s : '—');
}

export function label(map, k) {
  return k in map ? map[k] : String(k ?? '—');
}

/** Tên file an toàn từ một chuỗi tùy ý. */
export function safeFileName(s, fallback = 'tput') {
  const t = String(s || '').normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/đ/g, 'd').replace(/Đ/g, 'D')
    .replace(/[^A-Za-z0-9._-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 64);
  return t || fallback;
}
