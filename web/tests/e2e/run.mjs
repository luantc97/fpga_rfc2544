// Test trình duyệt tự động cho web (A8, docs/07): mỗi màn hình, hộp thoại người vận hành, mất kết nối WebSocket,
// lưu/tải về/tải lên cấu hình, quyền xem, bề rộng điện thoại, không tải tài nguyên ngoài, không lỗi CSP/JS.
//
//   node web/tests/e2e/run.mjs            (cần Go và Playwright + Chromium)
//   SHOTS=/tmp/shots node web/tests/e2e/run.mjs   (lưu ảnh chụp)

import { readFileSync, readdirSync, writeFileSync, mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { ROOT, SERVER, Suite, assert, eq, buildMock, loadPlaywright, startMock } from './harness.mjs';

let ADMIN_PW = ''; // mật khẩu admin ban đầu của server đang test

const NEW_PW = 'matkhau-moi-123';
const pw = loadPlaywright();
const bin = buildMock();
const browser = await pw.chromium.launch({ headless: !process.env.HEADED });
const shots = process.env.SHOTS;

async function shot(page, name) {
  if (shots) await page.screenshot({ path: path.join(shots, name + '.png'), fullPage: true });
}

async function newCtx(name, opts = {}) {
  const mock = await startMock(bin, opts.mock);
  ADMIN_PW = mock.adminPw;
  const context = await browser.newContext({ viewport: opts.viewport || { width: 1280, height: 900 }, acceptDownloads: true,
    ...(opts.device || {}) });
  const page = await context.newPage();
  const problems = [];
  const origin = new URL(mock.base).origin;
  page.on('console', (m) => {
    if (m.type() !== 'error' && m.type() !== 'warning') return;
    const t = m.text();
    if (/Failed to load resource: the server responded with a status of (401|403|404|409|400)/.test(t)) return; // lỗi API có chủ đích
    if (m.type() === 'warning' && !/Content Security Policy|Refused/.test(t)) return;
    problems.push(`console.${m.type()}: ${t}`);
  });
  page.on('pageerror', (e) => problems.push('pageerror: ' + e.message));
  page.on('request', (r) => {
    const u = r.url();
    if (u.startsWith('data:') || u.startsWith('blob:')) return;
    if (new URL(u).origin !== origin && !u.startsWith(origin.replace('http', 'ws'))) problems.push('yêu cầu ra ngoài: ' + u);
  });
  return {
    name, page, context, mock, base: mock.base,
    problems: () => problems,
    allowProblem: (re) => { for (let i = problems.length - 1; i >= 0; i--) if (re.test(problems[i])) problems.splice(i, 1); },
    close: async () => { await context.close(); mock.stop(); },
  };
}

/** Gọi API bằng cookie của trình duyệt. */
async function apiCall(ctx, method, p, body) {
  const r = await ctx.page.request.fetch(ctx.base + '/api/v1' + p, {
    method, headers: { 'X-Requested-With': 'test', 'Content-Type': 'application/json' }, data: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await r.text();
  return { status: r.status(), body: text ? JSON.parse(text) : null };
}

async function login(page, base, name = 'admin', pass = null, newPass = NEW_PW) {
  pass = pass || ADMIN_PW;
  await page.goto(base + '/');
  await page.fill('input[name=name]', name);
  await page.fill('input[name=password]', pass);
  await page.click('form.login button[type=submit]');
  await page.waitForSelector('form.pwform input[name=old]');
  await page.fill('input[name=old]', pass);
  await page.fill('input[name=new]', newPass);
  await page.fill('input[name=again]', newPass);
  await page.click('form.pwform button[type=submit]');
  await page.waitForSelector('header.top');
  await page.waitForSelector('.conn[data-state=open]');
}

async function toastText(page, re) {
  await page.waitForFunction((src) => [...document.querySelectorAll('.toast')].some((t) => new RegExp(src).test(t.textContent)), re.source);
}

const s = new Suite();

s.test('đăng nhập: sai mật khẩu, bắt đổi mật khẩu lần đầu, tổng quan', async ({ page, base }) => {
  await page.goto(base + '/');
  await page.fill('input[name=name]', 'admin');
  await page.fill('input[name=password]', 'sai-mat-khau');
  await page.click('form.login button[type=submit]');
  await page.waitForSelector('text=Sai tên hoặc mật khẩu.');
  await shot(page, '01-login');
  await page.fill('input[name=password]', ADMIN_PW);
  await page.click('form.login button[type=submit]');
  await page.waitForSelector('text=đang dùng mật khẩu ban đầu');
  // mật khẩu nhập lại không khớp
  await page.fill('input[name=old]', ADMIN_PW);
  await page.fill('input[name=new]', NEW_PW);
  await page.fill('input[name=again]', NEW_PW + 'x');
  await page.click('form.pwform button[type=submit]');
  await page.waitForSelector('text=không khớp');
  await page.fill('input[name=again]', NEW_PW);
  await page.click('form.pwform button[type=submit]');
  await page.waitForSelector('h1:has-text("Tổng quan")');
  await page.waitForSelector('svg.diagram');
  await page.waitForSelector('.conn[data-state=open]');
  const txt = await page.textContent('main');
  assert(txt.includes('10G (2 × SFP+'), 'hiện bản 10G');
  assert(txt.includes('SFP-10G-SR'), 'hiện module');
  await shot(page, '02-overview');
  // tải lại trang: vẫn đăng nhập (cookie phiên)
  await page.reload();
  await page.waitForSelector('h1:has-text("Tổng quan")');
  // đăng xuất
  await page.click('button:has-text("Đăng xuất")');
  await page.waitForSelector('form.login');
});

s.test('cổng: đổi mode 1G rồi tự nhận, resolve/apply next-hop, ping, neighbor, sửa địa chỉ', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  await page.goto(base + '/#/ports');
  const p1 = page.locator('section.port[data-port=p1]');
  await p1.locator('select[name=speed]').selectOption('1g');
  await p1.locator('button:has-text("Áp dụng mode")').click();
  // Bản giả chuyển hẳn sang 1G; tputd -sim mô phỏng đầu kia vẫn 10G nên link p1 down — cả hai đều là kết quả đúng.
  await page.waitForFunction(() => {
    const c = document.querySelector('section.port[data-port=p1]');
    return c.querySelector('dd.source').textContent.includes('đặt tay')
      && (c.querySelector('dd.speed').textContent.startsWith('1 Gb/s') || c.querySelector('h2 .pill.bad'));
  });
  await shot(page, '03-ports-1g');
  await p1.locator('select[name=speed]').selectOption('auto');
  await p1.locator('button:has-text("Áp dụng mode")').click();
  await page.waitForFunction(() => document.querySelector('section.port[data-port=p1] dd.speed').textContent.startsWith('10 Gb/s'));
  // resolve + apply IPv4
  await p1.locator('tr:has(td:text-is("IPv4")) + tr.nh-actions button:has-text("Resolve")').click();
  await p1.locator('.nh-out p.ok').waitFor();
  await p1.locator('tr:has(td:text-is("IPv4")) + tr.nh-actions button:has-text("Ghi xuống phần cứng")').click();
  await toastText(page, /đã ghi MAC next-hop/);
  await page.waitForFunction(() => /[0-9a-f]{2}:/.test(document.querySelector('section.port[data-port=p1] tbody tr td.mono').textContent));
  // MAC nhập tay sai → lỗi
  await p1.locator('input[name=mac6]').fill('khong-phai-mac');
  await p1.locator('tr:has(td:text-is("IPv6")) + tr.nh-actions button:has-text("Dùng MAC này")').click();
  await p1.locator('.nh-out p.error').waitFor();
  // ping
  await p1.locator('input[name=ping]').fill('10.0.1.1');
  await p1.locator('button:has-text("Ping")').click();
  await p1.locator('.ping-out p').filter({ hasText: 'gửi' }).waitFor();
  // neighbor
  await p1.locator('button:has-text("Xem bảng neighbor")').click();
  await p1.locator('table').nth(1).waitFor();
  // sửa địa chỉ: sai → lỗi gắn trường; đúng → lưu
  await p1.locator('input[name=ipv4]').fill('10.0.1.99');
  await p1.locator('button:has-text("Lưu địa chỉ")').click();
  await p1.locator('form.addr p.error').waitFor();
  await p1.locator('input[name=ipv4]').fill('10.0.1.20/24');
  await p1.locator('button:has-text("Lưu địa chỉ")').click();
  await toastText(page, /Đã lưu địa chỉ p1/);
  await page.waitForFunction(() => document.querySelector('section.port[data-port=p1] input[name=ipv4]').value === '10.0.1.20/24');
  await shot(page, '04-ports');
});

s.test('tạo bài đo: lỗi gắn đúng trường, estimate, form theo mode, lưu thành bản mới, lưu', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  await page.goto(base + '/#/new?id=builtin-throughput');
  await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  assert((await page.textContent('.estimate')).length > 0, 'có estimate');
  assert(await page.locator('.src .pill:has-text("chỉ đọc")').count() === 1, 'mẫu chỉ đọc');
  // giá trị sai → lỗi dưới đúng ô
  await page.fill('input[name="rate.start"]', '200');
  await page.waitForSelector('.field[data-path="/rate/start"].has-error .field-err p');
  await page.waitForSelector('text=✗');
  await shot(page, '05-editor-error');
  await page.fill('input[name="rate.start"]', '20');
  await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  assert(await page.locator('.has-error').count() === 0, 'hết lỗi');
  // thiếu trường con: bản giả trả lỗi ở /rate → gắn vào cả khối Tốc độ (engine thật: profile rfc2544 không bắt buộc rate)
  if (SERVER === 'apimock') {
    await page.fill('input[name="rate.start"]', '');
    await page.waitForSelector('fieldset[data-path="/rate"].has-error .field-err p');
    await page.fill('input[name="rate.start"]', '20');
    await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  }
  // danh sách kích thước sai
  await page.fill('input[name=sizes]', '64, abc');
  await page.waitForSelector('.field[data-path="/ip_sizes"].has-error');
  await page.click('button:has-text("Bộ khung RFC")');
  await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  eq(await page.inputValue('input[name=sizes]'), '64, 128, 256, 512, 1024, 1280, 1518', 'bộ khung RFC');
  // IPv6 đổi 64 → 82
  await page.selectOption('select[name=ip_version]', '6');
  await page.waitForFunction(() => document.querySelector('input[name=sizes]').value.startsWith('82,'));
  // đổi mode → khối riêng
  await page.selectOption('select[name=mode]', 'latency');
  await page.waitForSelector('fieldset[data-path="/latency"]');
  await page.selectOption('select[name="latency.rate_from"]', 'manual');
  await page.fill('input[name="latency.rate_pct"]', '50');
  await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  assert(await page.locator('fieldset[data-path="/throughput"]').count() === 0, 'latency tay không cần khối throughput');
  await page.selectOption('select[name=mode]', 'reset');
  await page.waitForSelector('input[name="reset.reset_types.power"]');
  await page.selectOption('select[name=mode]', 'throughput');
  // lưu thành bản mới
  await page.fill('input[name=name]', 'Thử nghiệm web');
  await page.click('button.save-new');
  await page.fill('input[name=save_name]', 'Cấu hình web A');
  await page.fill('textarea[name=save_desc]', 'tạo từ test');
  await page.click('.modal button:has-text("Lưu")');
  await toastText(page, /Đã lưu "Cấu hình web A"/);
  assert(/#\/new\?id=c-/.test(page.url()), 'URL chuyển sang id mới: ' + page.url());
  // trùng tên
  await page.click('button.save-new');
  await page.fill('input[name=save_name]', 'Cấu hình web A');
  await page.click('.modal button:has-text("Lưu")');
  await page.waitForSelector('.modal p.error:has-text("trùng tên")');
  await page.click('.modal button:has-text("Hủy")');
  // sửa và Lưu
  await page.fill('input[name=trial_s]', '15');
  await page.waitForSelector('.src .pill:has-text("chưa lưu")');
  await page.click('button.save');
  await toastText(page, /Đã lưu "Cấu hình web A"/);
  const id = new URL(page.url()).hash.split('id=')[1];
  const r = await apiCall(ctx, 'GET', '/configs/' + id);
  eq(r.body.config.trial_s, 15, 'trial_s đã lưu');
  eq(r.body.description, 'tạo từ test', 'mô tả');
  await shot(page, '06-editor');
});

s.test('cấu hình đã lưu: tìm, tải về, tải lên (trùng tên → đổi tên), file lỗi, kéo thả, nhân bản, đổi tên, xóa', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  const tpl = (await apiCall(ctx, 'GET', '/configs/builtin-throughput')).body.config;
  const made = await apiCall(ctx, 'POST', '/configs', { name: 'Router lab', description: 'mô tả', config: { ...tpl, name: 'Router lab' } });
  eq(made.status, 201, 'tạo cấu hình');
  await page.goto(base + '/#/configs');
  await page.waitForSelector('tr.cfg-row >> text=Router lab');
  // tìm
  await page.fill('input[name=q]', 'router');
  await page.waitForFunction(() => document.querySelectorAll('tr.cfg-row').length === 1);
  await page.fill('input[name=q]', '');
  await page.waitForFunction(() => document.querySelectorAll('tr.cfg-row').length > 1);
  // tải về
  const row = page.locator(`tr.cfg-row[data-id="${made.body.config.id}"]`);
  const [dl] = await Promise.all([page.waitForEvent('download'), row.locator('a:has-text("Tải về")').click()]);
  assert(dl.suggestedFilename().endsWith('.tput.json'), 'tên file ' + dl.suggestedFilename());
  const file = path.join(mkdtempSync(path.join(tmpdir(), 'tputweb-dl-')), dl.suggestedFilename());
  await dl.saveAs(file);
  const doc = JSON.parse(readFileSync(file, 'utf8'));
  eq(doc.kind, 'tput_test_config', 'kind');
  eq(doc.name, 'Router lab', 'name');
  // tải lên lại: trùng tên → đổi tên
  await page.setInputFiles('#cfg-file', file);
  await page.waitForSelector('.modal h2:has-text("Trùng tên")');
  await shot(page, '07-upload-conflict');
  await page.click('.modal button:has-text("Lưu với tên khác")');
  await page.waitForSelector('.upload-out p.ok');
  await page.waitForSelector('tr.cfg-row >> text=Router lab (2)');
  // ghi đè
  await page.setInputFiles('#cfg-file', file);
  await page.click('.modal button:has-text("Ghi đè")');
  await page.waitForSelector('.upload-out p.ok');
  // file lỗi: lỗi gắn đường dẫn trường, không lưu
  const bad = path.join(path.dirname(file), 'hong.tput.json');
  writeFileSync(bad, JSON.stringify({ ...doc, name: 'File hỏng', config: { ...doc.config, rate: { start: 500, step: 10, max: 100 }, trial_s: 0 } }));
  await page.setInputFiles('#cfg-file', bad);
  await page.waitForSelector('.upload-errors ul.errors li code');
  const errs = await page.locator('.upload-errors li code').allTextContents();
  assert(errs.some((e) => e.includes('rate')), 'có lỗi rate: ' + errs.join(','));
  assert(await page.locator('tr.cfg-row >> text=File hỏng').count() === 0, 'file lỗi không được lưu');
  await shot(page, '08-upload-errors');
  // file không phải JSON
  const junk = path.join(path.dirname(file), 'rac.json');
  writeFileSync(junk, 'không phải json');
  await page.setInputFiles('#cfg-file', junk);
  await page.waitForSelector('.upload-errors p.error');
  // kéo thả cấu hình trần (chỉ phần config)
  const bare = JSON.stringify({ ...doc.config, name: 'Kéo thả' });
  await page.evaluate((text) => {
    const dt = new DataTransfer();
    dt.items.add(new File([text], 'keo-tha.json', { type: 'application/json' }));
    document.querySelector('.drop').dispatchEvent(new DragEvent('drop', { dataTransfer: dt, bubbles: true, cancelable: true }));
  }, bare);
  await page.waitForSelector('tr.cfg-row >> text=Kéo thả');
  // nhân bản
  await row.locator('button:has-text("Nhân bản")').click();
  await page.fill('.modal input', 'Router lab bản sao');
  await page.click('.modal button:has-text("OK")');
  await page.waitForSelector('tr.cfg-row >> text=Router lab bản sao');
  // đổi tên
  await row.locator('button:has-text("Đổi tên")').click();
  await page.fill('.modal input', 'Router lab mới');
  await page.click('.modal button:has-text("OK")');
  await page.waitForSelector('tr.cfg-row >> text=Router lab mới');
  // mẫu không có nút xóa
  assert(await page.locator('tr.cfg-row.builtin button:has-text("Xóa")').count() === 0, 'mẫu không xóa được');
  // xóa
  await page.locator(`tr.cfg-row[data-id="${made.body.config.id}"] button:has-text("Xóa")`).click();
  await page.click('.modal button.danger:has-text("Xóa")');
  await page.waitForFunction((id) => !document.querySelector(`tr.cfg-row[data-id="${id}"]`), made.body.config.id);
  await shot(page, '09-configs');
});

s.test('chạy bài reset: trang đang chạy, hộp thoại người vận hành (cả sau khi tải lại trang), hoàn tất, kết quả', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  await page.goto(base + '/#/configs');
  await page.locator('tr.cfg-row[data-id="builtin-reset"] button:has-text("Chạy")').click();
  await page.waitForSelector('h1:has-text("Bài đo đang chạy")');
  await page.waitForSelector('.run-head h2');
  await page.waitForFunction(() => /#\d+/.test(document.querySelector('dd.cur-trial').textContent));
  await page.waitForSelector('.operator-dialog');
  assert((await page.textContent('.operator-dialog')).includes('reset phần cứng'), 'kiểu reset');
  const c1 = await page.textContent('.countdown');
  assert(/^\d+:\d\d$/.test(c1), 'đồng hồ đếm ngược ' + c1);
  await shot(page, '10-operator');
  // tải lại trang khi đang chờ: hộp thoại phải hiện lại
  await page.reload();
  await page.waitForSelector('.operator-dialog');
  // trang khác cũng thấy hộp thoại
  await page.goto(base + '/#/results');
  await page.waitForSelector('.operator-dialog');
  await page.click('.operator-dialog button:has-text("Đã reset xong")');
  await toastText(page, /Đã gửi xác nhận reset/);
  await page.waitForSelector('.operator-dialog', { state: 'detached' });
  await toastText(page, /Bài đo kết thúc: Hoàn tất/);
  await page.waitForSelector('tr.res-row >> text=Hoàn tất');
  await page.click('a.res-name');
  await page.waitForSelector('h2:has-text("Tóm tắt")');
  await page.goto(base + '/#/running');
  await page.waitForSelector('text=Không có bài đo nào đang chạy.');
});

s.test('dừng bài đo đang chạy', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  await page.goto(base + '/#/new?id=builtin-throughput');
  await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  await page.click('button.run');
  await page.waitForSelector('button.stop');
  await page.waitForSelector('.nav [data-route=running] .badge:not(.hidden)');
  await shot(page, '11-running');
  await page.click('button.stop');
  await page.click('.modal button.danger:has-text("Dừng")');
  await toastText(page, /Bài đo kết thúc: Đã dừng/);
  await page.waitForSelector('text=Không có bài đo nào đang chạy.');
  await page.waitForSelector('.nav [data-route=running] .badge.hidden', { state: 'attached' });
  // đang bận: chạy hai bài liền → bài thứ hai báo bận
  await apiCall(ctx, 'POST', '/tests', { config_id: 'builtin-reset' });
  await page.goto(base + '/#/new?id=builtin-latency');
  await page.waitForSelector('text=✓ Cấu hình hợp lệ');
  await page.click('button.run');
  await toastText(page, /bận/);
  ctx.allowProblem(/status of 409/);
});

