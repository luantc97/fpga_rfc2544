// Chi tiết một kết quả: bảng tóm tắt, khối theo mode, 4 biểu đồ, từng lần thử, histogram, tải JSON/CSV, "Lưu cấu hình này".

import { app } from '../app.js';
import { get, post, errorText, fileUrl } from '../api.js';
import { add, h, clear, toast, modal } from '../dom.js';
import { big, duration, label, mbps, MODES, MODE_REF, num, speedLabel, SPEED_SOURCE, TEST_STATUS, time } from '../fmt.js';
import {
  summaryTable, modeBlock, chartThroughput, chartLoss, chartLatency, chartHistogram, chartFrameLoss, trialTable, dirsOf, sizeLabel,
} from './resultparts.js';

export function headerBlock(res) {
  const t = res.test || {};
  const d = res.device || {};
  const cfg = t.config || {};
  const ports = res.ports || {};
  const cal = res.calibration || {};
  return h('div.grid2',
    h('div.card',
      h('h2', 'Bài đo'),
      h('dl.kv',
        h('dt', 'Mode'), h('dd', label(MODES, cfg.mode), ' ', h('small', MODE_REF[cfg.mode] || '')),
        h('dt', 'Trạng thái'), h('dd', label(TEST_STATUS, t.status), t.error ? h('span.error', ' · ' + t.error) : null),
        h('dt', 'Profile / IP'), h('dd', `${cfg.profile || 'basic'} · IPv${cfg.ip_version || 4} · ${cfg.direction || 'bidir'}`),
        h('dt', 'Bắt đầu'), h('dd', time(t.started_at)),
        h('dt', 'Kết thúc'), h('dd', time(t.finished_at), t.finished_at ? ` (${duration((new Date(t.finished_at) - new Date(t.started_at)) / 1000)})` : ''),
        h('dt', 'Ngưỡng mất gói'), h('dd', `${num(cfg.loss_max_pct ?? 0)} %`),
        h('dt', 'Lần thử'), h('dd', `${cfg.trial_s ?? '—'} s`))),
    h('div.card',
      h('h2', 'Thiết bị và cổng'),
      h('dl.kv',
        h('dt', 'Máy đo'), h('dd', `bản ${d.variant || '?'} · HW ${d.hw_version || '?'} · SW ${d.sw_version || '?'}`),
        Object.keys(ports).sort().map((p) => {
          const q = ports[p] || {};
          return [h('dt', p), h('dd', `${speedLabel(q.speed)} (${label(SPEED_SOURCE, q.speed_source || '')}) · ${mbps(q.line_rate_mbps)} · next-hop ${q.next_hop_mac || '—'}`)];
        }),
        h('dt', 'Hiệu chuẩn'), h('dd', cal.valid ? `có (${cal.speed || ''})` : h('span.warn', cal.warning || 'chưa hiệu chuẩn latency')))),
  );
}

