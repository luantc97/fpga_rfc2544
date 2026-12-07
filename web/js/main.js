// Khởi động ứng dụng một trang: đăng nhập, khung trang, định tuyến theo #hash, hộp thoại người vận hành.

import { app } from './app.js';
import { get, post, onAuthProblem, errorText } from './api.js';
import { add, h, clear, toast, modal } from './dom.js';
import { label, RESET_TYPES, ROLES, TEST_STATUS } from './fmt.js';
import * as login from './views/login.js';
import * as overview from './views/overview.js';
import * as ports from './views/ports.js';
import * as editor from './views/editor.js';
import * as configs from './views/configs.js';
import * as running from './views/running.js';
import * as results from './views/results.js';
import * as result from './views/result.js';
import * as report from './views/report.js';
import * as maintenance from './views/maintenance.js';

const NAV = [
  ['overview', 'Tổng quan'],
  ['ports', 'Cổng'],
  ['new', 'Tạo bài đo'],
  ['configs', 'Cấu hình đã lưu'],
  ['running', 'Đang chạy'],
  ['results', 'Kết quả'],
  ['maintenance', 'Bảo trì'],
];

const ROUTES = { overview, ports, new: editor, configs, running, results, result, report, maintenance };

let current = null; // {cleanups: []}
let shell = null;

