// Tiện ích DOM nhỏ: tạo phần tử, thông báo nổi, hộp thoại.
// CSP của tputd chặn style nội tuyến và script nội tuyến, nên không dùng thuộc tính style="..." hay onclick="...".

/**
 * h('div.card#id', {onclick, class, ...}, ...children) tạo phần tử.
 * children: chuỗi (thành text node), Node, mảng, null/false (bỏ qua).
 */
export function h(tag, attrs, ...children) {
  const m = /^([a-z0-9]+)((?:[.#][\w-]+)*)$/i.exec(tag);
  const el = document.createElement(m ? m[1] : tag);
  if (m && m[2]) {
    for (const part of m[2].match(/[.#][\w-]+/g)) {
      if (part[0] === '.') el.classList.add(part.slice(1));
      else el.id = part.slice(1);
    }
  }
  if (attrs && (typeof attrs !== 'object' || attrs instanceof Node || Array.isArray(attrs))) {
    children.unshift(attrs);
    attrs = null;
  }
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v === undefined || v === null || v === false) continue;
    if (k.startsWith('on') && typeof v === 'function') el.addEventListener(k.slice(2), v);
    else if (k === 'class') String(v).split(/\s+/).filter(Boolean).forEach((c) => el.classList.add(c));
    else if (k === 'dataset') Object.assign(el.dataset, v);
    else if (k === 'value' || k === 'checked' || k === 'disabled' || k === 'selected') el[k] = v;
    else if (k === 'html') el.innerHTML = v; // chỉ dùng cho SVG do charts.js sinh (đã escape)
    else el.setAttribute(k, v === true ? '' : String(v));
  }
  append(el, children);
  return el;
}

export function append(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c === null || c === undefined || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
  return el;
}

export function clear(el) {
  while (el.firstChild) el.removeChild(el.firstChild);
  return el;
}

/** Thông báo nổi ngắn ở góc màn hình. kind: info | ok | error */
export function toast(msg, kind = 'info', ms = 4000) {
  let box = document.getElementById('toasts');
  if (!box) {
    box = h('div#toasts', { role: 'status', 'aria-live': 'polite' });
    document.body.append(box);
  }
  const t = h('div.toast', { class: kind }, msg);
  box.append(t);
  setTimeout(() => t.remove(), ms);
  return t;
}

/**
 * Hộp thoại modal. content: Node; buttons: [{label, value, kind}].
 * Trả {el, close(v), result: Promise}. Không dùng alert/confirm của trình duyệt.
 */
export function modal(title, content, buttons = [{ label: 'Đóng', value: null }], opts = {}) {
  const back = h('div.modal-back', { role: 'dialog', 'aria-modal': 'true', 'aria-label': title });
  let resolve;
  const result = new Promise((r) => (resolve = r));
  const close = (v) => {
    back.remove();
    document.removeEventListener('keydown', onKey);
    resolve(v);
  };
  const onKey = (e) => {
    if (e.key === 'Escape' && !opts.noEscape) close(null);
  };
  document.addEventListener('keydown', onKey);
  const btns = buttons.map((b) =>
    h('button', { class: b.kind || '', type: 'button', onclick: () => (b.onClick ? b.onClick(close) : close(b.value)) }, b.label),
  );
  const box = h('div.modal', { class: opts.class || '' }, h('h2', title), h('div.modal-body', content), h('div.actions', btns));
  back.append(box);
  document.body.append(back);
  const first = box.querySelector('input,select,textarea') || btns[btns.length - 1];
  if (first) setTimeout(() => first.focus(), 0);
  return { el: back, box, close, result };
}

export async function confirmBox(title, text, okLabel = 'Đồng ý', kind = 'danger') {
  const m = modal(title, h('p', text), [
    { label: 'Hủy', value: false },
    { label: okLabel, value: true, kind },
  ]);
  return m.result;
}

export async function promptBox(title, label, value = '') {
  const input = h('input', { type: 'text', value, 'aria-label': label });
  const form = h('form', { onsubmit: (e) => { e.preventDefault(); m.close(input.value.trim()); } }, h('label', label, input));
  const m = modal(title, form, [
    { label: 'Hủy', value: null },
    { label: 'OK', kind: 'primary', onClick: (close) => close(input.value.trim()) },
  ]);
  return m.result;
}

/** Bảng từ danh sách cột {key|get, label, class}. */
export function table(cols, rows, opts = {}) {
  return h('div.table-wrap',
    h('table', { class: opts.class || '' },
      h('thead', h('tr', cols.map((c) => h('th', { class: c.class || '' }, c.label)))),
      h('tbody', rows.length === 0
        ? h('tr', h('td.empty', { colspan: cols.length }, opts.empty || 'Chưa có dữ liệu'))
        : rows.map((r, i) => h('tr', { class: opts.rowClass ? opts.rowClass(r) : '' },
          cols.map((c) => h('td', { class: c.class || '' }, c.get ? c.get(r, i) : r[c.key])))))));
}

export function debounce(fn, ms) {
  let t;
  return (...a) => {
    clearTimeout(t);
    t = setTimeout(() => fn(...a), ms);
  };
}

/** Tải một chuỗi thành file (dùng cho cấu hình chưa lưu). */
export function downloadText(name, text, type = 'application/json') {
  const url = URL.createObjectURL(new Blob([text], { type }));
  const a = h('a', { href: url, download: name });
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** add(el, ...children): như el.append nhưng bỏ null/false và trải mảng. */
export function add(el, ...children) {
  return append(el, children);
}