export async function render(ctx) {
  const id = ctx.args[0];
  const page = h('section.page.result', { dataset: { title: 'Kết quả' } });
  if (!id) return h('section.page', h('p', 'Thiếu id kết quả'));
  const body = h('div');
  add(page, body);

  const draw = (res) => {
    const t = res.test || {};
    const cfg = t.config || {};
    const mode = cfg.mode || 'throughput';
    const rs = res.results || [];
    const enc = encodeURIComponent(t.id || id);
    const dl = (f, txt) => h('a.button', { href: fileUrl(`/tests/${enc}/${f}`), download: '' }, txt);
    const saveCfg = async () => {
      const nameIn = h('input', { name: 'save_name', maxlength: '64', value: cfg.name || t.name || '' });
      const err = h('p.error');
      const r = await modal('Lưu cấu hình của bài đo này', h('div', h('label', 'Tên cấu hình', nameIn), err), [
        { label: 'Hủy', value: null },
        { label: 'Lưu', kind: 'primary', onClick: async (close) => {
          try {
            close(await post('/configs', { name: nameIn.value.trim(), description: `Từ kết quả ${t.id}`, config: cfg }));
          } catch (e) {
            err.textContent = e.code === 'conflict' ? 'Trùng tên, hãy đặt tên khác.' : errorText(e);
          }
        } },
      ]).result;
      if (r) toast(`Đã lưu cấu hình "${r.config.name}"`, 'ok');
    };

    // Chọn kích thước cho biểu đồ latency và histogram.
    const sizeSel = h('select', { name: 'size', 'aria-label': 'Kích thước' }, rs.map((r, i) => h('option', { value: String(i) }, sizeLabel(r))));
    const perSize = h('div');
    const drawSize = () => {
      const r = rs[Number(sizeSel.value) || 0];
      clear(perSize);
      if (!r) return;
      const lat = chartLatency(res, r.ip_size);
      const hist = chartHistogram(r);
      const mb = modeBlock(mode, r);
      const fl = mode === 'frame_loss' ? chartFrameLoss(r) : null;
      const trialRows = dirsOf(r).flatMap((d) => (r.directions[d].trials || []).map((tt) => ({ r, d, t: tt })))
        .sort((a, b) => a.t.seq_no - b.t.seq_no || a.d.localeCompare(b.d));
      add(perSize, 
        h('p', 'Lý thuyết ở cỡ này: ', `${big(r.theory && r.theory.max_pps)} khung/s, ${mbps(r.theory && r.theory.max_ip_mbps)} IP`,
          r.theory && r.theory.mac_limited ? h('span.pill.warn', 'giới hạn bởi MAC') : null),
        mb ? h('div.card', h('h3', `Kết quả ${label(MODES, mode)}`), mb) : null,
        fl ? h('div.card', fl) : null,
        lat ? h('div.card', lat) : null,
        hist ? h('div.card', hist) : null,
        (r.events || []).length ? h('div.card', h('h3', 'Sự kiện'), h('ul', r.events.map((e) => h('li', time(e.t), ' · ', e.type, ' · ', e.detail || '')))) : null,
        h('div.card', h('h3', 'Từng lần thử'), trialTable(trialRows, { noSize: true })),
      );
    };
    sizeSel.addEventListener('change', drawSize);

    const c1 = mode === 'throughput' || mode === 'latency' ? chartThroughput(res) : null;
    const c2 = mode === 'throughput' ? chartLoss(res) : null;
    add(clear(body), 
      h('div.row.space',
        h('h1', t.name || t.id || id),
        h('div.btns',
          dl('result.json', 'Tải JSON'), dl('result.csv', 'Tải CSV'), dl('summary.csv', 'Tải summary.csv'),
          h('a.button', { href: '#/report/' + enc }, 'Báo cáo RFC 2544'),
          app.can('operator') && Object.keys(cfg).length ? h('button', { type: 'button', onclick: saveCfg }, 'Lưu cấu hình này') : null,
          app.can('operator') && Object.keys(cfg).length ? h('a.button', { href: '#/new?from=' + enc }, 'Mở trong Tạo bài đo') : null)),
      h('p.muted.mono', t.id || id),
      headerBlock(res),
      h('div.card', h('h2', 'Tóm tắt'), summaryTable(res)),
      c1 ? h('div.card', h('h2', 'Throughput'), c1) : null,
      c2 ? h('div.card', h('h2', 'Mất gói theo mức tải'), c2) : null,
      rs.length ? h('div.row', h('h2', 'Chi tiết theo kích thước'), sizeSel) : h('p.muted', 'Chưa có số liệu theo kích thước.'),
      perSize,
      (res.events || []).length ? h('div.card', h('h2', 'Sự kiện của bài đo'), h('ul', res.events.map((e) => h('li', time(e.t), ' · ', e.type, ' · ', e.detail || '')))) : null,
    );
    drawSize();
  };

  const load = async () => draw(await get('/tests/' + encodeURIComponent(id)));
  await load();
  // Bài đang chạy: cập nhật khi có lần thử xong.
  ctx.on('trial_done', () => load().catch(() => {}));
  ctx.on('test_done', () => load().catch(() => {}));
  return page;
}