s.test('mất kết nối WebSocket: báo mất, tự nối lại với since, không lỡ sự kiện', async (ctx) => {
  const { page, base } = ctx;
  const urls = [];
  const routes = [];
  await page.routeWebSocket(/\/api\/v1\/ws/, (ws) => {
    urls.push(ws.url());
    ws.connectToServer();
    routes.push(ws);
  });
  await login(page, base);
  await page.goto(base + '/#/running');
  await page.waitForSelector('text=Không có bài đo nào đang chạy.');
  // tạo sự kiện để seq > 0
  await apiCall(ctx, 'PUT', '/ports/p2/speed', { speed: '10g' });
  await page.waitForFunction(() => window.tputApp.events.lastSeq > 0);
  const seqBefore = await page.evaluate(() => window.tputApp.events.lastSeq);
  // cắt kết nối, trong lúc mất thì bắt đầu bài đo
  await routes[routes.length - 1].close({ code: 1006, reason: 'test' }).catch(() => routes[routes.length - 1].close());
  await page.waitForSelector('.conn[data-state=retry], .conn[data-state=connecting]');
  await shot(page, '12-ws-lost');
  await apiCall(ctx, 'POST', '/tests', { config_id: 'builtin-throughput' });
  await page.waitForSelector('.conn[data-state=open]', { timeout: 15000 });
  const last = urls[urls.length - 1];
  assert(urls.length >= 2, 'đã nối lại');
  assert(new URL(last).searchParams.get('since') === String(seqBefore), `nối lại với since=${seqBefore}: ${last}`);
  // sự kiện test_started phát lúc mất kết nối vẫn tới (lấy bù) → trang đang chạy hiện bài đo
  await page.waitForSelector('button.stop', { timeout: 10000 });
  // bản giả: mọi bài đo đều dừng chờ người vận hành; engine thật: throughput chạy tới xong
  if (SERVER === 'apimock') await page.waitForSelector('.operator-dialog', { timeout: 15000 });
  else await toastText(page, /Bài đo kết thúc/);
});

