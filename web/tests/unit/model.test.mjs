// Test đơn vị cho các module không phụ thuộc DOM: node --test web/tests/unit/
// Không cần thư viện ngoài.

import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import {
  rfcFrameSizes, newConfig, cleanConfig, needsThroughput, parseIntList, parseNum, fieldKey, groupErrors, withDefaults, unwrapSaved,
  setPath, getPath,
} from '../../js/configmodel.js';
import { num, pct, duration, ns, big, safeFileName, mbps } from '../../js/fmt.js';
import { lineChart, histogram, niceTicks, esc, legend } from '../../js/charts.js';
import { EventStream, sumMaybe, rateText } from '../../js/events.js';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');

test('bộ khung RFC theo phiên bản IP (05 §1.1)', () => {
  assert.deepEqual(rfcFrameSizes(4), [64, 128, 256, 512, 1024, 1280, 1518]);
  assert.deepEqual(rfcFrameSizes(6), [82, 128, 256, 512, 1024, 1280, 1518]);
});

test('cấu hình mới có mặc định của profile', () => {
  const b = newConfig('basic', 'throughput');
  assert.equal(b.trial_s, 30);
  assert.equal(b.throughput.search, 'linear');
  const r = newConfig('rfc2544', 'reset');
  assert.equal(r.trial_s, 60);
  assert.equal(r.settle_s, 5);
  assert.deepEqual(r.reset.reset_types, ['hardware', 'software', 'power']);
});

test('cleanConfig bỏ khối mode khác, giữ throughput khi cần đo trước, giữ null hợp lệ', () => {
  const c = newConfig('basic', 'latency');
  c.burst = { burst_sizes: [1] };
  let out = cleanConfig(c);
  assert.ok(out.throughput, 'latency theo throughput cần khối throughput');
  assert.ok(out.latency);
  assert.equal(out.burst, undefined);
  assert.equal(out.latency.rate_pct, null);
  assert.equal(out.rate.step_fine, null);
  assert.equal(out.throughput.search_trial_s, undefined, 'null không hợp lệ bị bỏ');
  c.latency.rate_from = 'manual';
  c.latency.rate_pct = 40;
  out = cleanConfig(c);
  assert.equal(out.throughput, undefined);
  const fl = cleanConfig(newConfig('basic', 'frame_loss'));
  assert.deepEqual(fl.frame_loss, {});
});

test('needsThroughput theo mode', () => {
  assert.equal(needsThroughput({ mode: 'recovery', recovery: { throughput_pct: null } }), true);
  assert.equal(needsThroughput({ mode: 'recovery', recovery: { throughput_pct: 50 } }), false);
  assert.equal(needsThroughput({ mode: 'burst' }), false);
  assert.equal(needsThroughput({}), true);
});

test('parseIntList / parseNum', () => {
  assert.deepEqual(parseIntList('64, 128;256  512'), { values: [64, 128, 256, 512], bad: [] });
  assert.deepEqual(parseIntList('64, x'), { values: [64], bad: ['x'] });
  assert.equal(parseNum(''), null);
  assert.equal(parseNum('0,5'), 0.5);
  assert.equal(parseNum('abc'), 'abc');
});

test('đường dẫn lỗi JSON Pointer → ô nhập', () => {
  assert.equal(fieldKey('/config/rate/start'), '/rate/start');
  assert.equal(fieldKey('/ip_sizes/3'), '/ip_sizes');
  assert.equal(fieldKey('/reset/reset_types/0'), '/reset/reset_types');
  assert.equal(fieldKey(''), '/');
  assert.equal(fieldKey('rate.start'), '/rate/start');
  assert.equal(fieldKey('ip_sizes[2]'), '/ip_sizes');
  assert.equal(fieldKey('config.latency.rate_pct'), '/latency/rate_pct');
  assert.deepEqual(groupErrors([{ path: '/rate/start', message: 'a' }, { path: '/config/rate/start', message: 'b' }]), { '/rate/start': ['a', 'b'] });
});

test('get/setPath', () => {
  const o = {};
  setPath(o, '/a/b', 1);
  assert.equal(getPath(o, '/a/b'), 1);
});

test('mọi cấu hình mẫu C5 qua withDefaults + cleanConfig không mất trường người dùng đặt', () => {
  const dir = path.join(ROOT, 'schema/examples');
  for (const f of readdirSync(dir).filter((x) => /^saved_config\..*\.json$/.test(x))) {
    const cfg = unwrapSaved(JSON.parse(readFileSync(path.join(dir, f), 'utf8')));
    const out = cleanConfig(withDefaults(cfg));
    for (const [k, v] of Object.entries(cfg)) {
      if (['throughput', 'latency', 'back_to_back', 'recovery', 'reset', 'burst', 'frame_loss'].includes(k) && k !== cfg.mode && !(k === 'throughput' && needsThroughput(cfg))) continue;
      if (v && typeof v === 'object' && !Array.isArray(v)) {
        for (const [k2, v2] of Object.entries(v)) {
          if (v2 === null && out[k] && !(k2 in out[k])) continue; // null không hợp lệ bị bỏ (mặc định của daemon)
          assert.deepEqual(out[k][k2], v2, `${f}: ${k}.${k2}`);
        }
      } else if (v !== '') assert.deepEqual(out[k], v, `${f}: ${k}`);
    }
  }
});