function parseHash() {
  const raw = location.hash.replace(/^#\/?/, '');
  const [pathPart, qs] = raw.split('?');
  const parts = pathPart.split('/').filter(Boolean).map(decodeURIComponent);
  return { name: parts[0] || 'overview', args: parts.slice(1), query: Object.fromEntries(new URLSearchParams(qs || '')) };
}

function buildShell() {
  const conn = h('span.conn', { title: 'Kết nối sự kiện trực tiếp' }, '●');
  const nav = h('nav.nav', { 'aria-label': 'Điều hướng' },
    NAV.map(([k, t]) => h('a', { href: '#/' + k, dataset: { route: k } }, t, k === 'running' ? h('span.badge.hidden', '') : null)));
  const user = h('div.user');
  const main = h('main#view', { tabindex: '-1' });
  const root = h('div.shell',
    h('header.top',
      h('a.brand', { href: '#/overview' }, 'Máy đo RFC 2544'),
      nav,
      h('div.top-right', conn, user)),
    main);
  return { root, nav, user, main, conn };
}

function renderUser() {
  clear(shell.user);
  if (!app.me) return;
  add(shell.user, 
    h('span.who', app.me.name, h('small', ' · ' + label(ROLES, app.me.role))),
    h('button.link', { type: 'button', onclick: () => app.navigate('#/maintenance?tab=password') }, 'Mật khẩu'),
    h('button.link', { type: 'button', onclick: logout }, 'Đăng xuất'),
  );
}

function renderConn(state) {
  if (!shell) return;
  const map = { open: ['ok', 'Đang nhận sự kiện trực tiếp'], connecting: ['warn', 'Đang kết nối…'],
    retry: ['bad', 'Mất kết nối sự kiện, đang thử lại'], closed: ['bad', 'Không kết nối'] };
  const [cls, text] = map[state] || map.closed;
  shell.conn.className = 'conn ' + cls;
  shell.conn.title = text;
  shell.conn.setAttribute('aria-label', text);
  shell.conn.dataset.state = state;
}

function renderRunningBadge() {
  if (!shell) return;
  const b = shell.nav.querySelector('[data-route="running"] .badge');
  const t = app.status && app.status.current_test;
  b.classList.toggle('hidden', !t);
  b.textContent = t ? (t.status === 'waiting_operator' ? '!' : '●') : '';
  b.title = t ? label(TEST_STATUS, t.status) : '';
}

async function logout() {
  try {
    await post('/auth/logout', {}, { quiet: true });
  } catch {
    /* phiên đã hết cũng được */
  }
  app.me = null;
  app.events.stop();
  showLogin();
}

function cleanupView() {
  if (current) for (const f of current.cleanups) try { f(); } catch { /* bỏ qua */ }
  current = null;
}

async function route() {
  if (!app.me) return;
  const r = parseHash();
  const mod = ROUTES[r.name];
  cleanupView();
  const ctx = { args: r.args, query: r.query, cleanups: [] };
  ctx.onCleanup = (f) => ctx.cleanups.push(f);
  ctx.on = (type, fn) => ctx.onCleanup(app.events.on(type, fn));
  ctx.onStatus = (fn) => ctx.onCleanup(app.onStatus(fn));
  current = ctx;
  for (const a of shell.nav.querySelectorAll('a')) a.classList.toggle('active', a.dataset.route === r.name);
  clear(shell.main);
  if (!mod) {
    add(shell.main, h('section.page', h('h1', 'Không có trang này'), h('p', h('a', { href: '#/overview' }, 'Về Tổng quan'))));
    return;
  }
  const holder = h('div.loading', 'Đang tải…');
  add(shell.main, holder);
  try {
    const el = await mod.render(ctx);
    if (current !== ctx) return; // đã chuyển trang trong lúc tải
    clear(shell.main);
    add(shell.main, el);
    document.title = (el.dataset && el.dataset.title ? el.dataset.title + ' · ' : '') + 'Máy đo RFC 2544';
  } catch (e) {
    if (current !== ctx) return;
    clear(shell.main);
    add(shell.main, h('section.page', h('h1', 'Lỗi'), h('p.error', errorText(e))));
  }
}

// ---------- hộp thoại người vận hành (06 §6.2, REQ-073) ----------

let opDialog = null;

function closeOperatorDialog() {
  if (opDialog) {
    clearInterval(opDialog.timer);
    opDialog.close(null);
    opDialog = null;
  }
}

function showOperatorDialog(data, since) {
  closeOperatorDialog();
  data = data || {};
  const timeout = Number(data.timeout_s) || 0;
  const t0 = since ? new Date(since).getTime() : Date.now();
  const left = h('strong.countdown', '');
  const tick = () => {
    if (!timeout) {
      left.textContent = '—';
      return;
    }
    const s = Math.max(0, Math.round(timeout - (Date.now() - t0) / 1000));
    left.textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
  };
  tick();
  const canAct = app.can('operator');
  const body = h('div',
    h('p.big', 'Hãy ', h('strong', label(RESET_TYPES, data.reset_type || 'hardware').toLowerCase()), ' thiết bị cần đo (DUT) ngay bây giờ.'),
    data.ip_size ? h('p', `Kích thước gói IP: ${data.ip_size} byte.`) : null,
    h('p', 'Máy đo đang phát lưu lượng và đo thời gian DUT ngừng chuyển gói. Bấm "Đã reset xong" khi đã thao tác xong.'),
    h('p', 'Thời gian còn lại: ', left),
    canAct ? null : h('p.muted', 'Tài khoản xem không gửi được xác nhận; cần người có quyền vận hành.'),
  );
  const send = async (ack, close) => {
    try {
      await post('/tests/current/operator', { ack });
      toast(ack === 'skip' ? 'Đã bỏ qua kiểu reset này' : 'Đã gửi xác nhận reset', 'ok');
      close(ack);
    } catch (e) {
      toast(errorText(e), 'error');
    }
  };
  const buttons = canAct
    ? [{ label: 'Bỏ qua', onClick: (c) => send('skip', c) }, { label: 'Đã reset xong', kind: 'primary', onClick: (c) => send('reset_done', c) }]
    : [{ label: 'Đóng', value: null }];
  const m = modal('Cần người vận hành', body, buttons, { class: 'operator', noEscape: true });
  m.el.classList.add('operator-dialog');
  m.timer = setInterval(tick, 1000);
  opDialog = m;
  m.result.then(() => {
    if (opDialog === m) {
      clearInterval(m.timer);
      opDialog = null;
    }
  });
}

/** Khi mở trang lúc bài đo đang chờ người vận hành: tìm sự kiện operator_action gần nhất để hiện hộp thoại. */
async function checkWaitingOperator() {
  const t = app.status && app.status.current_test;
  if (!t || t.status !== 'waiting_operator') {
    if (opDialog) closeOperatorDialog();
    return;
  }
  if (opDialog) return;
  try {
    const last = app.status.last_event_seq || 0;
    const r = await get('/events', { query: { since: Math.max(0, last - 4000) } });
    const ev = (r.events || []).filter((e) => e.type === 'operator_action').pop();
    showOperatorDialog(ev ? ev.data : {}, ev ? ev.t : null);
  } catch {
    showOperatorDialog({}, null);
  }
}

// ---------- khởi động ----------

function showLogin() {
  cleanupView();
  closeOperatorDialog();
  const root = document.getElementById('app');
  clear(root);
  shell = null;
  add(root, login.renderLogin(async (me) => {
    app.me = me;
    if (me.must_change_password) showForcedPassword();
    else await startApp();
  }));
}

function showForcedPassword() {
  const root = document.getElementById('app');
  clear(root);
  shell = null;
  add(root, login.renderForcedPassword(app.me, async (me) => {
    app.me = me;
    await startApp();
  }));
}

let wired = false;

async function startApp() {
  const root = document.getElementById('app');
  clear(root);
  shell = buildShell();
  add(root, shell.root);
  renderUser();
  try {
    await app.refreshStatus();
  } catch (e) {
    toast(errorText(e), 'error');
  }
  if (!wired) {
    wired = true;
    app.events.on('state', renderConn);
    app.onStatus(() => {
      renderRunningBadge();
      checkWaitingOperator();
    });
    app.events.on('operator_action', (ev) => showOperatorDialog(ev.data, ev.t));
    const refresh = () => app.refreshStatus().catch(() => {});
    for (const t of ['test_started', 'test_done', 'link_change', 'speed_change', 'module_change', 'warning']) app.events.on(t, refresh);
    for (const t of ['trial_started', 'size_done', 'test_done']) app.events.on(t, () => { if (opDialog) refresh(); });
    app.events.on('resync', () => {
      refresh();
      route();
    });
    app.events.on('test_done', (ev) => {
      const st = ev.data && ev.data.status;
      toast(`Bài đo kết thúc: ${label(TEST_STATUS, st)}`, st === 'completed' ? 'ok' : 'info', 6000);
    });
    window.addEventListener('hashchange', route);
  }
  renderConn(app.events.state);
  renderRunningBadge();
  app.events.stop();
  app.events.start(app.status ? app.status.last_event_seq : 0);
  checkWaitingOperator();
  await route();
}

onAuthProblem('unauthorized', () => {
  if (!app.me) return;
  app.me = null;
  app.events.stop();
  toast('Phiên đăng nhập đã hết, hãy đăng nhập lại', 'error');
  showLogin();
});
onAuthProblem('password', () => {
  if (app.me) {
    app.me.must_change_password = true;
    showForcedPassword();
  }
});

async function boot() {
  try {
    app.me = await get('/auth/me', { quiet: true });
  } catch (e) {
    app.me = null;
    if (e.status !== 401 && e.status !== 403) toast(errorText(e), 'error');
  }
  if (!app.me) showLogin();
  else if (app.me.must_change_password) showForcedPassword();
  else await startApp();
}

// Cho test tự động: trạng thái nội bộ chỉ đọc.
window.tputApp = app;
boot();
