// Luồng sự kiện WebSocket (C4 §5) có tự nối lại và lấy bù theo seq.
//
// - Mở /api/v1/ws?since=<seq cuối> để không lỡ sự kiện giữa lúc tải trạng thái và lúc mở socket.
// - Mất kết nối: thử lại với thời gian chờ tăng dần (1 s … 15 s), luôn kèm since = seq cuối đã nhận.
// - Bản tin {"seq": 0, "type": "resync"}: sự kiện cần đã rơi khỏi vòng đệm → phát 'resync' để các màn hình tải lại.
// - Sự kiện có seq ≤ seq cuối (gửi lặp khi lấy bù) bị bỏ.

export class EventStream {
  constructor({ base = '/api/v1', WebSocketImpl = globalThis.WebSocket, location = globalThis.location } = {}) {
    this.base = base;
    this.WS = WebSocketImpl;
    this.location = location;
    this.lastSeq = 0;
    this.ws = null;
    this.state = 'closed'; // closed | connecting | open | retry
    this.handlers = new Map();
    this.retryMs = 1000;
    this.timer = null;
    this.stopped = true;
  }

  /** on('trial_done', fn), on('*', fn) cho mọi sự kiện, on('state', fn), on('resync', fn). */
  on(type, fn) {
    if (!this.handlers.has(type)) this.handlers.set(type, new Set());
    this.handlers.get(type).add(fn);
    return () => this.handlers.get(type).delete(fn);
  }

  emit(type, payload) {
    for (const fn of this.handlers.get(type) || []) {
      try {
        fn(payload);
      } catch (e) {
        console.error('xử lý sự kiện', type, e);
      }
    }
  }

  setState(s) {
    if (this.state !== s) {
      this.state = s;
      this.emit('state', s);
    }
  }

  url() {
    const l = this.location;
    const proto = l.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${proto}//${l.host}${this.base}/ws?since=${this.lastSeq}`;
  }

  start(since) {
    if (typeof since === 'number' && since > this.lastSeq) this.lastSeq = since;
    this.stopped = false;
    this.connect();
  }

  stop() {
    this.stopped = true;
    clearTimeout(this.timer);
    if (this.ws) {
      const ws = this.ws;
      this.ws = null;
      ws.onclose = null;
      try {
        ws.close();
      } catch {
        /* bỏ qua */
      }
    }
    this.setState('closed');
  }

  connect() {
    clearTimeout(this.timer);
    if (this.stopped) return;
    this.setState('connecting');
    let ws;
    try {
      ws = new this.WS(this.url());
    } catch {
      this.scheduleRetry();
      return;
    }
    this.ws = ws;
    ws.onopen = () => {
      this.retryMs = 1000;
      this.setState('open');
    };
    ws.onmessage = (m) => this.handleMessage(m.data);
    ws.onclose = () => {
      if (this.ws === ws) this.ws = null;
      this.scheduleRetry();
    };
    ws.onerror = () => {
      /* onclose theo sau */
    };
  }

  scheduleRetry() {
    if (this.stopped) {
      this.setState('closed');
      return;
    }
    this.setState('retry');
    this.timer = setTimeout(() => this.connect(), this.retryMs);
    this.retryMs = Math.min(this.retryMs * 2, 15000);
  }

  handleMessage(text) {
    let ev;
    try {
      ev = JSON.parse(text);
    } catch {
      return;
    }
    if (!ev || typeof ev !== 'object') return;
    if (ev.type === 'resync') {
      this.emit('resync', ev);
      return;
    }
    if (typeof ev.seq === 'number') {
      if (ev.seq <= this.lastSeq) return;
      this.lastSeq = ev.seq;
    }
    this.emit(ev.type, ev);
    this.emit('*', ev);
  }
}

// Dữ liệu của từng loại sự kiện chưa được hợp đồng C4 mô tả (Q-54): đọc mềm dẻo, chấp nhận cả số lẫn map theo cổng/chiều.

/** Tổng một giá trị là số hoặc map {p1: n, p2: m}. */
export function sumMaybe(v) {
  if (typeof v === 'number') return v;
  if (v && typeof v === 'object') return Object.values(v).reduce((a, b) => a + (typeof b === 'number' ? b : 0), 0);
  return null;
}

/** Mô tả mức tốc độ: số → "50 %", map chiều → "p1 → p2 50 %, p2 → p1 40 %". */
export function rateText(v, pctFn) {
  if (typeof v === 'number') return pctFn(v);
  if (v && typeof v === 'object') {
    const vals = Object.values(v).filter((x) => typeof x === 'number');
    if (vals.length && vals.every((x) => x === vals[0])) return pctFn(vals[0]);
    return Object.entries(v)
      .map(([k, x]) => `${k.replace('_to_', ' → ')} ${pctFn(x)}`)
      .join(', ');
  }
  return '—';
}
