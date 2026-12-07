// Bảo trì: selftest, hiệu chuẩn, nhật ký sự kiện, mật khẩu; quyền quản trị: tài khoản, token API, mạng quản trị, HTTPS.

import { app } from '../app.js';
import { get, post, put, del, errorText } from '../api.js';
import { add, h, clear, table, toast, confirmBox, modal } from '../dom.js';
import { label, ns, ROLES, time } from '../fmt.js';
import { passwordForm } from './login.js';

const TABS = [
  ['selftest', 'Selftest', 'viewer'],
  ['calibration', 'Hiệu chuẩn', 'viewer'],
  ['events', 'Nhật ký sự kiện', 'viewer'],
  ['password', 'Mật khẩu', 'viewer'],
  ['users', 'Tài khoản', 'admin'],
  ['tokens', 'Token API', 'admin'],
  ['network', 'Mạng quản trị', 'admin'],
  ['tls', 'HTTPS', 'admin'],
];

/** Hiển thị một đối tượng JSON có hình dạng do engine quyết định: bảng khóa/giá trị, PASS/FAIL tô màu. */
function objView(o) {
  if (o === null || o === undefined) return h('span', '—');
  if (Array.isArray(o)) {
    if (o.every((x) => x && typeof x === 'object' && !Array.isArray(x))) {
      const keys = [...new Set(o.flatMap((x) => Object.keys(x)))];
      return table(keys.map((k) => ({ label: k, get: (r) => valView(r[k]) })), o);
    }
    return h('span', o.map((x) => (typeof x === 'object' ? JSON.stringify(x) : String(x))).join(', '));
  }
  if (typeof o === 'object') return h('dl.kv', Object.entries(o).map(([k, v]) => [h('dt', k), h('dd', valView(v))]));
  return valView(o);
}

function valView(v) {
  if (v === true || v === 'PASS' || v === 'pass') return h('span.pill.ok', String(v === true ? 'PASS' : v));
  if (v === false || v === 'FAIL' || v === 'fail') return h('span.pill.bad', String(v === false ? 'FAIL' : v));
  if (v && typeof v === 'object') return objView(v);
  return h('span', String(v ?? '—'));
}

function selftest() {
  const out = h('div');
  const btn = h('button.primary', { type: 'button', disabled: !app.can('operator') }, 'Chạy selftest');
  btn.addEventListener('click', async () => {
    btn.disabled = true;
    add(clear(out), h('p.muted', 'Đang chạy selftest (loopback PMA và chèn lỗi)…'));
    try {
      const r = await post('/selftest', {});
      add(clear(out), objView(r));
    } catch (e) {
      add(clear(out), h('p.error', errorText(e)));
    } finally {
      btn.disabled = false;
    }
  });
  return h('div', h('p', 'Kiểm tra máy đo tự phát tự nhận qua vòng lặp bên trong cổng, có chèn lỗi để chắc bộ đếm hoạt động. Không cần DUT; không chạy khi đang có bài đo.'), btn, out);
}

async function calibration() {
  const out = h('div');
  const show = (c) => {
    clear(out);
    if (!c || !c.valid) add(out, h('p.warn', '⚠ Chưa có hiệu chuẩn latency hợp lệ cho cấu hình hiện tại.'));
    const offs = (c && c.latency_offset_ns) || {};
    const dirs = Object.keys(offs).sort();
    const sizes = [...new Set(dirs.flatMap((d) => Object.keys(offs[d] || {})))].sort((a, b) => a - b);
    if (c) add(out, h('p', `Tốc độ: ${c.speed || '—'}${c.build_id ? ` · build ${c.build_id}` : ''}`));
    if (sizes.length) {
      add(out, table([{ label: 'Gói IP (B)', get: (s) => s }, ...dirs.map((d) => ({ label: d.replace('_to_', ' → '), class: 'num', get: (s) => ns(offs[d][s]) }))], sizes));
    }
  };
  try {
    show(await get('/calibration'));
  } catch (e) {
    add(out, h('p.error', errorText(e)));
  }
  const sizesIn = h('input', { name: 'cal_sizes', placeholder: 'vd 64, 512, 1500 (trống = mặc định)', spellcheck: 'false' });
  const btn = h('button.primary', { type: 'button', disabled: !app.can('operator') }, 'Chạy hiệu chuẩn');
  btn.addEventListener('click', async () => {
    const ip_sizes = sizesIn.value.split(/[\s,;]+/).filter(Boolean).map(Number);
    btn.disabled = true;
    try {
      show(await post('/calibration', ip_sizes.length ? { ip_sizes } : {}));
      toast('Đã hiệu chuẩn xong', 'ok');
    } catch (e) {
      toast(errorText(e), 'error', 6000);
    } finally {
      btn.disabled = false;
    }
  });
  return h('div',
    h('p', 'Hiệu chuẩn đo độ trễ của chính máy đo (nối thẳng p1 với p2 bằng cáp, không qua DUT) để trừ khỏi latency đo được.'),
    out, h('div.row', h('label.inline', 'Kích thước gói IP ', sizesIn), btn));
}

