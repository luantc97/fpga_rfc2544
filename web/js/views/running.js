// Đang chạy: kích thước, mức hiện tại; bảng lần thử cập nhật trực tiếp; số đếm tạm; biểu đồ vẽ dần; nút Dừng (06 §6.2).
// Nguồn số liệu: GET /tests/current (C5) tải lại khi có trial_done/size_done; sự kiện trial_started/trial_progress chỉ
// dùng để hiện trạng thái tức thời.

import { app } from '../app.js';
import { get, del, errorText } from '../api.js';
import { add, h, clear, toast, confirmBox } from '../dom.js';
import { big, duration, label, MODES, num, pct, PHASES, TEST_STATUS, time } from '../fmt.js';
import { rateText, sumMaybe } from '../events.js';
import { allTrials, trialTable, summaryTable, chartThroughput, chartLoss } from './resultparts.js';

export async function render(ctx) {
  const page = h('section.page.running', { dataset: { title: 'Đang chạy' } });
  const head = h('div');
  const live = h('div.card.live');
  const charts = h('div.charts');
  const summary = h('div');
  const trials = h('div');
  add(page, h('h1', 'Bài đo đang chạy'), head, live, h('div.card', h('h2', 'Kết luận tới hiện tại'), summary), charts,
    h('div.card', h('h2', 'Các lần thử'), trials));

  let res = null;
  let info = null; // TestInfo
  let finished = null;
  let cur = { size: null, trial: null, progress: null };
  let tickTimer = null;

  const elapsedEl = h('span.elapsed');
  const bar = h('div.progress', h('div.bar'));

  function renderHead() {
    clear(head);
    if (!info) {
      add(head, h('div.card',
        h('p.big', 'Không có bài đo nào đang chạy.'),
        finished ? h('p', 'Bài vừa xong: ', h('a', { href: '#/result/' + encodeURIComponent(finished.id) }, finished.name || finished.id),
          ' · ', label(TEST_STATUS, finished.status)) : null,
        h('p', app.can('operator') ? h('a.button.primary', { href: '#/new' }, 'Tạo bài đo') : null, ' ', h('a.button', { href: '#/results' }, 'Xem kết quả'))));
      return;
    }
    const stopBtn = app.can('operator') ? h('button.danger.stop', {
      type: 'button',
      onclick: async () => {
        if (!(await confirmBox('Dừng bài đo', 'Dừng bài đo đang chạy? Các lần thử đã xong vẫn được lưu.', 'Dừng'))) return;
        try {
          await del('/tests/' + encodeURIComponent(info.id));
          toast('Đang dừng bài đo…');
        } catch (e) {
          toast(errorText(e), 'error');
        }
      },
    }, '■ Dừng') : null;
    add(head, h('div.card.run-head',
      h('div.row.space',
        h('div',
          h('h2', info.name || info.id),
          h('p', label(MODES, info.mode), ' · ', h('span', { class: 'pill ' + (info.status === 'waiting_operator' ? 'warn' : 'run') }, label(TEST_STATUS, info.status)),
            ' · bắt đầu ', time(info.started_at))),
        stopBtn),
      h('p', 'Đã chạy ', elapsedEl, info.estimate_s ? ` / ước tính tối đa ${duration(info.estimate_s)}` : ''),
      info.estimate_s ? bar : null,
      h('p', h('a', { href: '#/result/' + encodeURIComponent(info.id) }, 'Mở trang kết quả của bài này →'))));
    tick();
  }

  function tick() {
    if (!info) return;
    const s = (Date.now() - new Date(info.started_at).getTime()) / 1000;
    elapsedEl.textContent = duration(s);
    if (info.estimate_s) {
      const p = Math.min(100, (s / info.estimate_s) * 100);
      bar.firstChild.style.width = p.toFixed(1) + '%'; // CSSOM, không bị CSP chặn
      bar.title = `${num(p, 0)} % thời gian ước tính`;
    }
  }

  function renderLive() {
    add(clear(live), h('h2', 'Hiện tại'));
    if (!info) {
      add(live, h('p.muted', '—'));
      return;
    }
    const sz = cur.size;
    const tr = cur.trial;
    const pr = cur.progress;
    const dl = h('dl.kv',
      h('dt', 'Kích thước'), h('dd.cur-size', sz ? `gói IP ${sz.ip_size} B (khung ${sz.frame_size ?? sz.ip_size + 18} B)${sz.broadcast ? ', có broadcast' : ''}` : '—'),
      h('dt', 'Lần thử'), h('dd.cur-trial', tr ? `#${tr.seq_no} · pha ${label(PHASES, tr.phase)}` : '—'),
      h('dt', 'Mức tải'), h('dd.cur-rate', tr ? rateText(tr.rate_pct, (v) => pct(v)) : '—'),
      h('dt', 'Tiến độ lần thử'), h('dd', pr && pr.seq_no === (tr && tr.seq_no) ? `${num(pr.elapsed_s, 1)} s${tr && tr.duration_s ? ' / ' + num(tr.duration_s, 0) + ' s' : ''}` : '—'),
      h('dt', 'Đã phát (tạm)'), h('dd.cur-tx', pr ? big(sumMaybe(pr.tx_pkts)) + ' gói' : '—'),
      h('dt', 'Đã nhận (tạm)'), h('dd.cur-rx', pr ? big(sumMaybe(pr.rx_pkts)) + ' gói' : '—'),
    );
    add(live, dl);
  }

  function renderResult() {
    clear(summary);
    clear(charts);
    clear(trials);
    if (!res) return;
    add(summary, summaryTable(res));
    const c1 = chartThroughput(res);
    const c2 = chartLoss(res);
    if (c1) add(charts, h('div.card', h('h2', 'Throughput (vẽ dần)'), c1));
    if (c2) add(charts, h('div.card', h('h2', 'Mất gói theo mức tải'), c2));
    const rows = allTrials(res);
    add(trials, trialTable(rows.slice(-60).reverse()), rows.length > 60 ? h('p.muted', `Hiện 60 lần thử gần nhất trên ${rows.length}.`) : null);
  }

  async function reload() {
    await app.refreshStatus().catch(() => {});
    info = app.status && app.status.current_test;
    if (info) {
      try {
        res = await get('/tests/current');
        if (res && res.test) info = { ...info, status: res.test.status || info.status };
      } catch (e) {
        if (e.status === 404) {
          info = null;
          res = null;
        } else throw e;
      }
    } else res = null;
    renderHead();
    renderLive();
    renderResult();
  }

  let pending = null;
  const reloadSoon = () => {
    if (pending) return;
    pending = setTimeout(() => {
      pending = null;
      reload().catch((e) => toast(errorText(e), 'error'));
    }, 300);
  };

  ctx.on('test_started', () => {
    finished = null;
    cur = { size: null, trial: null, progress: null };
    reloadSoon();
  });
  ctx.on('size_started', (ev) => {
    cur.size = ev.data;
    renderLive();
  });
  ctx.on('trial_started', (ev) => {
    cur.trial = ev.data;
    cur.progress = null;
    if (info && info.status === 'waiting_operator') reloadSoon();
    renderLive();
  });
  ctx.on('trial_progress', (ev) => {
    cur.progress = ev.data;
    renderLive();
  });
  ctx.on('trial_done', reloadSoon);
  ctx.on('size_done', reloadSoon);
  ctx.on('operator_action', reloadSoon);
  ctx.on('test_done', (ev) => {
    finished = { id: ev.data.id, status: ev.data.status, name: info && info.name };
    reloadSoon();
  });
  ctx.on('resync', reloadSoon);

  await reload();
  tickTimer = setInterval(tick, 1000);
  ctx.onCleanup(() => {
    clearInterval(tickTimer);
    clearTimeout(pending);
  });
  return page;
}
