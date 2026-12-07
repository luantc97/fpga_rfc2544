// Khung chạy test trình duyệt: dựng tput-apimock (API thật, backend giả) phục vụ thư mục web/, mở Chromium qua
// Playwright, gom lỗi console/CSP và mọi yêu cầu ra ngoài host.
//
// Biến môi trường: SERVER=apimock (mặc định) | tputd (`tputd -sim`: engine thật trên phần cứng mô phỏng);
// APIMOCK / TPUTD (đường dẫn binary dựng sẵn; mặc định tự `go build`), HEADED=1 (mở cửa sổ),
// SHOTS=<thư mục> (lưu ảnh chụp từng màn hình), SIM_TIME_SCALE (tputd -sim, mặc định 200).

import { spawn, execFileSync } from 'node:child_process';
import { createRequire } from 'node:module';
import { mkdtempSync, mkdirSync } from 'node:fs';
import { tmpdir } from 'node:os';
import net from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const require = createRequire(import.meta.url);

export const HERE = path.dirname(fileURLToPath(import.meta.url));
export const WEB = path.resolve(HERE, '../..');
export const ROOT = path.resolve(WEB, '..');
export const ADMIN_PW = 'adminadmin';

export function loadPlaywright() {
  for (const name of ['playwright', 'playwright-core', '@playwright/test']) {
    try {
      return require(name);
    } catch {
      /* thử tên khác */
    }
  }
  throw new Error('Không tìm thấy Playwright (npm i playwright, hoặc đặt NODE_PATH tới thư mục node_modules có playwright)');
}

function freePort() {
  return new Promise((resolve, reject) => {
    const s = net.createServer();
    s.listen(0, '127.0.0.1', () => {
      const p = s.address().port;
      s.close(() => resolve(p));
    });
    s.on('error', reject);
  });
}

export const SERVER = process.env.SERVER || 'apimock';

export function buildMock() {
  const env = SERVER === 'tputd' ? process.env.TPUTD : process.env.APIMOCK;
  if (env) return env;
  const out = path.join(mkdtempSync(path.join(tmpdir(), 'tputweb-bin-')), SERVER === 'tputd' ? 'tputd' : 'tput-apimock');
  execFileSync('go', ['build', '-o', out, SERVER === 'tputd' ? './cmd/tputd' : './cmd/tput-apimock'], { cwd: path.join(ROOT, 'sw'), stdio: 'inherit' });
  return out;
}

/** Chạy một server mới (trạng thái riêng): tput-apimock hoặc tputd -sim. Trả {base, adminPw, stop()}. */
export async function startMock(bin, { auto = '300ms' } = {}) {
  const port = await freePort();
  const dir = mkdtempSync(path.join(tmpdir(), 'tputweb-state-'));
  mkdirSync(dir, { recursive: true });
  const args = SERVER === 'tputd'
    ? ['-sim', '-plain', '-listen', `127.0.0.1:${port}`, '-data', dir, '-config', path.join(dir, 'tputd.json'),
      '-socket', path.join(dir, 'tputd.sock'), '-webdir', WEB, '-sim-time-scale', process.env.SIM_TIME_SCALE || '200']
    : ['-plain', '-listen', `127.0.0.1:${port}`, '-admin-password', ADMIN_PW, '-webdir', WEB, '-auto', auto, '-dir', dir];
  const proc = spawn(bin, args, { stdio: ['ignore', 'pipe', 'pipe'] });
  let log = '';
  proc.stderr.on('data', (d) => { log += d; });
  proc.stdout.on('data', (d) => { log += d; });
  const base = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 150; i++) {
    try {
      const r = await fetch(base + '/api/v1/status');
      if (r.status === 401) {
        let adminPw = ADMIN_PW;
        if (SERVER === 'tputd') {
          const m = /mật khẩu ban đầu[^:]*:\s*(\S+)/.exec(log);
          if (!m) throw new Error('không đọc được mật khẩu admin ban đầu: ' + log);
          adminPw = m[1];
        }
        return { base, dir, adminPw, stop: () => proc.kill('SIGINT'), log: () => log };
      }
    } catch (e) {
      if (/mật khẩu admin/.test(String(e.message))) throw e;
    }
    await new Promise((r) => setTimeout(r, 100));
  }
  proc.kill();
  throw new Error(`${SERVER} không khởi động: ` + log);
}

/** Bộ test tuần tự rất nhỏ. */
export class Suite {
  constructor() {
    this.tests = [];
    this.failed = 0;
  }

  test(name, fn) {
    this.tests.push({ name, fn });
  }

  async run(ctxFactory) {
    for (const t of this.tests) {
      const t0 = Date.now();
      let ctx;
      try {
        ctx = await ctxFactory(t.name);
        await t.fn(ctx);
        const bad = ctx.problems();
        if (bad.length) throw new Error('lỗi trình duyệt:\n  ' + bad.join('\n  '));
        console.log(`ok   ${t.name} (${Date.now() - t0} ms)`);
      } catch (e) {
        this.failed++;
        console.log(`FAIL ${t.name}\n     ${String(e && e.stack ? e.stack : e).split('\n').slice(0, 6).join('\n     ')}`);
        if (ctx && ctx.page && process.env.SHOTS) {
          await ctx.page.screenshot({ path: path.join(process.env.SHOTS, 'FAIL-' + t.name.replace(/\W+/g, '_') + '.png'), fullPage: true }).catch(() => {});
        }
      } finally {
        if (ctx) await ctx.close().catch(() => {});
      }
    }
    console.log(`\n${this.tests.length - this.failed}/${this.tests.length} PASS`);
    return this.failed === 0;
  }
}

export function assert(cond, msg) {
  if (!cond) throw new Error('assert: ' + msg);
}

export function eq(a, b, msg) {
  if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(`assert ${msg}: ${JSON.stringify(a)} != ${JSON.stringify(b)}`);
}