async function eventsTab(ctx) {
  const list = h('tbody');
  const add = (e) => {
    list.prepend(h('tr', h('td.mono', e.seq), h('td', time(e.t)), h('td', e.type), h('td.mono.small', JSON.stringify(e.data || {}))));
    while (list.children.length > 500) list.lastChild.remove();
  };
  try {
    const last = (app.status && app.status.last_event_seq) || 0;
    const r = await get('/events', { query: { since: Math.max(0, last - 200) } });
    for (const e of r.events || []) add(e);
  } catch (e) {
    toast(errorText(e), 'error');
  }
  ctx.on('*', add);
  return h('div', h('p.muted', '200 sự kiện gần nhất, cập nhật trực tiếp.'),
    h('div.table-wrap', h('table.events', h('thead', h('tr', h('th', 'Seq'), h('th', 'Lúc'), h('th', 'Loại'), h('th', 'Dữ liệu'))), list)));
}

function passwordTab() {
  return passwordForm(async (me) => {
    app.me = me;
    toast('Đã đổi mật khẩu; các phiên khác đã bị đăng xuất', 'ok');
  });
}

async function usersTab() {
  const box = h('div');
  const load = async () => {
    const r = await get('/users');
    add(clear(box), table([
      { label: 'Tên', key: 'name' },
      { label: 'Vai trò', get: (u) => label(ROLES, u.role) },
      { label: 'Phải đổi mật khẩu', get: (u) => (u.must_change_password ? 'có' : 'không') },
      { label: 'Sửa lúc', get: (u) => time(u.updated_at) },
      { label: '', class: 'actions', get: (u) => h('div.btns',
        h('button.small', { type: 'button', onclick: () => edit(u) }, 'Sửa'),
        u.name !== app.me.name ? h('button.small.danger', { type: 'button', onclick: () => remove(u) }, 'Xóa') : null) },
    ], r.users || []));
  };
  const edit = async (u) => {
    const isNew = !u;
    const nameIn = h('input', { name: 'user_name', value: u ? u.name : '', disabled: !isNew, pattern: '[a-z0-9._-]{1,32}' });
    const roleIn = h('select', { name: 'user_role' }, Object.entries(ROLES).map(([k, v]) => h('option', { value: k, selected: u ? u.role === k : k === 'operator' }, v)));
    const pwIn = h('input', { name: 'user_pw', type: 'password', autocomplete: 'new-password', placeholder: isNew ? '' : 'để trống = giữ nguyên' });
    const err = h('p.error');
    const r = await modal(isNew ? 'Thêm tài khoản' : `Sửa ${u.name}`, h('div',
      h('label', 'Tên (chữ thường, số, . _ -)', nameIn), h('label', 'Vai trò', roleIn), h('label', 'Mật khẩu (≥ 8 ký tự; người dùng phải đổi ở lần đăng nhập đầu)', pwIn), err), [
      { label: 'Hủy', value: null },
      { label: 'Lưu', kind: 'primary', onClick: async (close) => {
        const body = { role: roleIn.value };
        if (pwIn.value) body.password = pwIn.value;
        if (isNew && !pwIn.value) {
          err.textContent = 'Tài khoản mới cần mật khẩu.';
          return;
        }
        try {
          close(await put('/users/' + encodeURIComponent(nameIn.value.trim()), body));
        } catch (e) {
          err.textContent = errorText(e);
        }
      } },
    ]).result;
    if (r) {
      toast('Đã lưu tài khoản ' + r.name, 'ok');
      await load();
    }
  };
  const remove = async (u) => {
    if (!(await confirmBox('Xóa tài khoản', `Xóa tài khoản ${u.name}?`, 'Xóa'))) return;
    try {
      await del('/users/' + encodeURIComponent(u.name));
      await load();
    } catch (e) {
      toast(e.code === 'conflict' ? 'Không xóa được admin cuối cùng.' : errorText(e), 'error');
    }
  };
  await load();
  return h('div', h('button.primary', { type: 'button', onclick: () => edit(null) }, 'Thêm tài khoản'), box);
}

