// Tạo bài đo: form động theo mode, kiểm hợp lệ trực tiếp qua POST /tests/validate (lỗi gắn đúng trường), estimate_s,
// Lưu / Lưu thành bản mới, mở từ cấu hình đã lưu hoặc mẫu, chạy ngay (06 §6.2, C5 = docs/05 §1).

import { app } from '../app.js';
import { get, post, put, errorText, fileUrl } from '../api.js';
import { add, h, clear, toast, debounce, downloadText, promptBox, modal } from '../dom.js';
import { duration, label, MODES, MODE_REF, DIRS, RESET_TYPES, safeFileName } from '../fmt.js';
import {
  MODE_LIST, rfcFrameSizes, commonDefaults, modeDefaults, needsThroughput, parseIntList, formatIntList, parseNum,
  cleanConfig, unwrapSaved, groupErrors, fieldKey, getPath, setPath, withDefaults, newConfig, clone,
} from '../configmodel.js';

// Định nghĩa ô nhập. path = JSON Pointer trong cấu hình bài đo.
const F = {
  name: { label: 'Tên bài đo', type: 'text', help: 'Ghi vào kết quả, ≤ 64 ký tự' },
  profile: { label: 'Profile', type: 'select', options: [['basic', 'basic — tự đặt tham số'], ['rfc2544', 'rfc2544 — theo đúng RFC 2544']] },
  mode: { label: 'Bài đo', type: 'select', options: MODE_LIST.map((m) => [m, `${MODES[m]} (${MODE_REF[m]})`]) },
  ip_version: { label: 'Phiên bản IP', type: 'select', num: true, options: [[4, 'IPv4'], [6, 'IPv6']] },
  direction: { label: 'Chiều', type: 'select', options: Object.entries(DIRS).reverse() },
  'rate/start': { label: 'Bắt đầu (%)', type: 'num', help: '% tốc độ dây L1 của cổng' },
  'rate/step': { label: 'Bước (%)', type: 'num' },
  'rate/max': { label: 'Tối đa (%)', type: 'num' },
  'rate/step_fine': { label: 'Bước mịn (%)', type: 'num', nullable: true, help: 'Để trống = không dò mịn' },
  trial_s: { label: 'Thời gian một lần thử (s)', type: 'int' },
  loss_max_pct: { label: 'Ngưỡng mất gói (%)', type: 'num', help: '0 = không cho mất gói nào' },
  learn_wait_s: { label: 'Chờ sau learning (s)', type: 'int' },
  settle_s: { label: 'Chờ thêm sau drain (s)', type: 'int' },
  broadcast_pct: { label: 'Trộn broadcast (%)', type: 'num', help: '0 = tắt; RFC dùng 1' },
  'throughput/search': { label: 'Cách tìm', type: 'select', options: [['linear', 'Tuyến tính (lưới bước)'], ['binary', 'Nhị phân']] },
  'throughput/resolution_pct': { label: 'Độ phân giải (%)', type: 'num' },
  'throughput/search_trial_s': { label: 'Thời gian lần thử khi tìm (s)', type: 'int', nullable: true, help: 'Để trống = bằng thời gian lần thử' },
  'latency/rate_from': { label: 'Mức đo latency', type: 'select', options: [['throughput', 'Throughput đo trước'], ['manual', 'Tự nhập']] },
  'latency/rate_pct': { label: 'Mức (%)', type: 'num', nullable: true },
  'latency/repeats': { label: 'Số lần lặp', type: 'int' },
  'latency/latency_s': { label: 'Thời gian mỗi lần (s)', type: 'int' },
  'latency/dut_type': { label: 'Kiểu DUT', type: 'select', options: [['store_and_forward', 'Store-and-forward'], ['bit_forwarding', 'Bit-forwarding']] },
  'back_to_back/b2b_max_s': { label: 'Chùm dài nhất (s)', type: 'int' },
  'back_to_back/repeats': { label: 'Số lần lặp', type: 'int' },
  'back_to_back/resolution_frames': { label: 'Độ phân giải (khung)', type: 'int', nullable: true, help: 'Để trống = 0,1 % N_max' },
  'recovery/throughput_pct': { label: 'Throughput (%)', type: 'num', nullable: true, help: 'Để trống = đo throughput trước' },
  'recovery/overload_s': { label: 'Quá tải (s)', type: 'int' },
  'recovery/recover_s': { label: 'Hồi phục (s)', type: 'int' },
  'recovery/repeats': { label: 'Số lần lặp', type: 'int' },
  'reset/throughput_pct': { label: 'Throughput (%)', type: 'num', nullable: true, help: 'Để trống = đo throughput trước' },
  'reset/reset_types': { label: 'Kiểu reset', type: 'checks', options: Object.entries(RESET_TYPES) },
  'reset/reset_timeout_s': { label: 'Chờ người vận hành tối đa (s)', type: 'int' },
  'reset/stable_s': { label: 'Ổn định sau reset (s)', type: 'int' },
  'burst/burst_sizes': { label: 'Cỡ chùm (khung)', type: 'intlist', help: 'Cách nhau bằng dấu phẩy' },
  'burst/burst_max_period_us': { label: 'Chu kỳ tối đa (µs)', type: 'int' },
  'burst/resolution_pct': { label: 'Độ phân giải (%)', type: 'num' },
};

