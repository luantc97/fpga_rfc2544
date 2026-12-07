// Báo cáo RFC 2544: trang in được (PDF qua trình duyệt), ghi định nghĩa và giới hạn lý thuyết (06 §6.2).

import { get } from '../api.js';
import { add, h, table } from '../dom.js';
import { big, label, mbps, MODES, MODE_REF, num, time, DIRS } from '../fmt.js';
import { headerBlock } from './result.js';
import { summaryTable, modeBlock, chartThroughput, chartFrameLoss, sizeLabel } from './resultparts.js';

const DEFS = {
  throughput: 'Throughput: mức tải cao nhất (theo % tốc độ dây L1 của cổng, gồm preamble và IFG) mà DUT chuyển được với tỉ lệ mất gói không vượt ngưỡng, xét trước lần rớt đầu tiên. Mỗi chiều kết luận riêng.',
  latency: 'Latency: thời gian từ lúc khung rời máy đo tới lúc quay về, đo ở mức throughput (hoặc mức đặt tay), lặp nhiều lần và lấy trung bình. Store-and-forward tính từ bit cuối vào tới bit đầu ra; bit-forwarding tính từ bit đầu tới bit đầu.',
  frame_loss: 'Frame loss rate: tỉ lệ khung mất ở từng mức tải, đi từ mức tối đa xuống tới khi hai mức liền nhau không mất khung.',
  back_to_back: 'Back-to-back: chùm khung dài nhất (phát liên tục ở line rate) DUT chuyển hết không mất khung nào; lặp nhiều lần, báo trung bình.',
  recovery: 'System recovery: cho DUT quá tải ở 110 % throughput (tối đa 100 % line rate) trong thời gian quá tải, rồi giảm còn một nửa mức đó; thời gian hồi phục tính từ lúc giảm tải tới gói mất cuối cùng.',
  reset: 'Reset: thời gian DUT ngừng chuyển gói khi bị reset (phần cứng, phần mềm, tắt/bật nguồn), đo bằng khoảng cách lớn nhất giữa hai gói nhận liên tiếp, ở khung nhỏ nhất của bài đo.',
  burst: 'Lưu lượng chùm: với mỗi cỡ chùm, chu kỳ (và khoảng nghỉ giữa các chùm) nhỏ nhất mà DUT chuyển hết không mất gói.',
};

export async function render(ctx) {
  const id = ctx.args[0];
  const res = await get('/tests/' + encodeURIComponent(id));
  const t = res.test || {};
  const cfg = t.config || {};
  const mode = cfg.mode || 'throughput';
  const rs = res.results || [];
  const page = h('section.page.report', { dataset: { title: 'Báo cáo RFC 2544' } });
  const c1 = mode === 'throughput' || mode === 'latency' ? chartThroughput(res) : null;
  add(page, 
    h('div.row.space.noprint', h('a', { href: '#/result/' + encodeURIComponent(id) }, '← Về kết quả'),
      h('button.primary', { type: 'button', onclick: () => window.print() }, 'In / lưu PDF')),
    h('h1', `Báo cáo đo ${label(MODES, mode)} theo RFC 2544`),
    h('p', `${t.name || '(không tên)'} · ${t.id} · ${MODE_REF[mode] || ''} · in lúc ${time(new Date().toISOString())}`),
    headerBlock(res),
    h('h2', 'Định nghĩa và điều kiện đo'),
    h('ul.defs',
      h('li', DEFS[mode] || ''),
      h('li', 'Mức tải tính theo % tốc độ dây L1 của cổng ở mode hiện tại; kết quả ghi thêm Mb/s L1, Mb/s IP và khung/s.'),
      h('li', `Mỗi lần thử ${cfg.trial_s ?? '—'} s; ngưỡng mất gói ${num(cfg.loss_max_pct ?? 0)} %; learning 1 s ở 1000 gói/s, drain 2 s, chờ thêm ${cfg.settle_s ?? 0} s.`),
      h('li', `Chiều đo: ${label(DIRS, cfg.direction || 'bidir')}; hai chiều kết luận độc lập.`),
      cfg.broadcast_pct ? h('li', `Trộn ${num(cfg.broadcast_pct)} % khung broadcast (RFC 2544 §11.1).`) : null),
    h('h2', 'Giới hạn lý thuyết'),
    table([
      { label: 'Khung', get: (r) => sizeLabel(r) },
      { label: 'Gói IP', get: (r) => `${r.ip_size} B` },
      { label: 'Tối đa khung/s', class: 'num', get: (r) => big(r.theory && r.theory.max_pps) },
      { label: 'Tối đa IP', class: 'num', get: (r) => mbps(r.theory && r.theory.max_ip_mbps) },
      { label: 'Ghi chú', get: (r) => (r.theory && r.theory.mac_limited ? 'giới hạn bởi MAC' : '') },
    ], rs),
    h('h2', 'Kết quả'),
    summaryTable(res),
    c1,
    mode !== 'throughput' ? rs.map((r) => h('div.report-size',
      h('h3', `Khung ${sizeLabel(r)}`),
      modeBlock(mode, r),
      mode === 'frame_loss' ? chartFrameLoss(r) : null)) : null,
  );
  return page;
}