async function tokensTab() {
  const box = h('div');
  const out = h('div');
  const load = async () => {
    const r = await get('/tokens');
    add(clear(box), table([
      { label: 'Id', key: 'id', class: 'mono' },
      { label: 'Tên', key: 'name' },
      { label: 'Vai trò', get: (t) => label(ROLES, t.role) },
      { label: 'Tạo bởi', key: 'created_by' },
      { label: 'Lúc', get: (t) => time(t.created_at) },
      { label: '', get: (t) => h('button.small.danger', { type: 'button', onclick: async () => {
        if (!(await confirmBox('Thu hồi token', `Thu hồi token ${t.name || t.id}? CLI dùng token này sẽ không vào được nữa.`, 'Thu hồi'))) return;
        try {
          await del('/tokens/' + encodeURIComponent(t.id));
          await load();
        } catch (e) {
          toast(errorText(e), 'error');
        }
      } }, 'Thu hồi') },
    ], r.tokens || [], { empty: 'Chưa có token' }));
  };
  const nameIn = h('input', { name: 'token_name', placeholder: 'vd laptop-lab' });
  const roleIn = h('select', { name: 'token_role' }, Object.entries(ROLES).map(([k, v]) => h('option', { value: k, selected: k === 'operator' }, v)));
  const create = async () => {
    try {
      const r = await post('/tokens', { name: nameIn.value.trim(), role: roleIn.value });
      add(clear(out), h('div.card.token-new', h('p', h('strong', 'Token mới (chỉ hiện một lần, hãy chép ngay):')), h('pre.mono.token', r.token),
        h('p.muted', 'Dùng: tputctl --addr https://<máy> --token <token> status')));
      nameIn.value = '';
      await load();
    } catch (e) {
      toast(errorText(e), 'error');
    }
  };
  await load();
  return h('div', h('p', 'Token cho tputctl chạy từ máy tính khác (SEC-07).'),
    h('div.row', h('label.inline', 'Tên ', nameIn), h('label.inline', 'Vai trò ', roleIn), h('button.primary', { type: 'button', onclick: create }, 'Tạo token')), out, box);
}

async function networkTab() {
  const n = await get('/system/network');
  const f = {
    interface: h('input', { name: 'interface', value: n.interface, disabled: true }),
    dhcp: h('input', { name: 'dhcp', type: 'checkbox', checked: n.dhcp }),
    address: h('input', { name: 'address', value: n.address || '', placeholder: '192.168.1.50/24' }),
    gateway: h('input', { name: 'gateway', value: n.gateway || '' }),
    https_port: h('input', { name: 'https_port', type: 'number', value: String(n.https_port), min: '1', max: '65535' }),
    http_enabled: h('input', { name: 'http_enabled', type: 'checkbox', checked: n.http_enabled }),
    http_port: h('input', { name: 'http_port', type: 'number', value: String(n.http_port), min: '1', max: '65535' }),
  };
  const sync = () => {
    f.address.disabled = f.dhcp.checked;
    f.gateway.disabled = f.dhcp.checked;
  };
  f.dhcp.addEventListener('change', sync);
  sync();
  const err = h('div');
  return h('form.form-grid', {
    onsubmit: async (e) => {
      e.preventDefault();
      clear(err);
      if (!(await confirmBox('Đổi mạng quản trị', 'Đổi địa chỉ eth0 có thể làm mất kết nối tới trang này. Tiếp tục?', 'Lưu', 'primary'))) return;
      try {
        await put('/system/network', {
          interface: n.interface, dhcp: f.dhcp.checked, address: f.dhcp.checked ? '' : f.address.value.trim(),
          gateway: f.dhcp.checked ? '' : f.gateway.value.trim(), https_port: Number(f.https_port.value), http_port: Number(f.http_port.value),
          http_enabled: f.http_enabled.checked,
        });
        toast('Đã lưu mạng quản trị; cổng nghe mới có hiệu lực khi daemon khởi động lại', 'ok', 7000);
      } catch (e2) {
        add(err, h('p.error', errorText(e2)), e2.fields && e2.fields.length ? h('ul.errors', e2.fields.map((x) => h('li', h('code', x.path), ' ', x.message))) : null);
      }
    },
  },
  h('label', 'Giao diện', f.interface),
  h('label.check', f.dhcp, 'Lấy địa chỉ tự động (DHCP)'),
  h('label', 'Địa chỉ (CIDR)', f.address),
  h('label', 'Gateway', f.gateway),
  h('label', 'Cổng HTTPS', f.https_port),
  h('label.check', f.http_enabled, 'Mở cổng HTTP (chỉ chuyển hướng sang HTTPS)'),
  h('label', 'Cổng HTTP', f.http_port),
  err,
  h('div', h('button.primary', { type: 'submit' }, 'Lưu')));
}

