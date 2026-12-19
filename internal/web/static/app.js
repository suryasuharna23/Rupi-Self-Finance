'use strict';

// Everything the server sends is put on the page with textContent, never as
// HTML, so a transaction description cannot inject markup.

const SVG = 'http://www.w3.org/2000/svg';
const REFRESH_MS = 15000;
const CHAT_KEY = 'rupi.chat'; // sessionStorage: gone when the tab closes
const MAX_SAVED = 60;

const $ = (id) => document.getElementById(id);

function el(tag, props, ...kids) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (k === 'class') node.className = v;
    else if (k === 'text') node.textContent = v;
    else node.setAttribute(k, v);
  }
  for (const kid of kids) if (kid) node.append(kid);
  return node;
}

function svg(tag, attrs, text) {
  const node = document.createElementNS(SVG, tag);
  for (const [k, v] of Object.entries(attrs || {})) node.setAttribute(k, String(v));
  if (text !== undefined) node.textContent = text;
  return node;
}

// ---------- formatting ----------

const number = new Intl.NumberFormat('id-ID');
const rupiah = (n) => 'Rp' + number.format(n);
const signed = (n) => (n < 0 ? '−' : n > 0 ? '+' : '') + rupiah(Math.abs(n));

// Axis ticks: whole numbers under 10.000, compact (10rb, 1,5jt) from there on.
function compact(n) {
  if (n < 10000) return number.format(n);
  const [div, unit] = n >= 1e6 ? [1e6, 'jt'] : [1e3, 'rb'];
  return number.format(Math.round((n / div) * 10) / 10) + unit;
}

function monthLabel(year, month) {
  return new Date(year, month - 1, 1).toLocaleDateString('id-ID', { month: 'long', year: 'numeric' });
}

function dayLabel(iso) {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(y, m - 1, d).toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', month: 'short' });
}