s.test('chi tiết kết quả và báo cáo cho mọi mode (dữ liệu mẫu C5)', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  const dir = path.join(ROOT, 'schema', 'examples');
  for (const f of readdirSync(dir).filter((x) => /^result\..*\.json$/.test(x))) {
    const res = JSON.parse(readFileSync(path.join(dir, f), 'utf8'));
    const id = res.test.id;
    await page.route(`**/api/v1/tests/${id}`, (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(res) }));
    await page.goto(base + '/#/result/' + id);
    await page.waitForSelector('h2:has-text("Tóm tắt")');
    const rows = await page.locator('table.summary tbody tr').count();
    eq(rows, Math.max(1, res.summary.length), `${f}: số dòng tóm tắt`);
    const mode = res.test.config.mode;
    if (mode === 'throughput') {
      assert(await page.locator('svg.chart').count() >= 3, `${f}: biểu đồ throughput/loss`);
      assert(await page.locator('svg.chart .ch-line').count() > 0, `${f}: có đường`);
    }
    if (res.results.some((r) => r.mode_result)) assert(await page.locator('.mode-block').count() > 0, `${f}: khối theo mode`);
    // histogram của lần thử đạt cao nhất (nếu có lần đạt)
    const anyPass = res.results.some((r) => Object.values(r.directions).some((d) => d.trials.some((t) => t.pass && t.histogram)));
    if (anyPass && mode === 'throughput') assert(await page.locator('svg.chart rect.ch-bar').count() > 0, `${f}: histogram`);
    // chọn kích thước khác
    if (res.results.length > 1) {
      await page.selectOption('select[name=size]', String(res.results.length - 1));
      await page.waitForSelector('table.trials');
    }
    if (f === 'result.throughput_binary.json' || f === 'result.latency.json') await shot(page, '13-result-' + mode);
    // báo cáo in được
    await page.goto(base + '/#/report/' + id);
    await page.waitForSelector('h2:has-text("Giới hạn lý thuyết")');
    if (f === 'result.throughput_binary.json') {
      await shot(page, '14-report');
      await page.emulateMedia({ media: 'print' });
      assert(!(await page.isVisible('header.top')), 'khi in ẩn thanh điều hướng');
      await page.emulateMedia({ media: 'screen' });
    }
  }
});

