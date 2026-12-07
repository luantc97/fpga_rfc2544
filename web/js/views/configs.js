// Cấu hình đã lưu: danh sách, tìm theo tên, mở để sửa, Chạy, đổi tên, nhân bản, xóa, Tải về, Tải lên (chọn file hoặc kéo
// thả) với lỗi gắn đúng trường và hỏi khi trùng tên (06 §4.1, §6.2).

import { app } from '../app.js';
import { get, post, put, del, api, errorText, fileUrl } from '../api.js';
import { add, h, clear, table, toast, debounce, confirmBox, promptBox, modal } from '../dom.js';
import { label, MODES, time } from '../fmt.js';

const MAX_UPLOAD = 256 * 1024;

export async function render(ctx) {
  const op = app.can('operator');
  const page = h('section.page', { dataset: { title: 'Cấu hình đã lưu' } });
  const q = h('input', { type: 'search', name: 'q', placeholder: 'Tìm theo tên…', 'aria-label': 'Tìm theo tên', value: ctx.query.q || '' });
  const list = h('div.cfg-list');
  const uploadOut = h('div.upload-out', { 'aria-live': 'polite' });

  const load = async () => {
    const r = await get('/configs', { query: { q: q.value.trim() } });
    const rows = r.configs || [];
    add(clear(list), table([
      { label: 'Tên', get: (c) => h('div', h('a.cfg-name', { href: '#/new?id=' + encodeURIComponent(c.id) }, c.name), c.builtin ? h('span.pill', 'mẫu') : null) },
      { label: 'Mô tả', get: (c) => h('span.desc', c.description || '') },
      { label: 'Mode', get: (c) => label(MODES, c.mode) },
      { label: 'Sửa lúc', get: (c) => time(c.updated_at) },
      { label: '', class: 'actions', get: (c) => rowActions(c) },
    ], rows, { empty: q.value ? 'Không có cấu hình nào khớp' : 'Chưa có cấu hình', rowClass: (c) => 'cfg-row' + (c.builtin ? ' builtin' : '') }));
    for (const tr of list.querySelectorAll('tbody tr.cfg-row')) {
      const i = [...tr.parentNode.children].indexOf(tr);
      tr.dataset.id = rows[i].id;
    }
  };

  function rowActions(c) {
    const items = [
      h('a.button.small', { href: '#/new?id=' + encodeURIComponent(c.id) }, 'Mở'),
      op ? h('button.small.primary', { type: 'button', onclick: () => runConfig(c) }, 'Chạy') : null,
      h('a.button.small', { href: fileUrl(`/configs/${encodeURIComponent(c.id)}/download`), download: '' }, 'Tải về'),
      op ? h('button.small', { type: 'button', onclick: () => duplicate(c) }, 'Nhân bản') : null,
      op && !c.builtin ? h('button.small', { type: 'button', onclick: () => rename(c) }, 'Đổi tên') : null,
      op && !c.builtin ? h('button.small.danger', { type: 'button', onclick: () => remove(c) }, 'Xóa') : null,
    ];
    return h('div.btns', items);
  }

  async function runConfig(c) {
    try {
      const t = await post('/tests', { config_id: c.id });
      toast(`Đã bắt đầu "${t.name || c.name}"`, 'ok');
      await app.refreshStatus().catch(() => {});
      app.navigate('#/running');
    } catch (e) {
      if (e.fields && e.fields.length) {
        modal('Không chạy được', h('div', h('p', errorText(e)), h('ul.errors', e.fields.map((f) => h('li', h('code', f.path), ' ', f.message)))));
      } else toast(errorText(e), 'error', 7000);
    }
  }

  async function duplicate(c) {
    const name = await promptBox('Nhân bản cấu hình', 'Tên bản mới', `${c.name} (bản sao)`);
    if (!name) return;
    try {
      const doc = await get('/configs/' + encodeURIComponent(c.id));
      await post('/configs', { name, description: doc.description || '', config: doc.config });
      toast(`Đã tạo "${name}"`, 'ok');
      await load();
    } catch (e) {
      toast(e.code === 'conflict' ? 'Trùng tên với một cấu hình đã có.' : errorText(e), 'error', 6000);
    }
  }

  async function rename(c) {
    const name = await promptBox('Đổi tên cấu hình', 'Tên mới', c.name);
    if (!name || name === c.name) return;
    try {
      await put('/configs/' + encodeURIComponent(c.id), { name });
      toast('Đã đổi tên', 'ok');
      await load();
    } catch (e) {
      toast(e.code === 'conflict' ? 'Trùng tên với một cấu hình đã có.' : errorText(e), 'error', 6000);
    }
  }

  async function remove(c) {
    if (!(await confirmBox('Xóa cấu hình', `Xóa "${c.name}"? Không hoàn tác được.`, 'Xóa'))) return;
    try {
      await del('/configs/' + encodeURIComponent(c.id));
      toast('Đã xóa', 'ok');
      await load();
    } catch (e) {
      toast(errorText(e), 'error');
    }
  }

  // ---- tải lên ----
  async function upload(file, onConflict) {
    clear(uploadOut);
    if (file.size > MAX_UPLOAD) {
      add(uploadOut, h('p.error', `File ${file.name} lớn hơn 256 KB.`));
      return;
    }
    const fd = new FormData();
    fd.append('file', file, file.name);
    try {
      const r = await api('/configs/upload', { method: 'POST', body: fd, query: { on_conflict: onConflict, filename: file.name } });
      add(uploadOut, h('p.ok', `Đã tải lên "${r.config.name}".`),
        (r.warnings || []).length ? h('ul.warns', r.warnings.map((w) => h('li', '⚠ ', w))) : null);
      await load();
    } catch (e) {
      if (e.code === 'conflict') {
        const choice = await modal('Trùng tên', h('p', `Đã có cấu hình cùng tên với file "${file.name}". Bạn muốn làm gì?`), [
          { label: 'Hủy', value: null },
          { label: 'Ghi đè', value: 'overwrite', kind: 'danger' },
          { label: 'Lưu với tên khác', value: 'rename', kind: 'primary' },
        ]).result;
        if (choice) await upload(file, choice);
        else add(uploadOut, h('p.muted', 'Đã hủy tải lên.'));
        return;
      }
      add(uploadOut, h('div.upload-errors',
        h('p.error', `File "${file.name}" không được lưu: ${errorText(e)}`),
        e.fields && e.fields.length ? h('ul.errors', e.fields.map((f) => h('li', h('code', f.path || '/'), ' ', f.message))) : null));
    }
  }

  const fileIn = h('input', { type: 'file', accept: '.json,application/json', name: 'file', class: 'visually-hidden', id: 'cfg-file' });
  fileIn.addEventListener('change', async () => {
    for (const f of fileIn.files) await upload(f);
    fileIn.value = '';
  });
  const drop = h('label.drop', { for: 'cfg-file', tabindex: '0' }, 'Kéo thả file .tput.json vào đây hoặc ', h('u', 'chọn file'), ' (≤ 256 KB)');
  drop.addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); fileIn.click(); } });
  drop.addEventListener('dragover', (e) => { e.preventDefault(); drop.classList.add('over'); });
  drop.addEventListener('dragleave', () => drop.classList.remove('over'));
  drop.addEventListener('drop', async (e) => {
    e.preventDefault();
    drop.classList.remove('over');
    for (const f of e.dataTransfer.files) await upload(f);
  });

  q.addEventListener('input', debounce(() => load().catch((e) => toast(errorText(e), 'error')), 250));
  add(page, 
    h('h1', 'Cấu hình đã lưu'),
    h('div.row', q, op ? h('a.button.primary', { href: '#/new' }, 'Tạo mới') : null),
    list,
    op ? h('div.card.upload', h('h2', 'Tải lên cấu hình'), fileIn, drop, uploadOut) : null,
  );
  await load();
  return page;
}