function whenLabel(iso, timeZone) {
  try {
    return new Date(iso).toLocaleString('id-ID', { timeZone, day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  } catch {
    return new Date(iso).toLocaleString('id-ID', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
  }
}

// ---------- talking to the server ----------

class ApiError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

async function api(path, { method = 'GET', body } = {}) {
  let res;
  try {
    res = await fetch(path, {
      method,
      credentials: 'same-origin',
      headers: body ? { 'Content-Type': 'application/json' } : undefined,
      body: body ? JSON.stringify(body) : undefined,
    });
  } catch {
    setOffline(true);
    throw new ApiError(0, 'Tidak ada koneksi. Coba lagi nanti.');
  }
  setOffline(false);
  if (res.status === 204) return null;
  let data = null;
  try {
    data = await res.json();
  } catch {
    /* an error page without JSON */
  }
  if (!res.ok) {
    if (res.status === 401 && path !== '/api/login') showLogin();
    throw new ApiError(res.status, (data && data.error) || 'Ada masalah. Coba lagi sebentar.');
  }
  return data;
}

function setOffline(offline) {
  $('net').hidden = !offline;
}

// ---------- screens ----------

const state = {
  me: null,
  tab: 'chat',
  month: null, // {year, month} on screen
  current: null, // {year, month} the server calls "now"
  dashToken: 0,
  chat: [],
  busy: false,
  timer: null,
  dash: null,
};

function show(which) {
  $('boot').hidden = true;
  $('login').hidden = which !== 'login';
  $('app').hidden = which !== 'app';
}

function showLogin() {
  stopRefresh();
  state.me = null;
  state.chat = [];
  state.dash = null;
  sessionStorage.removeItem(CHAT_KEY);
  $('log').replaceChildren();
  show('login');
  $('code').value = '';
  $('code').focus();
}

function showApp(me) {
  state.me = me;
  $('who').textContent = me.name;
  show('app');
  restoreChat();
  if (state.chat.length === 0) {
    addBot([{ text: `Halo ${me.name}! Tulis pengeluaranmu seperti di Telegram, misalnya "bakso 15rb sama es teh goceng". Ketik /bantuan untuk contoh lain.` }], false);
  }
  setTab(state.tab);
}

function setTab(tab) {
  state.tab = tab;
  for (const t of ['chat', 'dash']) {
    $('view-' + t).hidden = t !== tab;
    $('tab-' + t).setAttribute('aria-selected', String(t === tab));
  }
  if (tab === 'dash') {
    loadDashboard();
    startRefresh();
  } else {
    stopRefresh();
  }
}

// ---------- login ----------

$('login-form').addEventListener('submit', async (e) => {
  e.preventDefault();
  const button = e.submitter || e.target.querySelector('button');
  $('login-error').textContent = '';
  button.disabled = true;
  try {
    const me = await api('/api/login', { method: 'POST', body: { code: $('code').value } });
    $('code').value = '';
    showApp(me);
  } catch (err) {
    $('login-error').textContent = err.message;
  } finally {
    button.disabled = false;
  }
});

$('logout').addEventListener('click', async () => {
  try {
    await api('/api/logout', { method: 'POST' });
  } catch {
    /* showLogin clears what is on this device either way */
  }
  showLogin();
});

// ---------- chat ----------

function newId() {
  if (self.crypto && crypto.randomUUID) return crypto.randomUUID();
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), (b) => b.toString(16).padStart(2, '0')).join('');
}

function saveChat() {
  const keep = state.chat.slice(-MAX_SAVED).map((m) => ({ who: m.who, text: m.text, fail: m.fail }));
  try {
    sessionStorage.setItem(CHAT_KEY, JSON.stringify(keep));
  } catch {
    /* storage may be full or blocked; the chat still works */
  }
}

function restoreChat() {
  if (state.chat.length > 0) return;
  try {
    const saved = JSON.parse(sessionStorage.getItem(CHAT_KEY) || '[]');
    for (const m of saved) renderMessage(m); // buttons are not restored: an old button would act on an old message
    state.chat = saved;
  } catch {
    sessionStorage.removeItem(CHAT_KEY);
  }
}

function renderMessage(m) {
  const box = el('div', { class: 'msg ' + m.who });
  box.append(el('div', { class: 'bubble' + (m.fail ? ' fail' : ''), text: m.text }));
  if (m.buttons && m.buttons.length) {
    const group = el('div', { class: 'choices' });
    for (const row of m.buttons) {
      for (const b of row) {
        const btn = el('button', { type: 'button', text: b.text });
        btn.addEventListener('click', () => {
          for (const other of group.querySelectorAll('button')) other.disabled = true; // one press per message
          send({ callback_data: b.data }, b.text);
        });
        group.append(btn);
      }
    }
    box.append(group);
  }
  $('log').append(box);
  $('log').scrollTop = $('log').scrollHeight;
  return box;
}

function addMe(text) {
  const m = { who: 'me', text };
  state.chat.push(m);
  renderMessage(m);
  saveChat();
}

function addBot(messages, save = true) {
  for (const msg of messages) {
    const m = { who: 'bot', text: msg.text, buttons: msg.buttons };
    state.chat.push(m);
    renderMessage(m);
  }
  if (save) saveChat();
}

function addFailure(text) {
  const m = { who: 'bot', text, fail: true };
  state.chat.push(m);
  renderMessage(m);
  saveChat();
}

async function send(payload, shown) {
  if (state.busy) return;
  state.busy = true;
  $('send').disabled = true;
  addMe(shown || payload.text);
  const typing = renderMessage({ who: 'bot', text: 'Rupi mengetik…' });
  typing.firstChild.classList.add('typing');
  try {
    const out = await api('/api/chat', { method: 'POST', body: { id: newId(), ...payload } });
    typing.remove();
    addBot(out.messages);
    state.dash = null; // the numbers on the dashboard may have changed
  } catch (err) {
    typing.remove();
    addFailure(err.message);
    if (payload.text) $('message').value = payload.text; // keep what was typed, so it can be sent again
  } finally {
    state.busy = false;
    $('send').disabled = false;
    $('message').focus();
  }
}

$('chat-form').addEventListener('submit', (e) => {
  e.preventDefault();
  const text = $('message').value.trim();
  if (!text || state.busy) return;
  $('message').value = '';
  send({ text });
});

// ---------- dashboard ----------

function stopRefresh() {
  clearInterval(state.timer);
  state.timer = null;
}

function startRefresh() {
  stopRefresh();
  state.timer = setInterval(() => {
    if (document.visibilityState === 'visible' && state.tab === 'dash') loadDashboard({ quiet: true });
  }, REFRESH_MS);
}

document.addEventListener('visibilitychange', () => {
  if (document.visibilityState === 'visible' && state.me && state.tab === 'dash') loadDashboard({ quiet: true });
});

async function loadDashboard({ quiet = false } = {}) {
  const token = ++state.dashToken;
  const query = state.month ? `?month=${state.month.year}-${String(state.month.month).padStart(2, '0')}` : '';
  if (!quiet && !state.dash) $('dash-note').textContent = 'Memuat…';
  try {
    const d = await api('/api/dashboard' + query);
    if (token !== state.dashToken) return; // a newer request is on its way
    if (!state.month) state.current = { year: d.year, month: d.month };
    state.month = { year: d.year, month: d.month };
    state.dash = d;
    renderDashboard(d);
    $('dash-note').textContent = '';
  } catch (err) {
    if (token === state.dashToken) $('dash-note').textContent = err.message;
  }
}

function shiftMonth(delta) {
  const { year, month } = state.month;
  const d = new Date(year, month - 1 + delta, 1);
  state.month = { year: d.getFullYear(), month: d.getMonth() + 1 };
  state.dash = null;
  loadDashboard();
}

$('prev').addEventListener('click', () => shiftMonth(-1));
$('next').addEventListener('click', () => shiftMonth(1));

function renderDashboard(d) {
  $('month-label').textContent = monthLabel(d.year, d.month);
  const cur = state.current;
  $('next').disabled = !!cur && d.year === cur.year && d.month === cur.month;

  const net = d.income - d.expense;
  $('t-expense').textContent = rupiah(d.expense);
  $('t-income').textContent = rupiah(d.income);
  const netNode = $('t-net');
  netNode.textContent = net === 0 ? rupiah(0) : signed(net);
  netNode.classList.toggle('pos', net > 0);

  renderCategories(d);
  renderDays(d);
  renderRecent(d);
}

// Ranked bars for magnitude: one hue, largest first, the value at the tip of the bar.
function renderCategories(d) {
  const box = $('cats');
  const table = $('cats-table');
  box.replaceChildren();
  table.replaceChildren();
  if (d.categories.length === 0) {
    box.append(el('p', { class: 'empty', text: 'Belum ada pengeluaran bulan ini.' }));
    return;
  }
  const max = Math.max(...d.categories.map((c) => c.amount));
  const total = d.categories.reduce((s, c) => s + c.amount, 0);
  const rows = el('tbody');
  for (const c of d.categories) {
    const share = Math.round((c.amount / total) * 100);
    const bar = el('div', { class: 'cat-bar' });
    bar.style.width = `${Math.max((c.amount / max) * 70, 0.5)}%`; // the longest bar leaves room for its value
    box.append(
      el('div', { class: 'cat-row' },
        el('div', { class: 'cat-name', text: c.name }),
        el('div', { class: 'cat-line' }, bar, el('span', { class: 'cat-value', text: rupiah(c.amount) })),
        el('div', { class: 'cat-meta', text: `${c.count} transaksi · ${share}%` }))
    );
    rows.append(el('tr', {}, el('td', { text: c.name }), el('td', { class: 'num', text: rupiah(c.amount) }),
      el('td', { class: 'num', text: String(c.count) }), el('td', { class: 'num', text: share + '%' })));
  }
  table.append(
    el('thead', {}, el('tr', {}, el('th', { text: 'Kategori' }), el('th', { class: 'num', text: 'Jumlah' }),
      el('th', { class: 'num', text: 'Transaksi' }), el('th', { class: 'num', text: 'Porsi' }))),
    rows
  );
}

// Round a maximum up to 1, 2, or 5 times a power of ten, for clean axis ticks.
function niceMax(v) {
  if (v <= 0) return 1;
  const pow = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 5, 10]) if (v <= m * pow) return m * pow;
  return 10 * pow;
}