async function tlsTab() {
  const box = h('div');
  const show = (t) => add(clear(box), h('dl.kv',
    h('dt', 'Chủ thể'), h('dd', t.subject), h('dt', 'Cấp bởi'), h('dd', t.issuer),
    h('dt', 'Tên / IP'), h('dd', [...(t.dns_names || []), ...(t.ip_addresses || [])].join(', ') || '—'),
    h('dt', 'Hiệu lực'), h('dd', `${time(t.not_before)} → ${time(t.not_after)}`),
    h('dt', 'Tự ký'), h('dd', t.self_signed ? 'có' : 'không'),
    h('dt', 'SHA-256'), h('dd.mono.small', t.sha256)));
  show(await get('/system/tls'));
  const cert = h('textarea', { name: 'cert_pem', rows: '5', placeholder: '-----BEGIN CERTIFICATE-----', spellcheck: 'false' });
  const key = h('textarea', { name: 'key_pem', rows: '5', placeholder: '-----BEGIN PRIVATE KEY-----', spellcheck: 'false' });
  const send = async (body, msg) => {
    try {
      show(await put('/system/tls', body));
      toast(msg, 'ok');
      cert.value = '';
      key.value = '';
    } catch (e) {
      toast(errorText(e), 'error', 7000);
    }
  };
  return h('div', box,
    h('h3', 'Tải chứng chỉ riêng lên'),
    h('label', 'Chứng chỉ (PEM)', cert), h('label', 'Khóa riêng (PEM)', key),
    h('div.row',
      h('button.primary', { type: 'button', onclick: () => send({ cert_pem: cert.value, key_pem: key.value }, 'Đã thay chứng chỉ') }, 'Tải lên'),
      h('button', { type: 'button', onclick: async () => {
        if (await confirmBox('Sinh lại chứng chỉ tự ký', 'Trình duyệt sẽ cảnh báo chứng chỉ mới. Tiếp tục?', 'Sinh lại', 'primary')) send({}, 'Đã sinh chứng chỉ tự ký mới');
      } }, 'Sinh lại chứng chỉ tự ký')));
}

export async function render(ctx) {
  const tabs = TABS.filter(([, , role]) => app.can(role));
  const cur = tabs.find(([k]) => k === ctx.query.tab) ? ctx.query.tab : tabs[0][0];
  const page = h('section.page', { dataset: { title: 'Bảo trì' } });
  const nav = h('nav.tabs', tabs.map(([k, t]) => h('a', { href: '#/maintenance?tab=' + k, class: k === cur ? 'active' : '' }, t)));
  const fn = { selftest, calibration, events: eventsTab, password: passwordTab, users: usersTab, tokens: tokensTab, network: networkTab, tls: tlsTab }[cur];
  let content;
  try {
    content = await fn(ctx);
  } catch (e) {
    content = h('p.error', errorText(e));
  }
  add(page, h('h1', 'Bảo trì'), nav, h('div.card.tab-body', { dataset: { tab: cur } }, content));
  return page;
}

