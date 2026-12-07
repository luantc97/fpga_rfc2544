// Kết quả: danh sách, lọc, xóa (06 §6.2).

import { app } from '../app.js';
import { get, del, errorText, fileUrl } from '../api.js';
import { add, h, clear, table, toast, confirmBox } from '../dom.js';
import { duration, label, MODES, TEST_STATUS, time } from '../fmt.js';

export async function render(ctx) {
  const op = app.can('operator');
  const page = h('section.page', { dataset: { title: 'Kết quả' } });
  const q = h('input', { type: 'search', name: 'q', placeholder: 'Lọc theo tên hoặc id…', 'aria-label': 'Lọc' });
  const modeSel = h('select', { name: 'mode', 'aria-label': 'Lọc theo mode' }, h('option', { value: '' }, 'Mọi mode'),
    Object.entries(MODES).map(([k, v]) => h('option', { value: k }, v)));
  const stSel = h('select', { name: 'status', 'aria-label': 'Lọc theo trạng thái' }, h('option', { value: '' }, 'Mọi trạng thái'),
    Object.entries(TEST_STATUS).map(([k, v]) => h('option', { value: k }, v)));
  const list = h('div');
  let all = [];

  const draw = () => {
    const s = q.value.trim().toLowerCase();
    const rows = all.filter((t) => (!s || (t.name || '').toLowerCase().includes(s) || t.id.toLowerCase().includes(s))
      && (!modeSel.value || t.mode === modeSel.value) && (!stSel.value || t.status === stSel.value));
    add(clear(list), table([
      { label: 'Tên', get: (t) => h('a.res-name', { href: '#/result/' + encodeURIComponent(t.id) }, t.name || '(không tên)') },
      { label: 'Id', class: 'mono small', key: 'id' },
      { label: 'Mode', get: (t) => label(MODES, t.mode) },
      { label: 'Trạng thái', get: (t) => h('span', { class: 'pill ' + ({ completed: 'ok', error: 'bad', aborted: 'muted', running: 'run', waiting_operator: 'warn' }[t.status] || '') }, label(TEST_STATUS, t.status)) },
      { label: 'Bắt đầu', get: (t) => time(t.started_at) },
      { label: 'Thời gian', get: (t) => (t.finished_at ? duration((new Date(t.finished_at) - new Date(t.started_at)) / 1000) : '—') },
      { label: '', class: 'actions', get: (t) => h('div.btns',
        h('a.button.small', { href: fileUrl(`/tests/${encodeURIComponent(t.id)}/result.json`), download: '' }, 'JSON'),
        op && t.status !== 'running' && t.status !== 'waiting_operator'
          ? h('button.small.danger', { type: 'button', onclick: () => remove(t) }, 'Xóa') : null) },
    ], rows, { empty: all.length ? 'Không có kết quả nào khớp bộ lọc' : 'Chưa có kết quả', rowClass: () => 'res-row' }));
  };

  const load = async () => {
    all = (await get('/tests')).tests || [];
    draw();
  };

  async function remove(t) {
    if (!(await confirmBox('Xóa kết quả', `Xóa kết quả "${t.name || t.id}"? Không hoàn tác được.`, 'Xóa'))) return;
    try {
      await del('/tests/' + encodeURIComponent(t.id));
      toast('Đã xóa kết quả', 'ok');
      await load();
    } catch (e) {
      toast(errorText(e), 'error');
    }
  }

  for (const el of [q, modeSel, stSel]) el.addEventListener('input', draw);
  add(page, h('h1', 'Kết quả'), h('div.row', q, modeSel, stSel), list);
  await load();
  ctx.on('test_done', () => load().catch(() => {}));
  ctx.on('test_started', () => load().catch(() => {}));
  return page;
}
