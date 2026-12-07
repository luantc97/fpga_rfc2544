// Client REST cho /api/v1 (hợp đồng C4 v1.1, schema/openapi.yaml).
// Mọi yêu cầu gửi X-Requested-With (SEC-05); cookie phiên do trình duyệt tự gửi (HttpOnly, SameSite=Strict).

export const BASE = '/api/v1';

export class ApiError extends Error {
  constructor(status, body) {
    const e = (body && body.error) || {};
    super(e.message || `HTTP ${status}`);
    this.status = status;
    this.code = e.code || (status === 0 ? 'network' : 'http_' + status);
    this.fields = e.fields || [];
    this.retryAfter = null;
  }
}

const listeners = { unauthorized: [], password: [] };

/** Đăng ký xử lý chung: 'unauthorized' (401) và 'password' (403 password_change_required). */
export function onAuthProblem(kind, fn) {
  listeners[kind].push(fn);
}

/**
 * Gọi API. opts: {method, body (object → JSON | FormData), query, raw (trả Response), quiet (không báo 401 chung)}.
 */
export async function api(path, opts = {}) {
  const method = opts.method || (opts.body !== undefined ? 'POST' : 'GET');
  let url = BASE + path;
  if (opts.query) {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(opts.query)) if (v !== undefined && v !== null && v !== '') q.set(k, v);
    const s = q.toString();
    if (s) url += (url.includes('?') ? '&' : '?') + s;
  }
  const headers = { 'X-Requested-With': 'tput-web', Accept: 'application/json' };
  let body;
  if (opts.body instanceof FormData) body = opts.body;
  else if (opts.body !== undefined) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(opts.body);
  }
  let r;
  try {
    r = await fetch(url, { method, headers, body, credentials: 'same-origin', cache: 'no-store' });
  } catch (e) {
    const err = new ApiError(0, { error: { code: 'network', message: 'Không kết nối được máy đo: ' + e.message } });
    throw err;
  }
  if (opts.raw && r.ok) return r;
  const text = await r.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = text;
    }
  }
  if (!r.ok) {
    const err = new ApiError(r.status, data && typeof data === 'object' ? data : null);
    if (r.status === 429) err.retryAfter = Number(r.headers.get('Retry-After')) || null;
    if (!opts.quiet) {
      if (r.status === 401) listeners.unauthorized.forEach((f) => f(err));
      if (err.code === 'password_change_required') listeners.password.forEach((f) => f(err));
    }
    throw err;
  }
  if (opts.withHeaders) return { data, headers: r.headers };
  return data;
}

export const get = (p, o) => api(p, { ...o, method: 'GET' });
export const post = (p, body, o) => api(p, { ...o, method: 'POST', body: body === undefined ? {} : body });
export const put = (p, body, o) => api(p, { ...o, method: 'PUT', body });
export const del = (p, o) => api(p, { ...o, method: 'DELETE' });

/** Thông điệp lỗi tiếng Việt cho người dùng. */
export function errorText(e) {
  if (!(e instanceof ApiError)) return String(e && e.message ? e.message : e);
  const pre = {
    busy: 'Máy đang bận (có bài đo, selftest, hiệu chuẩn hoặc đang đổi mode)',
    link_down: 'Link cổng đo đang down',
    unauthorized: 'Chưa đăng nhập hoặc phiên đã hết hạn',
    forbidden: 'Tài khoản không có quyền làm việc này',
    hw_error: 'Lỗi phần cứng',
    not_found: 'Không tìm thấy',
    conflict: 'Xung đột',
    too_large: 'File hoặc dữ liệu quá lớn (tối đa 256 KB)',
    locked: 'Đăng nhập bị khóa tạm thời do sai nhiều lần',
    read_only: 'Mẫu có sẵn chỉ đọc',
    invalid_config: 'Cấu hình không hợp lệ',
    bad_request: 'Yêu cầu không hợp lệ',
    internal: 'Lỗi trong máy đo',
    network: 'Mất kết nối',
  }[e.code];
  if (pre && e.message && e.message !== pre && !e.message.startsWith('HTTP ')) return `${pre}: ${e.message}`;
  return pre || e.message;
}

/** URL tải file (dùng làm href của thẻ a, cookie đi kèm). */
export function fileUrl(path) {
  return BASE + path;
}
