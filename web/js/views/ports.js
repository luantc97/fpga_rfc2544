// Cổng: MAC/IP/gateway; mode (tự nhận/10G/1G) và nguồn; resolve, apply, ping, bảng neighbor (06 §6.2, ADR-005).

import { app } from '../app.js';
import { get, post, put, errorText } from '../api.js';
import { add, h, clear, table, toast } from '../dom.js';
import { label, num, speedLabel, SPEED_SOURCE, time } from '../fmt.js';

function speedOptions() {
  return app.variant() === '40g' ? ['40g'] : ['auto', '10g', '1g'];
}

const SPEED_HELP = {
  auto: 'Tự nhận: đọc EEPROM của module SFP; nếu không đọc được thì thử 10G rồi 1G.',
  '10g': 'Ép 10 Gb/s, bỏ qua tự nhận.',
  '1g': 'Ép 1 Gb/s (module SFP 1G hoặc thiết bị đầu kia chạy 1G).',
  '40g': 'Bản 40G: mỗi cổng QSFP chạy 1 × 40 Gb/s, không đổi được.',
};

function fieldErrors(box, err) {
  clear(box);
  add(box, h('p.error', errorText(err)));
  if (err.fields && err.fields.length) add(box, h('ul.errors', err.fields.map((f) => h('li', h('code', f.path), ' ', f.message))));
}