// A column with a square base and a 4px rounded top.
function columnPath(x, y, w, h) {
  const r = Math.min(4, w / 2, h);
  return `M${x} ${y + h}V${y + r}Q${x} ${y} ${x + r} ${y}H${x + w - r}Q${x + w} ${y} ${x + w} ${y + r}V${y + h}Z`;
}

function renderDays(d) {
  const box = $('days');
  const table = $('days-table');
  box.replaceChildren();
  table.replaceChildren();

  const tableRows = el('tbody');
  for (const day of d.days) {
    tableRows.append(el('tr', {}, el('td', { text: dayLabel(day.date) }),
      el('td', { class: 'num', text: rupiah(day.expense) }), el('td', { class: 'num', text: rupiah(day.income) })));
  }
  table.append(el('thead', {}, el('tr', {}, el('th', { text: 'Tanggal' }), el('th', { class: 'num', text: 'Pengeluaran' }),
    el('th', { class: 'num', text: 'Pemasukan' }))), tableRows);

  const peak = Math.max(0, ...d.days.map((x) => x.expense));
  if (peak === 0) {
    box.append(el('p', { class: 'empty', text: 'Belum ada pengeluaran bulan ini.' }));
    return;
  }

  const W = Math.max(box.clientWidth, 280);
  const H = 190;
  const m = { left: 44, right: 6, top: 18, bottom: 22 };
  const pw = W - m.left - m.right;
  const ph = H - m.top - m.bottom;
  const top = niceMax(peak);
  const y = (v) => m.top + ph - (v / top) * ph;
  const slot = pw / d.days.length;
  const bw = Math.min(24, Math.max(slot - 2, 2)); // a 2px gap between neighbours, never wider than 24px

  const s = svg('svg', { width: W, height: H, viewBox: `0 0 ${W} ${H}`, role: 'img',
    'aria-label': `Pengeluaran per hari, ${monthLabel(d.year, d.month)}. Puncaknya ${rupiah(peak)}. Lihat tabel di bawah untuk semua hari.` });

  for (const v of [0, top / 2, top]) {
    s.append(svg('line', { class: v === 0 ? 'axis' : 'grid', x1: m.left, x2: W - m.right, y1: y(v), y2: y(v) }));
    s.append(svg('text', { class: 'tick', x: m.left - 6, y: y(v) + 4, 'text-anchor': 'end' }, compact(v)));
  }
  d.days.forEach((day, i) => {
    const day1 = i + 1;
    if (day1 === 1 || day1 % 7 === 1) {
      s.append(svg('text', { class: 'tick', x: m.left + i * slot + slot / 2, y: H - 6, 'text-anchor': 'middle' }, String(day1)));
    }
  });

  const tip = el('div', { class: 'tip', role: 'status' });
  tip.hidden = true;
  const cols = [];
  d.days.forEach((day, i) => {
    const cx = m.left + i * slot + slot / 2;
    const h = (day.expense / top) * ph;
    if (h > 0) {
      const col = svg('path', { class: 'col', d: columnPath(cx - bw / 2, y(day.expense), bw, h) });
      s.append(col);
      cols[i] = col;
      if (day.expense === peak) s.append(svg('text', { class: 'peak', x: cx, y: y(day.expense) - 5, 'text-anchor': 'middle' }, compact(day.expense)));
    }
  });
  // Hit targets are whole columns of the plot, much bigger than the bars.
  d.days.forEach((day, i) => {
    const hit = svg('rect', { class: 'hit', x: m.left + i * slot, y: m.top, width: slot, height: ph });
    const show = () => {
      cols.forEach((c) => c && c.classList.remove('hot'));
      if (cols[i]) cols[i].classList.add('hot');
      const lines = [el('strong', { text: dayLabel(day.date) }), el('span', { text: `Pengeluaran ${rupiah(day.expense)}` })];
      if (day.income > 0) lines.push(el('span', { text: `Pemasukan ${rupiah(day.income)}` }));
      tip.replaceChildren(...lines);
      tip.hidden = false;
      // Beside the column, never over it: on the right when there is room, else on the left.
      const cx = m.left + i * slot + slot / 2;
      const right = cx + bw / 2 + 8;
      const left = right + tip.offsetWidth <= W ? right : Math.max(cx - bw / 2 - 8 - tip.offsetWidth, 0);
      tip.style.left = `${left}px`;
      tip.style.top = `${Math.min(Math.max(y(day.expense) - 4, 0), H - m.bottom - tip.offsetHeight)}px`;
    };
    const hide = () => {
      tip.hidden = true;
      cols.forEach((c) => c && c.classList.remove('hot'));
    };
    hit.addEventListener('pointerenter', show);
    hit.addEventListener('pointerdown', show);
    hit.addEventListener('pointerleave', hide);
    s.append(hit);
  });
  box.append(s, tip);
}