const MODE_FIELDS = {
  throughput: [],
  latency: ['latency/rate_from', 'latency/rate_pct', 'latency/repeats', 'latency/latency_s', 'latency/dut_type'],
  frame_loss: [],
  back_to_back: ['back_to_back/b2b_max_s', 'back_to_back/repeats', 'back_to_back/resolution_frames'],
  recovery: ['recovery/throughput_pct', 'recovery/overload_s', 'recovery/recover_s', 'recovery/repeats'],
  reset: ['reset/throughput_pct', 'reset/reset_types', 'reset/reset_timeout_s', 'reset/stable_s'],
  burst: ['burst/burst_sizes', 'burst/burst_max_period_us', 'burst/resolution_pct'],
};

const MODE_NOTE = {
  frame_loss: 'Frame loss đi từ "Tối đa" xuống theo "Bước" (≤ 10 %) tới khi hai mức liền nhau không mất gói.',
  reset: 'Bài reset cần người đứng cạnh DUT: máy đo sẽ hiện hộp thoại yêu cầu reset từng kiểu.',
  latency: 'Profile rfc2544 yêu cầu ≥ 20 lần, mỗi lần ≥ 120 s.',
};

export async function render(ctx) {
  const page = h('section.page.editor', { dataset: { title: 'Tạo bài đo' } });
  const op = app.can('operator');
  let cfg = newConfig();
  let source = null; // {id, name, description, builtin}
  let dirty = false;
  let lastValidation = null;
  let validateSeq = 0;
  let sizeKind = 'frame_sizes';
  // Lỗi nhập liệu phía trình duyệt (chữ trong ô danh sách số): chỉ để báo ngay, daemon vẫn là nơi kiểm hợp lệ.
  const localErrors = new Map();
  const setLocalError = (p, bad) => {
    if (bad.length) localErrors.set(p, `Không phải số nguyên: ${bad.join(', ')}`);
    else localErrors.delete(p);
  };

  // ---- nạp cấu hình ban đầu ----
  if (ctx.query.id) {
    const doc = await get('/configs/' + encodeURIComponent(ctx.query.id));
    cfg = withDefaults(unwrapSaved(doc));
    source = { id: ctx.query.id, name: doc.name, description: doc.description || '', builtin: ctx.query.id.startsWith('builtin-') };
  } else if (ctx.query.from) {
    const r = await get('/tests/' + encodeURIComponent(ctx.query.from));
    cfg = withDefaults((r.test && r.test.config) || {});
    dirty = true;
  }
  sizeKind = cfg.ip_sizes && !cfg.frame_sizes ? 'ip_sizes' : 'frame_sizes';

  const head = h('div.editor-head');
  const form = h('form.cfg', { novalidate: true, onsubmit: (e) => e.preventDefault() });
  const side = h('aside.validation', { 'aria-live': 'polite' });
  add(page, h('h1', 'Tạo bài đo'), head, h('div.editor-grid', form, side));

  // ---- đầu trang: mở từ cấu hình đã lưu / mẫu ----
  const openSel = h('select', { 'aria-label': 'Mở cấu hình' }, h('option', { value: '' }, '— Mở cấu hình đã lưu hoặc mẫu —'));
  get('/configs').then((r) => {
    const groups = { true: h('optgroup', { label: 'Mẫu có sẵn' }), false: h('optgroup', { label: 'Đã lưu' }) };
    for (const c of r.configs || []) groups[c.builtin].append(h('option', { value: c.id }, `${c.name} · ${label(MODES, c.mode)}`));
    add(openSel, groups.true, groups.false);
  }).catch(() => {});
  openSel.addEventListener('change', () => {
    if (openSel.value) app.navigate('#/new?id=' + encodeURIComponent(openSel.value));
  });
  const srcLabel = h('span.src');
  const renderHead = () => {
    clear(srcLabel);
    if (source) {
      add(srcLabel, source.builtin ? 'Mẫu: ' : 'Cấu hình: ', h('strong', source.name), source.builtin ? h('span.pill', 'chỉ đọc') : null,
        dirty ? h('span.pill.warn', 'chưa lưu') : null);
    } else {
      add(srcLabel, h('strong', 'Cấu hình mới'), dirty ? h('span.pill.warn', 'chưa lưu') : null);
    }
  };
  add(head, openSel, h('a.button', { href: '#/new', onclick: (e) => { e.preventDefault(); app.navigate('#/new'); } }, 'Cấu hình mới'), srcLabel);

  // ---- ô nhập ----
  const fieldEls = new Map(); // path → {wrap, errBox}

  function fieldValue(path) {
    return getPath(cfg, '/' + path);
  }

  function setField(path, v) {
    setPath(cfg, '/' + path, v);
    dirty = true;
    renderHead();
    scheduleValidate();
  }

  function makeField(path, opts = {}) {
    const d = F[path];
    const cur = fieldValue(path);
    const name = path.replace('/', '.');
    let input;
    if (d.type === 'select') {
      input = h('select', { name }, d.options.map(([v, t]) => h('option', { value: String(v), selected: String(v) === String(cur) }, t)));
      input.addEventListener('change', () => {
        const v = d.num ? Number(input.value) : input.value;
        setField(path, v);
        if (opts.rerender) opts.rerender(v);
      });
    } else if (d.type === 'checks') {
      const set = new Set(cur || []);
      input = h('div.checks', d.options.map(([v, t]) => {
        const cb = h('input', { type: 'checkbox', value: v, checked: set.has(v), name: name + '.' + v });
        cb.addEventListener('change', () => {
          const vals = [...input.querySelectorAll('input:checked')].map((x) => x.value);
          setField(path, vals);
        });
        return h('label.check', cb, t);
      }));
    } else if (d.type === 'intlist') {
      input = h('input', { name, value: formatIntList(cur), inputmode: 'numeric', spellcheck: 'false' });
      input.addEventListener('input', () => {
        const { values, bad } = parseIntList(input.value);
        setLocalError('/' + path, bad);
        setField(path, bad.length ? input.value : values);
      });
    } else {
      input = h('input', { name, value: cur === null || cur === undefined ? '' : String(cur),
        inputmode: d.type === 'text' ? 'text' : 'decimal', spellcheck: 'false', maxlength: d.type === 'text' ? '64' : null,
        placeholder: d.nullable ? 'trống' : '' });
      input.addEventListener('input', () => {
        if (d.type === 'text') setField(path, input.value);
        else setField(path, parseNum(input.value));
      });
    }
    const errBox = h('div.field-err', { role: 'alert' });
    const wrap = h('div.field', { dataset: { path: '/' + path } }, h('label', h('span.lbl', d.label), input), d.help ? h('small.help', d.help) : null, errBox);
    fieldEls.set('/' + path, { wrap, errBox });
    return wrap;
  }

  function sizesField() {
    const cur = cfg[sizeKind] || [];
    const input = h('input', { name: 'sizes', value: formatIntList(cur), inputmode: 'numeric', spellcheck: 'false' });
    const update = () => {
      const { values, bad } = parseIntList(input.value);
      setLocalError('/ip_sizes', bad);
      delete cfg.ip_sizes;
      delete cfg.frame_sizes;
      cfg[sizeKind] = bad.length ? input.value : values;
      dirty = true;
      renderHead();
      scheduleValidate();
    };
    input.addEventListener('input', update);
    const kind = h('select', { name: 'size_kind', 'aria-label': 'Kiểu kích thước' },
      h('option', { value: 'frame_sizes', selected: sizeKind === 'frame_sizes' }, 'Kích thước khung Ethernet (byte)'),
      h('option', { value: 'ip_sizes', selected: sizeKind === 'ip_sizes' }, 'Kích thước gói IP (byte)'));
    kind.addEventListener('change', () => {
      // Đổi cách nhập: chuyển số theo quan hệ ip_size = frame_size − 18 để giữ nguyên ý nghĩa.
      const { values, bad } = parseIntList(input.value);
      const delta = kind.value === 'ip_sizes' ? -18 : 18;
      sizeKind = kind.value;
      if (!bad.length) input.value = formatIntList(values.map((v) => v + delta));
      update();
    });
    const rfcBtn = h('button', { type: 'button' }, 'Bộ khung RFC');
    rfcBtn.addEventListener('click', () => {
      sizeKind = 'frame_sizes';
      kind.value = 'frame_sizes';
      input.value = formatIntList(rfcFrameSizes(cfg.ip_version));
      update();
    });
    const errBox = h('div.field-err', { role: 'alert' });
    const wrap = h('div.field.wide', { dataset: { path: '/ip_sizes' } },
      h('div.row', kind, rfcBtn),
      h('label', h('span.lbl', 'Danh sách kích thước (chạy đúng thứ tự nhập, tối đa 16)'), input),
      h('small.help', 'Khung = gói IP + 18 byte (header Ethernet + FCS). IPv4: gói IP 46…1600; IPv6: ≥ 64.'),
      errBox);
    fieldEls.set('/ip_sizes', { wrap, errBox });
    fieldEls.set('/frame_sizes', { wrap, errBox });
    return wrap;
  }

  function section(title, path, children, note) {
    const errBox = h('div.field-err', { role: 'alert' });
    const s = h('fieldset', { dataset: { path: path || '' } }, h('legend', title), note ? h('p.muted', note) : null, h('div.form-grid', children), errBox);
    if (path) fieldEls.set(path, { wrap: s, errBox });
    return s;
  }

  function renderForm() {
    fieldEls.clear();
    clear(form);
    const mode = cfg.mode;
    add(form, 
      section('Chung', null, [
        makeField('name'),
        makeField('mode', { rerender: (m) => {
          if (m !== 'throughput' && m !== 'frame_loss' && !cfg[m]) cfg[m] = modeDefaults(m, cfg.profile);
          renderForm();
        } }),
        makeField('profile', { rerender: (p) => {
          // Đổi profile: trường nào đang bằng mặc định của profile cũ thì chuyển sang mặc định của profile mới.
          const oldP = p === 'rfc2544' ? 'basic' : 'rfc2544';
          const od = commonDefaults(oldP);
          const nd = commonDefaults(p);
          for (const k of ['trial_s', 'learn_wait_s', 'settle_s']) if (cfg[k] === od[k]) cfg[k] = nd[k];
          if (cfg.throughput && cfg.throughput.search === modeDefaults('throughput', oldP).search) cfg.throughput.search = modeDefaults('throughput', p).search;
          renderForm();
        } }),
        makeField('ip_version', { rerender: (v) => {
          const old = rfcFrameSizes(v === 6 ? 4 : 6);
          if (JSON.stringify(cfg.frame_sizes) === JSON.stringify(old)) cfg.frame_sizes = rfcFrameSizes(v);
          renderForm();
        } }),
        makeField('direction'),
      ]),
      section('Kích thước', null, [sizesField()]),
      section('Tốc độ (% tốc độ dây của cổng)', '/rate', ['rate/start', 'rate/step', 'rate/max', 'rate/step_fine'].map((p) => makeField(p)),
        mode === 'frame_loss' ? 'Frame loss dùng Tối đa, Bước (≤ 10 %) và Bắt đầu.' : null),
      section('Thời gian và ngưỡng', null, ['trial_s', 'loss_max_pct', 'learn_wait_s', 'settle_s', 'broadcast_pct'].map((p) => makeField(p))),
      needsThroughput(cfg) ? section(mode === 'throughput' ? 'Tìm throughput' : 'Tìm throughput (đo trước)', '/throughput',
        ['throughput/search', 'throughput/resolution_pct', 'throughput/search_trial_s'].map((p) => makeField(p))) : null,
      MODE_FIELDS[mode].length ? section(`Tham số ${MODES[mode]}`, '/' + mode, MODE_FIELDS[mode].map((p) => makeField(p,
        p.endsWith('/rate_from') || p.endsWith('/throughput_pct') ? { rerender: () => renderForm() } : {})), MODE_NOTE[mode]) : null,
    );
    // Ô throughput_pct cần vẽ lại khi trống/không trống (hiện/ẩn khối tìm throughput) nhưng không mất con trỏ khi gõ.
    for (const p of ['recovery/throughput_pct', 'reset/throughput_pct']) {
      const fe = fieldEls.get('/' + p);
      if (fe) {
        const inp = fe.wrap.querySelector('input');
        inp.addEventListener('change', () => renderForm());
      }
    }
    if (lastValidation) showValidation(lastValidation);
  }

  // ---- kiểm hợp lệ ----
  const sideBody = h('div');
  const actions = h('div.actions.editor-actions');
  add(side, h('h2', 'Kiểm tra'), sideBody, actions);

  function showValidation(v0) {
    lastValidation = v0;
    const local = [...localErrors].map(([path, message]) => ({ path, message }));
    const v = local.length ? { ...v0, valid: false, errors: [...local, ...(v0.errors || [])] } : v0;
    for (const { wrap, errBox } of fieldEls.values()) {
      clear(errBox);
      wrap.classList.remove('has-error');
    }
    const groups = groupErrors(v.errors);
    const unplaced = [];
    for (const [k, msgs] of Object.entries(groups)) {
      let fe = fieldEls.get(k);
      // lỗi ở trường con chưa có ô riêng (vd /rate/start khi khối bị ẩn) → gắn vào khối cha
      if (!fe) {
        const parent = k.split('/').slice(0, 2).join('/');
        fe = fieldEls.get(parent);
      }
      if (fe) {
        fe.wrap.classList.add('has-error');
        for (const m of msgs) add(fe.errBox, h('p', m));
      } else unplaced.push(...msgs.map((m) => [k, m]));
    }
    add(clear(sideBody), 
      v.valid
        ? h('p.ok.big', '✓ Cấu hình hợp lệ')
        : h('p.error.big', `✗ ${v.errors.length} lỗi`),
      v.valid ? h('p', 'Thời gian ước tính (cận trên): ', h('strong.estimate', duration(v.estimate_s))) : null,
      unplaced.length ? h('ul.errors', unplaced.map(([k, m]) => h('li', k !== '/' ? h('code', k) : null, ' ', m))) : null,
      (v.warnings || []).length ? h('ul.warns', v.warnings.map((w) => h('li', '⚠ ', w))) : null,
      !v.valid ? h('p.muted', 'Lỗi được gắn ngay dưới ô tương ứng.') : null,
    );
  }

  async function validate() {
    const seq = ++validateSeq;
    try {
      const v = await post('/tests/validate', cleanConfig(cfg));
      if (seq === validateSeq) showValidation(v);
    } catch (e) {
      if (seq !== validateSeq) return;
      if (e.fields && e.fields.length) showValidation({ valid: false, errors: e.fields, warnings: [], estimate_s: 0 });
      else add(clear(sideBody), h('p.error', errorText(e)));
    }
  }
  const scheduleValidate = debounce(validate, 350);

  // ---- hành động ----
  async function run() {
    try {
      const t = await post('/tests', cleanConfig(cfg));
      toast(`Đã bắt đầu bài đo ${t.name || t.id}`, 'ok');
      await app.refreshStatus().catch(() => {});
      app.navigate('#/running');
    } catch (e) {
      if (e.fields && e.fields.length) showValidation({ valid: false, errors: e.fields, warnings: [], estimate_s: 0 });
      toast(errorText(e), 'error', 7000);
    }
  }

  async function saveExisting() {
    try {
      const r = await put('/configs/' + encodeURIComponent(source.id), { config: cleanConfig(cfg) });
      dirty = false;
      renderHead();
      toast(`Đã lưu "${r.config.name}"`, 'ok');
      (r.warnings || []).forEach((w) => toast(w, 'info', 7000));
    } catch (e) {
      if (e.fields && e.fields.length) showValidation({ valid: false, errors: e.fields, warnings: [], estimate_s: 0 });
      toast(errorText(e), 'error', 7000);
    }
  }

  async function saveNew() {
    const nameIn = h('input', { name: 'save_name', maxlength: '64', value: source && !source.builtin ? source.name + ' (bản sao)' : (cfg.name || '') });
    const descIn = h('textarea', { name: 'save_desc', maxlength: '1024', rows: '3' }, source ? source.description : '');
    const err = h('p.error');
    const m = modal('Lưu thành cấu hình mới', h('div', h('label', 'Tên (duy nhất, ≤ 64 ký tự)', nameIn), h('label', 'Mô tả', descIn), err), [
      { label: 'Hủy', value: null },
      {
        label: 'Lưu', kind: 'primary', onClick: async (close) => {
          const name = nameIn.value.trim();
          if (!name) {
            err.textContent = 'Cần đặt tên.';
            return;
          }
          try {
            const r = await post('/configs', { name, description: descIn.value, config: cleanConfig(cfg) });
            close(r);
          } catch (e) {
            if (e.code === 'conflict') err.textContent = 'Đã có cấu hình trùng tên này, hãy đặt tên khác.';
            else if (e.fields && e.fields.length) {
              err.textContent = errorText(e);
              showValidation({ valid: false, errors: e.fields, warnings: [], estimate_s: 0 });
            } else err.textContent = errorText(e);
          }
        },
      },
    ]);
    const r = await m.result;
    if (!r) return;
    source = { id: r.config.id, name: r.config.name, description: r.config.description, builtin: false };
    dirty = false;
    history.replaceState(null, '', '#/new?id=' + encodeURIComponent(r.config.id));
    renderHead();
    renderActions();
    toast(`Đã lưu "${r.config.name}"`, 'ok');
    (r.warnings || []).forEach((w) => toast(w, 'info', 7000));
  }

  function download() {
    if (source && !dirty) {
      const a = h('a', { href: fileUrl(`/configs/${encodeURIComponent(source.id)}/download`), download: '' });
      add(document.body, a);
      a.click();
      a.remove();
      return;
    }
    downloadText(safeFileName(cfg.name || (source && source.name) || 'cau-hinh') + '.tput.json', JSON.stringify(cleanConfig(cfg), null, 2) + '\n');
  }

  function renderActions() {
    clear(actions);
    if (op) {
      add(actions, 
        h('button.primary.run', { type: 'button', onclick: run }, '▶ Chạy'),
        source && !source.builtin ? h('button.save', { type: 'button', onclick: saveExisting }, 'Lưu') : null,
        h('button.save-new', { type: 'button', onclick: saveNew }, 'Lưu thành bản mới'),
      );
    } else add(actions, h('p.muted', 'Tài khoản xem không chạy hay lưu được bài đo.'));
    add(actions, h('button', { type: 'button', onclick: download }, 'Tải file về'));
  }

  renderHead();
  renderForm();
  renderActions();
  validate();
  ctx.onCleanup(() => { validateSeq++; });
  return page;
}

