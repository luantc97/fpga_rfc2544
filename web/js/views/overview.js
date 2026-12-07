// Tổng quan: bản, phiên bản, link/mode/module của p1, p2; sơ đồ p1 – DUT – p2; bài đo đang chạy; cảnh báo.

import { app } from '../app.js';
import { get } from '../api.js';
import { add, h, clear, table } from '../dom.js';
import { esc } from '../charts.js';
import { duration, label, MODES, speedLabel, SPEED_SOURCE, TEST_STATUS, time } from '../fmt.js';

export function diagram(ports) {
  const p = Object.fromEntries((ports || []).map((x) => [x.name, x]));
  const box = (x, name) => {
    const q = p[name] || {};
    const up = q.link === 'up';
    return `<g class="dg-port ${up ? 'up' : 'down'}"><rect x="${x}" y="30" width="120" height="60" rx="8"/>` +
      `<text x="${x + 60}" y="55" text-anchor="middle" class="dg-name">${esc(name)}</text>` +
      `<text x="${x + 60}" y="76" text-anchor="middle" class="dg-sub">${esc(up ? speedLabel(q.speed) : 'link down')}</text></g>`;
  };
  const line = (x1, x2, name) => {
    const up = (p[name] || {}).link === 'up';
    return `<line class="dg-link ${up ? 'up' : 'down'}" x1="${x1}" y1="60" x2="${x2}" y2="60"/>`;
  };
  return `<svg class="diagram" viewBox="0 0 560 120" role="img" aria-label="Sơ đồ p1 – DUT – p2" xmlns="http://www.w3.org/2000/svg">` +
    line(130, 220, 'p1') + line(340, 430, 'p2') +
    box(10, 'p1') +
    `<g class="dg-dut"><rect x="220" y="20" width="120" height="80" rx="8"/><text x="280" y="56" text-anchor="middle" class="dg-name">DUT</text>` +
    `<text x="280" y="76" text-anchor="middle" class="dg-sub">thiết bị cần đo</text></g>` +
    box(430, 'p2') + '</svg>';
}

function portRows(ports) {
  return table([
    { label: 'Cổng', key: 'name' },
    { label: 'Link', get: (q) => h('span', { class: q.link === 'up' ? 'pill ok' : 'pill bad' }, q.link === 'up' ? 'up' : 'down') },
    { label: 'Tốc độ', get: (q) => speedLabel(q.speed) },
    { label: 'Đặt', get: (q) => speedLabel(q.speed_setting) },
    { label: 'Nguồn', get: (q) => label(SPEED_SOURCE, q.speed_source || '') },
    { label: 'Module', get: (q) => (q.module && q.module.present ? [q.module.vendor, q.module.part].filter(Boolean).join(' ') || 'có' : 'không có') },
  ], ports || []);
}

export async function render(ctx) {
  const page = h('section.page', { dataset: { title: 'Tổng quan' } });
  const body = h('div');
  add(page, h('h1', 'Tổng quan'), body);

  const draw = async () => {
    const st = app.status || (await app.refreshStatus());
    let recent = [];
    try {
      recent = ((await get('/tests')).tests || []).filter((t) => t.status !== 'running' && t.status !== 'waiting_operator').slice(0, 5);
    } catch {
      /* không bắt buộc */
    }
    const d = st.device || {};
    const t = st.current_test;
    add(clear(body), 
      (st.warnings || []).length ? h('div.warnings', st.warnings.map((w) => h('p.warn', '⚠ ', w))) : null,
      h('div.grid2',
        h('div.card',
          h('h2', 'Máy đo'),
          h('dl.kv',
            h('dt', 'Bản'), h('dd', d.variant === '40g' ? '40G (2 × QSFP, 40 Gb/s)' : '10G (2 × SFP+, 10/1 Gb/s)'),
            h('dt', 'Phần cứng'), h('dd', d.hw_version || '—', d.build_id ? h('small', ` · build ${d.build_id}`) : null),
            h('dt', 'Phần mềm'), h('dd', d.sw_version || '—', h('small', ` · API ${st.api_version || '?'}`)),
            h('dt', 'Giờ máy'), h('dd', time(st.time)),
            h('dt', 'Đã chạy'), h('dd', duration(st.uptime_s)),
            st.debug ? [h('dt', 'Chế độ'), h('dd', h('span.pill.warn', 'debug'))] : null)),
        h('div.card',
          h('h2', 'Bài đo hiện tại'),
          t ? h('div',
            h('p.big', h('a', { href: '#/running' }, t.name || t.id)),
            h('p', label(MODES, t.mode), ' · ', h('span', { class: 'pill ' + (t.status === 'waiting_operator' ? 'warn' : 'run') }, label(TEST_STATUS, t.status))),
            h('p', 'Bắt đầu ', time(t.started_at), t.estimate_s ? ` · ước tính ${duration(t.estimate_s)}` : ''))
            : h('div', h('p', 'Không có bài đo nào đang chạy.'),
              app.can('operator') ? h('p', h('a.button.primary', { href: '#/new' }, 'Tạo bài đo')) : null))),
      h('div.card',
        h('h2', 'Cổng đo'),
        h('div', { html: diagram(st.ports) }),
        portRows(st.ports),
        h('p', h('a', { href: '#/ports' }, 'Cấu hình cổng, đổi mode 1G/10G →'))),
      h('div.card',
        h('h2', 'Kết quả gần đây'),
        table([
          { label: 'Tên', get: (r) => h('a', { href: '#/result/' + encodeURIComponent(r.id) }, r.name || r.id) },
          { label: 'Mode', get: (r) => label(MODES, r.mode) },
          { label: 'Trạng thái', get: (r) => label(TEST_STATUS, r.status) },
          { label: 'Bắt đầu', get: (r) => time(r.started_at) },
        ], recent, { empty: 'Chưa có kết quả' })),
    );
  };
  await draw();
  ctx.onStatus(() => draw().catch(() => {}));
  return page;
}