function renderRecent(d) {
  const list = $('recent');
  list.replaceChildren();
  if (d.recent.length === 0) {
    list.append(el('li', { class: 'empty', text: 'Belum ada transaksi bulan ini.' }));
    return;
  }
  for (const t of d.recent) {
    const income = t.type === 'income';
    const amount = el('span', { class: 'tx-amount' + (income ? ' income' : ''), text: (income ? '+' : '−') + rupiah(t.amount) });
    list.append(el('li', {},
      el('span', {}, el('span', { class: 'tx-desc', text: t.description || t.category }),
        el('span', { class: 'tx-meta', text: `${t.category} · ${whenLabel(t.occurred_at, d.timezone)}` })),
      amount));
  }
}

// Draw the columns again when the width changes (rotating a phone, resizing a window).
let resizeFrame = 0;
let drawnWidth = 0;
new ResizeObserver(() => {
  cancelAnimationFrame(resizeFrame);
  resizeFrame = requestAnimationFrame(() => {
    const width = $('days').clientWidth;
    if (width === drawnWidth || !state.dash || state.tab !== 'dash') return;
    drawnWidth = width;
    renderDays(state.dash);
  });
}).observe($('days'));

// ---------- tabs and start ----------

$('tab-chat').addEventListener('click', () => setTab('chat'));
$('tab-dash').addEventListener('click', () => setTab('dash'));

async function boot() {
  try {
    showApp(await api('/api/me'));
  } catch (err) {
    if (err.status === 401) return; // api() already showed the login
    $('boot').hidden = false;
    $('boot').textContent = err.message + ' Muat ulang halaman untuk mencoba lagi.';
  }
}

if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('/sw.js').catch(() => { /* the app works without it */ });
}
boot();