test('định dạng số kiểu Việt Nam', () => {
  assert.equal(num(1234.5, 1), '1.234,5');
  assert.equal(num(null), '—');
  assert.equal(pct(63.438), '63,438 %');
  assert.equal(duration(3725), '1 giờ 02 phút');
  assert.equal(duration(65), '1 phút 05 giây');
  assert.equal(ns(1408), '1,408 µs');
  assert.equal(ns(812.8), '812,8 ns');
  assert.equal(big(12254901), '12,25 M');
  assert.equal(mbps(6400), '6,4 Gb/s');
  assert.equal(safeFileName('Cấu hình đẹp / lab #1'), 'Cau-hinh-dep-lab-1');
});

test('biểu đồ: escape nhãn, đủ điểm, không dữ liệu', () => {
  const svg = lineChart({ title: '<script>', series: [{ name: 'a&b', points: [{ x: 1, y: 2 }, { x: 2, y: 3 }] }] });
  assert.ok(!svg.includes('<script>'));
  assert.ok(svg.includes('&lt;script&gt;'));
  assert.equal((svg.match(/class="ch-dot"/g) || []).length, 2);
  assert.ok(svg.includes('<polyline'));
  assert.ok(lineChart({ series: [] }).includes('Chưa có số liệu'));
  const cat = lineChart({ xType: 'category', categories: ['64', '128'], series: [{ name: 's', points: [{ x: '64', y: 1 }, { x: '128', y: null }] }] });
  assert.equal((cat.match(/class="ch-dot"/g) || []).length, 1, 'bỏ điểm null');
  assert.equal(esc('"\''), '&quot;&#39;');
  assert.equal(legend([{ name: 'x' }]), '', 'một dãy không cần chú giải');
  assert.ok(legend([{ name: 'x', color: '#f47230' }, { name: 'y' }]).includes('data-c="1"'));
});

test('histogram 62 bin + underflow/overflow', () => {
  const bins = Array(62).fill(0);
  bins[9] = 100;
  const svg = histogram({ bins, offset_ns: 0, bin_ns: 102.4, underflow: 1, overflow: 2 });
  assert.equal((svg.match(/class="ch-bar/g) || []).length, 3);
  assert.equal((svg.match(/<title>/g) || []).length, 64);
  assert.ok(histogram({ bins: Array(62).fill(0) }).includes('Không có mẫu'));
});

test('niceTicks', () => {
  assert.deepEqual(niceTicks(0, 100), [0, 20, 40, 60, 80, 100]);
  const t = niceTicks(3, 3);
  assert.ok(t[0] <= 3 && t[t.length - 1] >= 3);
});

test('dữ liệu sự kiện: số hoặc map theo cổng/chiều', () => {
  assert.equal(sumMaybe(5), 5);
  assert.equal(sumMaybe({ p1: 2, p2: 3 }), 5);
  assert.equal(sumMaybe(undefined), null);
  const f = (v) => v + '%';
  assert.equal(rateText(10, f), '10%');
  assert.equal(rateText({ p1_to_p2: 10, p2_to_p1: 10 }, f), '10%');
  assert.equal(rateText({ p1_to_p2: 10, p2_to_p1: 5 }, f), 'p1 → p2 10%, p2 → p1 5%');
});

class FakeWS {
  static all = [];
  constructor(url) {
    this.url = url;
    FakeWS.all.push(this);
  }
  close() {
    if (this.onclose) this.onclose();
  }
}

test('EventStream: since, bỏ trùng, resync, nối lại', async () => {
  FakeWS.all = [];
  const es = new EventStream({ WebSocketImpl: FakeWS, location: { protocol: 'https:', host: 'may-do' } });
  const got = [];
  const states = [];
  let resync = 0;
  es.on('*', (e) => got.push(e.seq));
  es.on('state', (s) => states.push(s));
  es.on('resync', () => resync++);
  es.retryMs = 5;
  es.start(7);
  assert.equal(FakeWS.all[0].url, 'wss://may-do/api/v1/ws?since=7');
  FakeWS.all[0].onopen();
  es.retryMs = 5; // onopen đặt lại 1 s; rút ngắn cho test
  FakeWS.all[0].onmessage({ data: JSON.stringify({ seq: 8, type: 'trial_done', data: {} }) });
  FakeWS.all[0].onmessage({ data: JSON.stringify({ seq: 8, type: 'trial_done', data: {} }) });
  FakeWS.all[0].onmessage({ data: 'rác' });
  FakeWS.all[0].onmessage({ data: JSON.stringify({ seq: 0, type: 'resync' }) });
  assert.deepEqual(got, [8]);
  assert.equal(resync, 1);
  FakeWS.all[0].close();
  assert.equal(es.state, 'retry');
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(FakeWS.all.length, 2);
  assert.equal(FakeWS.all[1].url, 'wss://may-do/api/v1/ws?since=8');
  es.stop();
  assert.equal(es.state, 'closed');
  assert.deepEqual(states.slice(0, 3), ['connecting', 'open', 'retry']);
});