s.test('quyền xem: không có nút chạy/lưu/xóa, form cổng khóa', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  const r = await apiCall(ctx, 'PUT', '/users/xem1', { role: 'viewer', password: 'xem-ban-dau-1' });
  eq(r.status, 201, 'tạo viewer');
  await page.click('button:has-text("Đăng xuất")');
  await login(page, base, 'xem1', 'xem-ban-dau-1', 'xem-moi-12345');
  await page.goto(base + '/#/configs');
  await page.waitForSelector('tr.cfg-row');
  eq(await page.locator('button:has-text("Chạy")').count(), 0, 'không có nút Chạy');
  eq(await page.locator('.upload').count(), 0, 'không có tải lên');
  await page.goto(base + '/#/new?id=builtin-throughput');
  await page.waitForSelector('text=Tài khoản xem không chạy hay lưu được bài đo.');
  await page.goto(base + '/#/ports');
  assert(await page.locator('section.port[data-port=p1] select[name=speed]').isDisabled(), 'mode khóa');
  await page.goto(base + '/#/maintenance');
  eq(await page.locator('.tabs a:has-text("Tài khoản")').count(), 0, 'không có tab tài khoản');
});

s.test('bảo trì: selftest, hiệu chuẩn, nhật ký, tài khoản, token, mạng, HTTPS', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  await page.goto(base + '/#/maintenance?tab=selftest');
  await page.click('button:has-text("Chạy selftest")');
  await page.waitForSelector('.tab-body dl.kv, .tab-body table');
  await page.goto(base + '/#/maintenance?tab=calibration');
  await page.waitForSelector('button:has-text("Chạy hiệu chuẩn")');
  await page.fill('input[name=cal_sizes]', '46, 494');
  await page.click('button:has-text("Chạy hiệu chuẩn")');
  await toastText(page, /Đã hiệu chuẩn xong/);
  await page.goto(base + '/#/maintenance?tab=events');
  await page.waitForSelector('table.events');
  await apiCall(ctx, 'PUT', '/ports/p1/speed', { speed: '1g' });
  await page.waitForSelector('table.events td:text-is("speed_change")');
  await page.goto(base + '/#/maintenance?tab=users');
  await page.click('button:has-text("Thêm tài khoản")');
  await page.fill('input[name=user_name]', 'vanhanh1');
  await page.fill('input[name=user_pw]', 'vanhanh-123');
  await page.click('.modal button:has-text("Lưu")');
  await page.waitForSelector('td:text-is("vanhanh1")');
  await page.goto(base + '/#/maintenance?tab=tokens');
  await page.fill('input[name=token_name]', 'laptop');
  await page.click('button:has-text("Tạo token")');
  await page.waitForSelector('pre.token');
  assert((await page.textContent('pre.token')).startsWith('tput_'), 'token hiện một lần');
  await page.goto(base + '/#/maintenance?tab=network');
  await page.waitForSelector('input[name=https_port]');
  await page.goto(base + '/#/maintenance?tab=tls');
  // tput-apimock -plain không chạy HTTPS: trang báo lỗi rõ ràng thay vì thông tin chứng chỉ
  await page.waitForSelector('.tab-body:has-text("SHA-256"), .tab-body p.error:has-text("HTTPS")');
  ctx.allowProblem(/status of 404/);
  await page.goto(base + '/#/maintenance?tab=password');
  await page.fill('input[name=old]', NEW_PW);
  await page.fill('input[name=new]', NEW_PW + '2');
  await page.fill('input[name=again]', NEW_PW + '2');
  await page.click('form.pwform button[type=submit]');
  await toastText(page, /Đã đổi mật khẩu/);
  await shot(page, '15-maintenance');
});