function portCard(p, reload, keep) {
  const op = app.can('operator');
  const card = h('section.card.port', { dataset: { port: p.name } });

  // --- trạng thái và mode ---
  const sel = h('select', { name: 'speed', disabled: !op || speedOptions().length < 2, 'aria-label': `Mode cổng ${p.name}` },
    speedOptions().map((s) => h('option', { value: s, selected: s === (keep.speed ?? p.speed_setting) }, speedLabel(s))));
  const help = h('p.muted.help', SPEED_HELP[sel.value] || '');
  // Lựa chọn chưa áp dụng được giữ khi sự kiện làm thẻ vẽ lại.
  sel.addEventListener('change', () => { keep.speed = sel.value; help.textContent = SPEED_HELP[sel.value] || ''; });
  const speedBtn = h('button', { type: 'button', disabled: !op || speedOptions().length < 2 }, 'Áp dụng mode');
  speedBtn.addEventListener('click', async () => {
    speedBtn.disabled = true;
    try {
      const np = await put(`/ports/${p.name}/speed`, { speed: sel.value });
      delete keep.speed;
      toast(`${p.name}: mode ${speedLabel(np.speed_setting)}, đang chạy ${speedLabel(np.speed)} (${label(SPEED_SOURCE, np.speed_source)})`, 'ok');
      await reload();
    } catch (e) {
      toast(e.code === 'busy' ? 'Không đổi mode khi đang có bài đo.' : errorText(e), 'error', 6000);
    } finally {
      speedBtn.disabled = false;
    }
  });

  add(card, 
    h('h2', 'Cổng ', p.name, ' ', h('span', { class: p.link === 'up' ? 'pill ok' : 'pill bad' }, p.link === 'up' ? 'link up' : 'link down')),
    h('dl.kv',
      h('dt', 'Tốc độ hiện tại'), h('dd.speed', speedLabel(p.speed), h('small', ` · ${num(p.line_rate_mbps, 0)} Mb/s`)),
      h('dt', 'Nguồn tốc độ'), h('dd.source', label(SPEED_SOURCE, p.speed_source || '')),
      h('dt', 'Module'), h('dd', p.module && p.module.present ? [p.module.vendor, p.module.part].filter(Boolean).join(' ') || 'có' : 'không có module'),
      h('dt', 'Clock cổng'), h('dd', `${num(p.port_clk_hz / 1e6, 3)} MHz (đo: ${num(p.tx_clk_meas_hz / 1e6, 6)} MHz)`)),
    h('div.row', h('label.inline', 'Mode ', sel), speedBtn),
    help,
  );

  // --- địa chỉ ---
  const fields = ['mac', 'ipv4', 'gw4', 'ipv6', 'gw6'];
  const labels = { mac: 'MAC', ipv4: 'IPv4 (CIDR)', gw4: 'Gateway IPv4', ipv6: 'IPv6 (CIDR)', gw6: 'Gateway IPv6' };
  keep.addr = keep.addr || {};
  const inputs = Object.fromEntries(fields.map((f) => {
    const inp = h('input', { name: f, value: keep.addr[f] ?? (p[f] || ''), disabled: !op, spellcheck: 'false' });
    inp.addEventListener('input', () => { keep.addr[f] = inp.value; });
    return [f, inp];
  }));
  const addrErr = h('div');
  const addrForm = h('form.addr', {
    onsubmit: async (e) => {
      e.preventDefault();
      const body = {};
      for (const f of fields) if (inputs[f].value.trim() !== (p[f] || '')) body[f] = inputs[f].value.trim();
      clear(addrErr);
      if (!Object.keys(body).length) {
        toast('Không có gì thay đổi');
        return;
      }
      try {
        await put(`/ports/${p.name}`, body);
        keep.addr = {};
        toast(`Đã lưu địa chỉ ${p.name}`, 'ok');
        await reload();
      } catch (err) {
        fieldErrors(addrErr, err);
      }
    },
  },
  h('h3', 'Địa chỉ'),
  h('div.form-grid', fields.map((f) => h('label', labels[f], inputs[f]))),
  addrErr,
  op ? h('button.primary', { type: 'submit' }, 'Lưu địa chỉ') : null);
  add(card, addrForm);

  // --- next-hop ---
  // Vùng kết quả giữ qua các lần vẽ lại (sự kiện neighbor_change/speed_change làm tải lại thẻ cổng).
  const nhOut = keep.nhOut || (keep.nhOut = h('div.nh-out'));
  const nhRow = (v) => {
    const mac = p['next_hop_mac' + v];
    const src = p['next_hop_source' + v];
    const manual = h('input', { placeholder: 'aa:bb:cc:dd:ee:ff', name: 'mac' + v, disabled: !op, spellcheck: 'false' });
    const doResolve = async () => {
      try {
        const r = await post(`/ports/${p.name}/resolve`, { ip_version: v });
        add(clear(nhOut), h('p.ok', `IPv${v}: gateway ${r.gateway} có MAC ${r.mac} (${r.source}, tuổi ${num(r.age_s, 1)} s). Bấm "Ghi xuống phần cứng" để dùng.`));
      } catch (e) {
        add(clear(nhOut), h('p.error', errorText(e)));
      }
    };
    const doApply = async (useManual) => {
      const body = { ip_version: v };
      if (useManual) {
        if (!manual.value.trim()) {
          toast('Nhập MAC trước');
          return;
        }
        body.mac = manual.value.trim();
      }
      try {
        const r = await post(`/ports/${p.name}/apply`, body);
        toast(`${p.name} IPv${v}: đã ghi MAC next-hop ${r.mac}`, 'ok');
        await reload();
      } catch (e) {
        add(clear(nhOut), h('p.error', errorText(e)));
        if (e.fields && e.fields.length) add(nhOut, h('ul.errors', e.fields.map((f) => h('li', h('code', f.path), ' ', f.message))));
      }
    };
    return [h('tr',
      h('td', 'IPv' + v),
      h('td.mono', mac || '—'),
      h('td', src === 'resolved' ? 'tự tìm' : src === 'manual' ? 'nhập tay' : '—')),
    op ? h('tr.nh-actions', h('td.actions', { colspan: '3' },
        [
          h('button', { type: 'button', onclick: doResolve }, 'Resolve'),
          h('button', { type: 'button', onclick: () => doApply(false) }, 'Ghi xuống phần cứng'),
          h('span.manual', manual, h('button', { type: 'button', onclick: () => doApply(true) }, 'Dùng MAC này')),
        ])) : null];
  };
  add(card, h('h3', 'MAC next-hop'),
    h('p.muted', 'Máy đo cần MAC của router/DUT kế tiếp để gửi gói đo. "Resolve" hỏi bằng ARP/NDP, rồi "Ghi xuống phần cứng".'),
    h('div.table-wrap', h('table', h('thead', h('tr', h('th', 'IP'), h('th', 'MAC đang dùng'), h('th', 'Nguồn'))), h('tbody', nhRow(4), nhRow(6)))),
    nhOut);

  // --- ping + neighbor ---
  const addr = h('input', { name: 'ping', placeholder: p.gw4 || 'địa chỉ IP', disabled: !op, spellcheck: 'false' });
  const count = h('input', { name: 'count', type: 'number', min: '1', max: '100', value: '3', disabled: !op });
  const pingOut = keep.pingOut || (keep.pingOut = h('div.ping-out'));
  const neighOut = keep.neighOut || (keep.neighOut = h('div'));
  add(card, h('h3', 'Ping và bảng neighbor'),
    h('form.row', {
      onsubmit: async (e) => {
        e.preventDefault();
        const a = addr.value.trim() || p.gw4;
        if (!a) return;
        add(clear(pingOut), h('p.muted', 'Đang ping…'));
        try {
          const r = await post(`/ports/${p.name}/ping`, { addr: a, count: Number(count.value) || 3 });
          add(clear(pingOut), h('p', { class: r.received ? 'ok' : 'error' },
            `${r.addr}: gửi ${r.sent}, nhận ${r.received}`, r.rtt_ms && r.rtt_ms.length ? `, RTT ${r.rtt_ms.map((x) => num(x, 3)).join(' / ')} ms` : ''),
          r.output ? h('pre', r.output) : null);
        } catch (err) {
          add(clear(pingOut), h('p.error', errorText(err)));
        }
      },
    }, h('label.inline', 'Ping ', addr), h('label.inline', 'số lần ', count), op ? h('button', { type: 'submit' }, 'Ping') : null),
    pingOut,
    h('div.row', h('button', {
      type: 'button',
      onclick: async () => {
        try {
          const r = await get(`/ports/${p.name}/neighbors`);
          add(clear(neighOut), table([{ label: 'IP', key: 'ip' }, { label: 'MAC', key: 'mac', class: 'mono' }, { label: 'Trạng thái', key: 'state' }],
            r.neighbors || [], { empty: 'Bảng neighbor trống' }));
        } catch (err) {
          add(clear(neighOut), h('p.error', errorText(err)));
        }
      },
    }, 'Xem bảng neighbor')),
    neighOut);
  return card;
}

export async function render(ctx) {
  const page = h('section.page', { dataset: { title: 'Cổng' } });
  const body = h('div.ports');
  const stamp = h('p.muted');
  add(page, h('h1', 'Cổng đo'), stamp, body);
  const keeps = {};
  const reload = async () => {
    const r = await get('/ports');
    add(clear(body), (r.ports || []).map((p) => portCard(p, reload, keeps[p.name] || (keeps[p.name] = {}))));
    stamp.textContent = 'Cập nhật lúc ' + time(new Date().toISOString());
  };
  await reload();
  // Đổi link/mode/module từ nơi khác: tải lại (giữ các ô đang nhập nếu người dùng đang gõ thì cũng chấp nhận mất, hiếm).
  for (const t of ['link_change', 'speed_change', 'module_change', 'neighbor_change']) ctx.on(t, () => reload().catch(() => {}));
  return page;
}
