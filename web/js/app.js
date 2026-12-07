// Trạng thái dùng chung của ứng dụng: người dùng, trạng thái máy, luồng sự kiện.

import { get } from './api.js';
import { EventStream } from './events.js';

const RANK = { viewer: 1, operator: 2, admin: 3 };

export const app = {
  me: null, // {name, role, kind, must_change_password}
  status: null, // GET /status
  events: new EventStream(),
  statusListeners: new Set(),

  /** Người đang đăng nhập có ít nhất vai trò role không. */
  can(role) {
    return !!this.me && (RANK[this.me.role] || 0) >= (RANK[role] || 99);
  },

  navigate(hash) {
    if (location.hash === hash) window.dispatchEvent(new HashChangeEvent('hashchange'));
    else location.hash = hash;
  },

  async refreshStatus() {
    this.status = await get('/status');
    for (const fn of this.statusListeners) fn(this.status);
    return this.status;
  },

  onStatus(fn) {
    this.statusListeners.add(fn);
    return () => this.statusListeners.delete(fn);
  },

  variant() {
    return (this.status && this.status.device && this.status.device.variant) || '10g';
  },
};