s.test('bề rộng điện thoại: không tràn ngang ở mọi màn hình', async (ctx) => {
  const { page, base } = ctx;
  await login(page, base);
  const tpl = (await apiCall(ctx, 'GET', '/configs/builtin-throughput')).body.config;
  await apiCall(ctx, 'POST', '/configs', { name: 'Một cấu hình có tên khá dài để thử xuống dòng', description: 'mô tả dài '.repeat(8), config: tpl });
  const res = JSON.parse(readFileSync(path.join(ROOT, 'schema/examples/result.throughput_binary.json'), 'utf8'));
  await page.route(`**/api/v1/tests/${res.test.id}`, (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(res) }));
  for (const h of ['overview', 'ports', 'new?id=builtin-reset', 'configs', 'running', 'results', 'maintenance', 'result/' + res.test.id, 'report/' + res.test.id]) {
    await page.goto(base + '/#/' + h);
    await page.waitForSelector('main section.page');
    await page.waitForTimeout(150);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    assert(over <= 1, `#/${h} tràn ngang ${over}px`);
    await shot(page, '16-mobile-' + h.replace(/\W+/g, '_'));
  }
}, {});

const ok = await s.run(async (name) => {
  const mobile = name.startsWith('bề rộng điện thoại');
  return newCtx(name, mobile ? { device: pw.devices['iPhone 13'] ? { ...pw.devices['iPhone 13'], defaultBrowserType: undefined } : { viewport: { width: 390, height: 844 } } } : {});
});
await browser.close();
process.exit(ok ? 0 : 1);
