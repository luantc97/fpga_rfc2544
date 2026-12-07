// Đăng nhập và đổi mật khẩu bắt buộc lần đầu (SEC-02, SEC-03, SEC-06).

import { post, put, errorText } from '../api.js';
import { h } from '../dom.js';

export function renderLogin(onDone) {
  const name = h('input', { name: 'name', autocomplete: 'username', required: true, value: '' });
  const pw = h('input', { name: 'password', type: 'password', autocomplete: 'current-password', required: true });
  const msg = h('p.error', { role: 'alert' });
  const btn = h('button.primary', { type: 'submit' }, 'Đăng nhập');
  const form = h('form.login', {
    onsubmit: async (e) => {
      e.preventDefault();
      msg.textContent = '';
      btn.disabled = true;
      try {
        const me = await post('/auth/login', { name: name.value.trim(), password: pw.value }, { quiet: true });
        await onDone(me);
      } catch (err) {
        if (err.code === 'locked') {
          const m = err.retryAfter ? Math.ceil(err.retryAfter / 60) : 5;
          msg.textContent = `Sai mật khẩu quá nhiều lần. Thử lại sau khoảng ${m} phút.`;
        } else if (err.status === 401) msg.textContent = 'Sai tên hoặc mật khẩu.';
        else msg.textContent = errorText(err);
        pw.value = '';
        pw.focus();
      } finally {
        btn.disabled = false;
      }
    },
  },
  h('h1', 'Máy đo RFC 2544'),
  h('label', 'Tên đăng nhập', name),
  h('label', 'Mật khẩu', pw),
  msg,
  btn,
  h('p.muted', 'Lần đầu dùng máy: tài khoản admin, mật khẩu in trên nhãn hoặc console lúc cài.'));
  setTimeout(() => name.focus(), 0);
  return h('div.center', form);
}

/** Form đổi mật khẩu; dùng cả cho lần đầu (bắt buộc) và trang Bảo trì. */
export function passwordForm(onDone, opts = {}) {
  const oldPw = h('input', { type: 'password', autocomplete: 'current-password', required: true, name: 'old' });
  const newPw = h('input', { type: 'password', autocomplete: 'new-password', required: true, minlength: '8', name: 'new' });
  const again = h('input', { type: 'password', autocomplete: 'new-password', required: true, minlength: '8', name: 'again' });
  const msg = h('p.error', { role: 'alert' });
  const btn = h('button.primary', { type: 'submit' }, 'Đổi mật khẩu');
  return h('form.pwform', {
    onsubmit: async (e) => {
      e.preventDefault();
      msg.textContent = '';
      if (newPw.value.length < 8) {
        msg.textContent = 'Mật khẩu mới cần ít nhất 8 ký tự.';
        return;
      }
      if (newPw.value !== again.value) {
        msg.textContent = 'Hai lần nhập mật khẩu mới không khớp.';
        return;
      }
      btn.disabled = true;
      try {
        const me = await put('/auth/password', { old_password: oldPw.value, new_password: newPw.value }, { quiet: true });
        await onDone(me);
      } catch (err) {
        msg.textContent = err.status === 401 ? 'Mật khẩu hiện tại không đúng.' : errorText(err);
      } finally {
        btn.disabled = false;
      }
    },
  },
  opts.title ? h('h1', opts.title) : null,
  opts.intro ? h('p', opts.intro) : null,
  h('label', 'Mật khẩu hiện tại', oldPw),
  h('label', 'Mật khẩu mới (ít nhất 8 ký tự)', newPw),
  h('label', 'Nhập lại mật khẩu mới', again),
  msg,
  btn);
}

export function renderForcedPassword(me, onDone) {
  const f = passwordForm(onDone, {
    title: 'Đổi mật khẩu',
    intro: `Tài khoản ${me.name} đang dùng mật khẩu ban đầu. Hãy đặt mật khẩu mới trước khi dùng máy đo.`,
  });
  f.classList.add('login');
  return h('div.center', f);
}
