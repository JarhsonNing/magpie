'use strict';
const find = selector => document.querySelector(selector);
const view = find('#view');
const embeddedStage = find('#embedded-stage');
const embeddedFrames = new Map();
const message = find('#message');
const panel = new URLSearchParams(location.search).get('mode') === 'panel';
const desktop = !window.bootPrefs?.web;
const rawVersion = String(window.bootPrefs?.version || '').trim();
const runtime = desktop ? import('/wails/runtime.js').catch(() => null) : Promise.resolve(null);

function shortVersion(v = rawVersion) {
  if (!v) return '';
  if (v === 'dev') return 'dev';
  const match = v.match(/^v?(\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?)/);
  if (match) return 'v' + match[1].replace(/-\d+-g[0-9a-f]+(-dirty)?$/i, '');
  return v;
}

function applyVersion(node) {
  if (!node) return;
  const label = shortVersion();
  node.textContent = label;
  node.title = rawVersion || label;
  node.hidden = !label;
}

applyVersion(find('#app-version'));
let session;
let page = 'Account';
let period = '7d';
let revision = 0;
let writing = false;

function element(tag, className, ...children) {
  const node = document.createElement(tag);
  node.className = className;
  node.append(...children);
  return node;
}

function button(label, action, style = '') {
  const control = element('button', style, t(label));
  control.type = 'button';
  control.onclick = action;
  return control;
}

async function api(path, body) {
  const response = await fetch('api/' + path, {
    method: body === undefined ? 'GET' : 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body), cache: 'no-store',
  });
  const text = await response.text();
  if (response.status === 401 && session?.signedIn) {
    showSession(null);
    throw new Error(t('Authentication required'));
  }
  if (!response.ok) {
    let reason = text;
    try { reason = JSON.parse(text).error; } catch {}
    throw new Error(reason || response.statusText);
  }
  return text ? JSON.parse(text) : null;
}

function ask(title, detail, action) {
  const dialog = find('dialog');
  if (dialog.open) return;
  dialog.querySelector('h2').textContent = title;
  dialog.querySelector('p').textContent = t(detail);
  dialog.querySelector('[value=cancel]').textContent = t('Cancel');
  dialog.querySelector('[value=ok]').textContent = t(action);
  dialog.returnValue = 'cancel';
  dialog.showModal();
  return new Promise(resolve => { dialog.onclose = () => resolve(dialog.returnValue === 'ok'); });
}

function setFeedback(box, text, ok = false) {
  if (!box) return;
  box.textContent = text || '';
  box.classList.toggle('success', !!(text && ok));
}

async function write(path, body, options = {}) {
  if (writing) return;
  writing = true;
  revision++;
  find('main').inert = true;
  find('nav').inert = find('#tools').inert = true;
  const submitLabel = view.querySelector('.login .submit-label');
  const feedback = view.querySelector('.feedback');
  const idleText = options.idleLabel || t('Sign in');
  if (submitLabel) {
    submitLabel.textContent = options.busyLabel || t('Signing in…');
    message.textContent = '';
    setFeedback(feedback, '');
  } else message.textContent = t('Loading…');
  try {
    const data = await api(path, body);
    if (data?.registered && !data?.signedIn && options.onRegisteredFallback) {
      options.onRegisteredFallback(data);
      return;
    }
    showSession(data);
  } catch (error) {
    if (feedback) setFeedback(feedback, error.message, false);
    else message.textContent = error.message;
  } finally {
    if (submitLabel) submitLabel.textContent = idleText;
    writing = false;
    find('main').inert = find('nav').inert = find('#tools').inert = false;
  }
}

let stopAuth;

function login() {
  const entry = find('#credentials').content.firstElementChild.cloneNode(true);
  const form = entry.querySelector('form.login');
  const tabs = entry.querySelector('.auth-tabs');
  const titleEl = entry.querySelector('.auth-title');
  const subtitleEl = entry.querySelector('.auth-subtitle');
  const submitLabel = form.querySelector('.submit-label');
  const feedback = form.querySelector('.feedback');
  const closedBox = entry.querySelector('.register-closed');
  const closedNote = closedBox.querySelector('.closed-note');
  const closedFeedback = closedBox.querySelector('.closed-feedback');
  const refreshConfigBtn = closedBox.querySelector('.refresh-config');
  const refreshConfigLabel = closedBox.querySelector('.refresh-label');
  const switchRow = entry.querySelector('.auth-switch');
  const switchPrompt = switchRow.querySelector('.switch-prompt');
  const switchLink = switchRow.querySelector('.switch-link');
  const emailGroup = form.querySelector('.email-group');
  const confirmField = form.querySelector('.confirm-field');
  const affField = form.querySelector('.aff-field');
  const sendCodeBtn = form.querySelector('.send-code');

  for (const node of entry.querySelectorAll('[data-text]')) node.textContent = t(node.dataset.text);
  applyVersion(entry.querySelector('.brand-version'));

  const { username, email, verificationCode, password, confirmPassword, affCode, remember } = form.elements;
  username.placeholder = t('Enter username');
  email.placeholder = t('Enter email address');
  verificationCode.placeholder = t('6-digit code');
  confirmPassword.placeholder = t('Re-enter password');
  affCode.placeholder = t('Enter invite code');

  for (const reveal of form.querySelectorAll('.reveal')) {
    const input = reveal.previousElementSibling;
    reveal.setAttribute('aria-label', t('Show password'));
    reveal.onclick = () => {
      const show = input.type === 'password';
      input.type = show ? 'text' : 'password';
      reveal.setAttribute('aria-pressed', String(show));
      reveal.setAttribute('aria-label', t(show ? 'Hide password' : 'Show password'));
    };
  }
  const passReveal = password.nextElementSibling;

  let mode = 'login';
  let saved = '';
  let codeTimer = null;
  let codeLeft = 0;
  let sendingCode = false;
  let regConfig = {
    baseURL: session?.baseURL || '',
    registerEnabled: true,
    passwordRegisterEnabled: true,
    emailVerification: true,
  };

  function clearCodeTimer() {
    if (codeTimer) clearInterval(codeTimer);
    codeTimer = null;
    codeLeft = 0;
  }
  stopAuth = clearCodeTimer;

  function syncCodeButton() {
    if (sendingCode) {
      sendCodeBtn.disabled = true;
      sendCodeBtn.textContent = t('Sending…');
    } else if (codeLeft > 0) {
      sendCodeBtn.disabled = true;
      sendCodeBtn.textContent = language === 'zh' ? `${codeLeft}s 后重发` : `Resend (${codeLeft}s)`;
    } else {
      sendCodeBtn.disabled = false;
      sendCodeBtn.textContent = t('Send code');
    }
  }

  function syncSaved() {
    const active = mode === 'login' && saved && remember.checked && username.value.trim() === saved && !password.value;
    password.required = !active;
    password.placeholder = active ? '••••••••' : t(mode === 'register' ? 'At least 8 characters' : 'Enter password');
    passReveal.disabled = !!active;
  }

  function setMode(next, keepFeedback = false) {
    mode = next;
    for (const tab of tabs.querySelectorAll('[role=tab]')) {
      const selected = tab.dataset.mode === mode;
      tab.classList.toggle('active', selected);
      tab.setAttribute('aria-selected', String(selected));
    }
    const isReg = mode === 'register';
    const regBlocked = isReg && (!regConfig.registerEnabled || !regConfig.passwordRegisterEnabled);
    titleEl.textContent = t(isReg ? 'Create account' : 'Welcome back');
    subtitleEl.textContent = t(isReg ? 'Create your BitTunnel account' : 'Sign in to your BitTunnel account');
    submitLabel.textContent = t(isReg ? 'Register and sign in' : 'Sign in');
    switchPrompt.textContent = t(isReg ? 'Already have an account?' : 'No account yet?');
    switchLink.textContent = t(isReg ? 'Back to sign in' : 'Sign up now');

    form.hidden = regBlocked;
    closedBox.hidden = !regBlocked;
    if (regBlocked) {
      closedNote.textContent = t(!regConfig.registerEnabled
        ? 'New user registration is currently disabled on this server. Please contact your administrator.'
        : 'Email password registration is currently disabled on this server. Please contact your administrator.');
    }

    emailGroup.hidden = !(isReg && regConfig.emailVerification);
    confirmField.hidden = !isReg;
    affField.hidden = !isReg;
    password.autocomplete = isReg ? 'new-password' : 'current-password';
    if (!keepFeedback) {
      setFeedback(feedback, '');
      closedFeedback.textContent = '';
    }
    syncSaved();
  }

  async function refreshRegisterConfig(manual = false) {
    if (manual) {
      refreshConfigBtn.disabled = true;
      refreshConfigBtn.dataset.loading = 'true';
      refreshConfigLabel.textContent = t('Refreshing…');
      closedFeedback.textContent = '';
    }
    try {
      const cfg = await api('bittunnel/register/config');
      if (!entry.isConnected || !cfg) return;
      regConfig = { ...regConfig, ...cfg };
      setMode(mode, true);
    } catch (error) {
      if (manual && entry.isConnected) closedFeedback.textContent = error.message;
    } finally {
      if (manual && entry.isConnected) {
        refreshConfigBtn.disabled = false;
        delete refreshConfigBtn.dataset.loading;
        refreshConfigLabel.textContent = t('Refresh status');
      }
    }
  }

  for (const tab of tabs.querySelectorAll('[role=tab]')) {
    tab.onclick = () => setMode(tab.dataset.mode);
  }
  switchLink.onclick = () => setMode(mode === 'login' ? 'register' : 'login');
  refreshConfigBtn.onclick = () => refreshRegisterConfig(true);

  sendCodeBtn.onclick = async () => {
    const addr = email.value.trim();
    if (!addr || !addr.includes('@')) {
      setFeedback(feedback, t('Please enter a valid email address'), false);
      email.focus();
      return;
    }
    sendingCode = true;
    syncCodeButton();
    setFeedback(feedback, '');
    try {
      await api('bittunnel/register/code', { email: addr });
      setFeedback(feedback, t('Verification code sent. Check your inbox.'), true);
      clearCodeTimer();
      codeLeft = 60;
      codeTimer = setInterval(() => {
        codeLeft--;
        if (codeLeft <= 0) clearCodeTimer();
        syncCodeButton();
      }, 1000);
      verificationCode.focus();
    } catch (error) {
      setFeedback(feedback, error.message, false);
    } finally {
      sendingCode = false;
      syncCodeButton();
    }
  };

  refreshRegisterConfig(false);

  if (desktop) api('bittunnel/remember').then(data => {
    if (!entry.isConnected) return;
    remember.closest('label').hidden = false;
    saved = data.username;
    if (saved && !username.value && !password.value) {
      username.value = saved;
      remember.checked = true;
      syncSaved();
    }
  }).catch(() => {});

  username.oninput = password.oninput = syncSaved;
  remember.onchange = async () => {
    syncSaved();
    if (remember.checked || !saved) return;
    try {
      await api('bittunnel/forget', {});
      saved = '';
    } catch (error) {
      remember.checked = true;
      setFeedback(feedback, error.message, false);
    }
    syncSaved();
  };

  form.onsubmit = event => {
    event.preventDefault();
    const user = username.value.trim();
    if (mode === 'login') {
      const useSaved = !password.required;
      if (!user || (!password.value && !useSaved)) {
        setFeedback(feedback, t('Please enter username and password'), false);
        return;
      }
      write('bittunnel/login', {
        username: user,
        password: password.value,
        remember: remember.checked,
        useSaved,
      }, {
        idleLabel: t('Sign in'),
        busyLabel: t('Signing in…'),
      });
      return;
    }

    if (!user) {
      setFeedback(feedback, t('Please enter username and password'), false);
      username.focus();
      return;
    }
    if (Array.from(user).length > 20) {
      setFeedback(feedback, t('Username must be 20 characters or fewer'), false);
      username.focus();
      return;
    }
    if (regConfig.emailVerification) {
      const addr = email.value.trim();
      if (!addr || !addr.includes('@')) {
        setFeedback(feedback, t('Please enter a valid email address'), false);
        email.focus();
        return;
      }
      if (!verificationCode.value.trim()) {
        setFeedback(feedback, t('Please enter the email verification code'), false);
        verificationCode.focus();
        return;
      }
    }
    if (password.value.length < 8) {
      setFeedback(feedback, t('Password must be at least 8 characters'), false);
      password.focus();
      return;
    }
    if (password.value !== confirmPassword.value) {
      setFeedback(feedback, t('Passwords do not match'), false);
      confirmPassword.focus();
      return;
    }
    write('bittunnel/register', {
      username: user,
      password: password.value,
      email: regConfig.emailVerification ? email.value.trim() : '',
      verificationCode: regConfig.emailVerification ? verificationCode.value.trim() : '',
      affCode: affCode.value.trim(),
      remember: remember.checked,
    }, {
      idleLabel: t('Register and sign in'),
      busyLabel: t('Creating account…'),
      onRegisteredFallback: () => {
        password.value = '';
        confirmPassword.value = '';
        setMode('login', true);
        setFeedback(feedback, t('Account created. Please sign in.'), true);
        password.focus();
      },
    });
  };

  setMode('login');
  view.replaceChildren(entry);
}

const overviewCache = new Map();
const logsCache = new Map();
let trendMetric = 'tokens';

function clearAccountCache() {
  overviewCache.clear();
  logsCache.clear();
  clearEmbeddedFrames();
}

function accountSkeleton() {
  const wrap = element('div', 'acct-skeleton');
  const hero = element('div', 'skel-card');
  const head = element('div', 'skel-line');
  head.style.width = '180px';
  const row = element('div', 'skel-row');
  for (let i = 0; i < 3; i++) {
    row.append(element('div', '', element('div', 'skel-line sm'), element('div', 'skel-line lg')));
  }
  hero.append(head, row);
  const block = element('div', 'skel-card');
  const bHead = element('div', 'skel-line');
  bHead.style.width = '120px';
  const bRow = element('div', 'skel-row');
  for (let i = 0; i < 3; i++) {
    bRow.append(element('div', '', element('div', 'skel-line sm'), element('div', 'skel-line lg')));
  }
  block.append(bHead, bRow);
  wrap.append(hero, block);
  return wrap;
}

let closeActiveSelect = null;

function selectBox(label, initialOptions = []) {
  const wrap = element('div', 'select-wrap');
  const trigger = element('button', 'select-btn');
  trigger.type = 'button';
  trigger.setAttribute('aria-haspopup', 'listbox');
  trigger.setAttribute('aria-expanded', 'false');
  trigger.setAttribute('aria-label', label);
  const textEl = element('span', 'select-text');
  trigger.append(textEl);
  trigger.insertAdjacentHTML('beforeend', '<svg class="select-chevron" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="6 9 12 15 18 9"/></svg>');
  wrap.append(trigger);

  let options = [];
  let current = '';
  let menu = null;

  function syncText() {
    const found = options.find(opt => opt.value === current) || options[0];
    if (found) {
      current = found.value;
      textEl.textContent = found.label;
    } else {
      textEl.textContent = label;
    }
  }

  function close(restoreFocus = false) {
    if (!menu) return;
    menu.remove();
    menu = null;
    trigger.setAttribute('aria-expanded', 'false');
    window.removeEventListener('pointerdown', onOutside, true);
    window.removeEventListener('keydown', onKey, true);
    window.removeEventListener('resize', onReposition);
    window.removeEventListener('scroll', onScroll, true);
    if (closeActiveSelect === close) closeActiveSelect = null;
    if (restoreFocus) trigger.focus();
  }

  function onOutside(event) {
    if (menu && !menu.contains(event.target) && !trigger.contains(event.target)) close(false);
  }
  function onScroll(event) {
    if (menu && !menu.contains(event.target)) close(false);
  }
  function onReposition() { close(false); }
  function onKey(event) {
    if (!menu) return;
    const items = [...menu.querySelectorAll('.select-opt')];
    const index = items.indexOf(document.activeElement);
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      close(true);
    } else if (event.key === 'ArrowDown') {
      event.preventDefault();
      (items[index + 1] || items[0])?.focus();
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      (items[index - 1] || items.at(-1))?.focus();
    }
  }

  function open() {
    if (menu) return close(false);
    closeActiveSelect?.(false);
    menu = element('div', 'select-menu');
    menu.setAttribute('role', 'listbox');
    menu.setAttribute('aria-label', label);
    for (const opt of options) {
      const item = element('button', 'select-opt', element('span', '', opt.label));
      item.type = 'button';
      item.setAttribute('role', 'option');
      item.setAttribute('aria-selected', String(opt.value === current));
      item.insertAdjacentHTML('beforeend', '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="20 6 9 17 4 12"/></svg>');
      item.onclick = () => {
        const changed = current !== opt.value;
        current = opt.value;
        syncText();
        close(true);
        if (changed) wrap.onchange?.();
      };
      menu.append(item);
    }
    document.body.append(menu);
    const rect = trigger.getBoundingClientRect();
    const menuWidth = Math.max(rect.width, menu.offsetWidth);
    const left = Math.max(12, Math.min(rect.right - menuWidth, window.innerWidth - menuWidth - 12));
    const spaceBelow = window.innerHeight - rect.bottom - 12;
    const spaceAbove = rect.top - 12;
    const height = Math.min(menu.scrollHeight, 260);
    const placeAbove = spaceBelow < height && spaceAbove > spaceBelow;
    menu.style.left = `${left}px`;
    menu.style.width = `${menuWidth}px`;
    menu.style.top = `${placeAbove ? Math.max(12, rect.top - height - 6) : rect.bottom + 6}px`;
    trigger.setAttribute('aria-expanded', 'true');
    closeActiveSelect = close;
    window.addEventListener('pointerdown', onOutside, true);
    window.addEventListener('keydown', onKey, true);
    window.addEventListener('resize', onReposition);
    window.addEventListener('scroll', onScroll, true);
    (menu.querySelector('[aria-selected=true]') || menu.firstElementChild)?.focus();
  }

  trigger.onclick = open;

  wrap.setOptions = items => {
    options = items.map(item => typeof item === 'string' ? { value: item, label: item } : item);
    syncText();
  };
  Object.defineProperty(wrap, 'value', {
    get: () => current,
    set: next => {
      current = next;
      syncText();
    },
  });
  wrap.setOptions(initialOptions);
  return wrap;
}

function showSession(state) {
  closeActiveSelect?.(false);
  window.btWallet?.close();
  stopAuth?.();
  stopAuth = null;
  revision++;
  if (find('dialog').open) find('dialog').close('cancel');
  if (!state?.signedIn || state.userID !== session?.userID) clearAccountCache();
  session = state;
  document.body.classList.toggle('signed', !!state?.signedIn);
  document.body.classList.toggle('panel', panel);
  document.body.classList.toggle('mac', desktop && !panel && /Macintosh|Mac OS X/.test(navigator.userAgent));
  message.textContent = state?.fileError || '';
  find('nav').replaceChildren();
  find('#tools').replaceChildren();
  if (panel) {
    hideEmbedded();
    loadPanel(state);
    return;
  }
  if (!state?.signedIn) {
    hideEmbedded();
    return login();
  }
  find('#tools').append(button('Sign out', async () => {
    if (await ask(state.username, 'Sign out of BitTunnel?', 'Sign out')) write('bittunnel/logout', {});
  }));
  load('Account');
}

async function load(target) {
  closeActiveSelect?.(false);
  const current = ++revision;
  page = target;
  find('nav').replaceChildren(...['Account', 'Agents', 'Models', 'Local usage'].map(name => button(name, () => load(name), name === page ? 'active' : '')));
  if (page === 'Agents') {
    view.replaceChildren();
    return openEmbedded('agents');
  }
  if (page === 'Local usage') {
    view.replaceChildren();
    return openEmbedded('usage');
  }
  if (page === 'Models') {
    hideEmbedded();
    view.replaceChildren();
    message.textContent = t('Loading…');
    openModels(current);
    return;
  }

  hideEmbedded();
  const cacheKey = `${session?.userID || 0}:${period}`;
  const cached = overviewCache.get(cacheKey);
  message.textContent = '';
  if (cached) {
    overview(cached, true);
  } else {
    view.replaceChildren(accountSkeleton());
  }

  try {
    const data = await api('bittunnel/overview?period=' + period);
    if (current !== revision) return;
    message.textContent = '';
    if (data.account.userID !== session?.userID) {
      await checkSession();
      return;
    }
    overviewCache.set(cacheKey, data);
    overview(data, false);
    return data;
  } catch (error) {
    if (current !== revision) return;
    const syncBtn = view.querySelector('.sync-btn');
    if (syncBtn) {
      delete syncBtn.dataset.loading;
      syncBtn.disabled = false;
      const lbl = syncBtn.querySelector('span');
      if (lbl) lbl.textContent = t('Refresh');
    }
    message.replaceChildren(t(error.message.trim()), button('Retry', () => load(target)));
  }
}

const money = amount => '$' + amount.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 6 });
const count = value => value.toLocaleString(language);
const timestamp = seconds => seconds ? new Date(seconds * 1000).toLocaleString(language, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : '—';

function metric(label, value) {
  return element('div', 'metric', element('small', '', t(label)), element('strong', '', value));
}

function refreshButton(syncing) {
  const control = element('button', 'sync-btn');
  control.type = 'button';
  control.innerHTML = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><polyline points="21 3 21 9 15 9"/></svg>';
  control.append(element('span', '', t(syncing ? 'Updating…' : 'Refresh')));
  if (syncing) {
    control.dataset.loading = 'true';
    control.disabled = true;
  }
  control.onclick = () => load('Account');
  return control;
}

function planRow(plan) {
  const dates = [];
  if (plan.resetAt && plan.status === 'active') dates.push(`${t('Resets')} ${timestamp(plan.resetAt)}`);
  if (plan.expiresAt) dates.push(`${t('Expires')} ${timestamp(plan.expiresAt)}`);
  const status = element('small', plan.status === 'active' ? 'connected' : '', t(plan.status));
  const title = element('div', '', element('strong', '', plan.name), status, element('p', '', dates.join(' · ')));
  const quota = element('div', 'quota');
  if (plan.unlimited || !plan.totalUSD) {
    quota.append(element('strong', '', t(plan.unlimited ? 'Unlimited' : 'Quota unavailable')));
  } else {
    const pct = Math.max(0, Math.min(100, Number(plan.percentLeft) || 0));
    const bar = element('div', 'quota-bar');
    bar.setAttribute('role', 'progressbar');
    bar.setAttribute('aria-label', t('Remaining'));
    bar.setAttribute('aria-valuenow', String(pct));
    bar.setAttribute('aria-valuemin', '0');
    bar.setAttribute('aria-valuemax', '100');
    const fill = element('span', '');
    fill.style.width = `${pct}%`;
    bar.append(fill);
    quota.append(element('div', 'line', element('strong', '', `${t('Remaining')} ${money(plan.remainingUSD)} / ${money(plan.totalUSD)}`),
      element('span', '', `${plan.percentLeft}%`)), bar);
  }
  const amounts = [`${t('Used')} ${money(plan.usedUSD)}`];
  if (plan.windowTotalUSD) amounts.push(`${t(plan.windowLabel || '')} ${t('Cycle remaining')} ${money(Math.max(0, plan.windowTotalUSD - (plan.windowUsedUSD || 0)))} / ${money(plan.windowTotalUSD)}`);
  quota.append(element('p', '', amounts.join(' · ')));
  return element('div', 'plan-row', title, quota);
}

function trends(usage) {
  const chart = element('div', 'trend');
  const models = element('div', 'ranking');
  const tabs = element('div', 'ranges');
  const series = usage.series || [];
  const specs = [['tokens', 'Tokens', count], ['costUSD', 'Cost', money], ['calls', 'Requests', count]];
  function plot(key, format) {
    trendMetric = key;
    const values = series.map(bucket => bucket[key]);
    const peak = Math.max(0, ...values);
    chart.replaceChildren();
    if (!peak) chart.append(element('p', 'empty', t('No usage data')));
    else {
      const bars = element('div', 'bars');
      const readout = element('strong', 'readout');
      const latest = series.at(-1);
      const show = bucket => { readout.textContent = `${bucket.label} · ${format(bucket[key])}`; };
      show(latest);
      for (const bucket of series) {
        const bar = element('span', 'bar');
        bar.style.setProperty('--height', `${bucket[key] / peak * 100}%`);
        bar.title = `${bucket.label}: ${format(bucket[key])}`;
        bar.tabIndex = 0;
        bar.onpointerenter = bar.onfocus = () => show(bucket);
        bars.append(bar);
      }
      chart.append(readout, bars, element('div', 'line', element('small', '', series[0].label), element('small', '', series.length > 1 ? latest.label : '')));
    }
    const sorted = [...(usage.models || [])].sort((left, right) => right[key] - left[key]);
    const maxModel = Math.max(0, ...sorted.map(m => m[key]));
    models.replaceChildren();
    if (!sorted.length) models.append(element('p', 'empty', t('No usage data')));
    for (const model of sorted) {
      const item = element('div', 'rank-item',
        element('div', 'line', element('span', '', model.model), element('strong', '', format(model[key]))));
      if (maxModel > 0) {
        const track = element('div', 'rank-track');
        const fill = element('span', '');
        fill.style.width = `${Math.max(4, model[key] / maxModel * 100)}%`;
        track.append(fill);
        item.append(track);
      }
      models.append(item);
    }
  }
  for (const [key, label, format] of specs) {
    const tab = button(label, () => {
      for (const item of tabs.children) item.classList.toggle('active', item === tab);
      plot(key, format);
    }, key === trendMetric ? 'active' : '');
    tabs.append(tab);
  }
  const active = specs.find(([k]) => k === trendMetric) || specs[0];
  plot(active[0], active[2]);
  return element('div', 'analysis',
    element('div', '', element('div', 'analysis-head', tabs), chart),
    element('div', '', element('h3', '', t('Model usage')), models));
}

function logRow(item) {
  const row = element('details', 'record');
  const date = new Date(item.createdAt * 1000);
  const short = date.toLocaleString(language, { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
  const summary = element('summary', 'columns');
  for (const value of [short, item.model, count(item.promptTokens), count(item.completionTokens), count(item.totalTokens), money(item.costUSD)]) {
    summary.append(element('span', '', value));
  }
  const detail = element('dl', 'breakdown');
  const fields = [['Time', timestamp(item.createdAt)], ['Group', item.group],
    ['Billed to', item.billingSource === 'plan' ? t('Plan') : item.billingSource === 'wallet' ? t('Wallet') : '—'],
    ['Input', count(item.promptTokens)], ['Output', count(item.completionTokens)], ['Cache read', count(item.cacheTokens || 0)],
    ['Cache write', count(item.cacheWriteTokens || 0)], ['Mode', t(item.stream ? 'Streaming' : 'Standard')],
    ['Duration', `${item.useTimeSec} s`], ['First token', item.firstTokenMs ? `${item.firstTokenMs} ms` : null]];
  for (const [label, value] of fields) {
    if (value) detail.append(element('div', '', element('dt', '', t(label)), element('dd', '', value)));
  }
  row.append(summary, element('div', 'record-body', element('strong', '', t('Token breakdown')), detail));
  return row;
}

function historyCard(models) {
  const filter = selectBox(t('Model'), [
    { value: '', label: t('All models') },
    ...(models || []).map(model => ({ value: model.model, label: model.model })),
  ]);
  const body = element('div', 'records');
  const card = element('div', 'group records-card',
    element('div', 'card-head', element('h2', '', t('Usage history')), filter),
    body);
  let sequence = 0;

  function renderLogs(data, number) {
    const labels = ['Time', 'Model', 'Input', 'Output', 'Total tokens', 'Cost'];
    body.replaceChildren(element('div', 'columns headings', ...labels.map(label => element('span', '', t(label)))));
    for (const item of data.items || []) body.append(logRow(item));
    if (!data.items?.length) body.append(element('p', 'empty', t('No records')));
    const pages = Math.max(1, Math.ceil(data.total / data.pageSize));
    const previous = button('Previous', () => fetchPage(number - 1));
    const next = button('Next', () => fetchPage(number + 1));
    previous.disabled = number <= 1;
    next.disabled = number >= pages;
    body.append(element('div', 'pager', element('small', '', `${t('Total')} ${count(data.total)}`), previous, `${number} / ${pages}`, next));
  }

  async function fetchPage(number) {
    const request = ++sequence;
    const key = `${session?.userID || 0}:${period}:${filter.value}:${number}`;
    const cached = logsCache.get(key);
    if (cached) {
      renderLogs(cached, number);
      body.classList.add('revalidating');
    } else {
      body.replaceChildren(element('p', 'empty', t('Loading…')));
    }
    const params = new URLSearchParams({ period, page: number, size: 10, model: filter.value });
    try {
      const data = await api('bittunnel/logs?' + params);
      if (request !== sequence || !body.isConnected) return;
      body.classList.remove('revalidating');
      logsCache.set(key, data);
      renderLogs(data, number);
    } catch (error) {
      if (request === sequence && body.isConnected) {
        body.classList.remove('revalidating');
        if (!cached) body.replaceChildren(element('div', 'empty', error.message, button('Retry', () => fetchPage(number))));
      }
    }
  }
  filter.onchange = () => fetchPage(1);
  fetchPage(1);
  return card;
}

function overview(data, syncing = false) {
  const { account, wallet, plans, usage, site } = data;
  const actions = window.btWallet?.attach(data, () => session?.userID, () => load('Account'));
  const ranges = element('div', 'ranges');
  for (const [key, label] of [['today', 'Today'], ['7d', '7 days'], ['30d', '30 days']]) {
    ranges.append(button(label, () => { period = key; load('Account'); }, period === key ? 'active' : ''));
  }

  const name = account.displayName || account.username || 'BitTunnel';
  const nameRow = element('div', 'profile-name', element('strong', '', name));
  if (account.group) nameRow.append(element('span', 'meta-badge', `${t('Group')}: ${account.group}`));
  nameRow.append(element('span', 'meta-badge', `ID: ${account.userID}`));

  const metaParts = [account.username !== name ? account.username : '', account.email].filter(Boolean);
  const identityCol = element('div', '', nameRow);
  if (metaParts.length) identityCol.append(element('div', 'meta-row', metaParts.join(' · ')));

  const heroActions = element('div', 'hero-actions');
  if (actions?.redeem) heroActions.append(actions.redeem);
  heroActions.append(refreshButton(syncing));

  const profile = element('div', 'profile',
    element('div', 'profile-id', element('span', 'avatar', Array.from(name)[0].toUpperCase()), identityCol),
    heroActions);

  const walletMetrics = [
    metric('Balance', actions && site?.quota_display ? btWallet.format(wallet.quota_raw, site.quota_display) : money(wallet.balanceUSD)),
    metric('Total spent', money(wallet.usedUSD)),
    metric('Lifetime requests', count(wallet.requestCount)),
  ];
  if (wallet.affBalanceUSD) walletMetrics.push(metric('Referral balance', money(wallet.affBalanceUSD)));
  const walletRow = element('div', 'grid wallet' + (walletMetrics.length === 4 ? ' cols-4' : ''), ...walletMetrics);
  const heroCard = element('div', 'group acct-hero', profile, walletRow);

  const plansCard = element('div', 'group plans-card',
    element('div', 'card-head', element('h2', '', t('Plans')), actions?.plans || ''));
  for (const plan of plans || []) plansCard.append(planRow(plan));
  if (!plans?.length) plansCard.append(element('p', 'empty compact', t('No plan data')));

  const totals = element('div', 'grid',
    metric('Total tokens', count(usage.totalTokens)),
    metric('Cost', money(usage.totalUSD)),
    metric('Requests', count(usage.totalCalls)));
  const usageCard = element('div', 'group usage',
    element('div', 'card-head', element('h2', '', t('Usage')), ranges),
    totals,
    trends(usage));

  const stack = element('div', 'acct-stack', heroCard, plansCard, usageCard, historyCard(usage.models));
  view.replaceChildren(stack);
}

function hideEmbedded() {
  view.hidden = false;
  if (!embeddedStage) return;
  embeddedStage.hidden = true;
  embeddedStage.className = '';
  for (const frame of embeddedFrames.values()) frame.hidden = true;
}

function clearEmbeddedFrames() {
  hideEmbedded();
  for (const frame of embeddedFrames.values()) frame.remove();
  embeddedFrames.clear();
}

function openEmbedded(name, label = page) {
  const isGroups = name === 'groups';
  view.hidden = !isGroups;
  embeddedStage.hidden = false;
  embeddedStage.className = isGroups ? 'groups' : 'full';
  for (const [key, existing] of embeddedFrames) existing.hidden = key !== name;

  let frame = embeddedFrames.get(name);
  if (frame) {
    frame.hidden = false;
    message.textContent = frame.dataset.loaded ? '' : t('Loading…');
    if (frame.dataset.loaded) {
      try { frame.contentWindow?.dispatchEvent(new Event('focus')); } catch {}
    }
    return;
  }

  message.textContent = t('Loading…');
  frame = element('iframe', isGroups ? 'groups-frame' : 'agent-frame');
  frame.title = t(label);
  frame.src = name + '.html';
  frame.onload = () => {
    frame.dataset.loaded = '1';
    if (!frame.hidden) message.textContent = '';
    if (!frame.contentDocument?.querySelector('#view-' + name)) checkSession();
  };
  embeddedFrames.set(name, frame);
  embeddedStage.append(frame);
}

window.addEventListener('message', event => {
  const fromEmbedded = [...embeddedFrames.values()].some(frame => frame.contentWindow === event.source);
  if (!fromEmbedded) return;
  if (event.data === 'bittunnel:auth-check') {
    checkSession();
    return;
  }
  if (event.data?.type === 'bittunnel:nav') {
    const target = event.data.target;
    if (target === 'agents') load('Agents');
    else if (target === 'usage') load('Local usage');
    else if (target === 'providers') load('Models');
    else if (target === 'groups') {
      page = 'Models';
      find('nav').replaceChildren(...['Account', 'Agents', 'Models', 'Local usage'].map(name => button(name, () => load(name), name === page ? 'active' : '')));
      openModels(++revision, 'Routing groups');
    }
  }
});

function windowAction(action) {
  api('window/' + action, {}).catch(error => { message.textContent = error.message; });
}

window.askQuit = async () => {
  if (await ask('BitTunnel', 'Quit BitTunnel?', 'Quit')) windowAction('quit?now=1');
};
if (desktop && !panel && /Windows/.test(navigator.userAgent)) {
  for (const [label, symbol, method] of [['Minimize', '−', 'Minimise'], ['Maximize / Restore', '□', 'ToggleMaximise'], ['Close', '×', 'Close']]) {
    const control = button(symbol, async () => (await runtime)?.Window[method]());
    control.title = t(label);
    find('#caption').append(control);
  }
}

async function start() {
  try { showSession(await api('bittunnel/auth')); }
  catch (error) { message.replaceChildren(error.message, button('Retry', start)); }
}
function fitPanel() {
  if (!panel) return;
  requestAnimationFrame(() => {
    const h = Math.ceil(document.body.scrollHeight);
    if (h > 40) api('window/fit?h=' + h, {}).catch(() => {});
  });
}

function panelRefreshBtn(syncing, onClick) {
  const btn = element('button', 'panel-icon-btn' + (syncing ? ' spinning' : ''));
  btn.type = 'button';
  btn.title = t('Refresh');
  btn.setAttribute('aria-label', t('Refresh'));
  btn.innerHTML = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-2.64-6.36"/><polyline points="21 3 21 9 15 9"/></svg>';
  btn.onclick = onClick;
  return btn;
}

function renderPanelGuest(state) {
  const logo = element('img', 'panel-logo');
  logo.src = 'icons/bittunnel-color.svg';
  logo.alt = '';
  const head = element('div', 'panel-head',
    element('div', 'panel-brand', logo, element('strong', '', 'BitTunnel')));
  const body = element('div', 'panel-guest-body',
    element('p', 'panel-guest-title', t('Sign in to your BitTunnel account')),
    element('p', 'panel-guest-desc', t('Sign in to view your balance, plans, and usage.')));
  const versionNode = element('span', 'panel-version');
  applyVersion(versionNode);
  const foot = element('div', 'panel-foot',
    versionNode,
    element('div', 'panel-foot-actions',
      button('Quit', () => windowAction('quit'), 'panel-ghost'),
      button('Open BitTunnel', () => windowAction('main'), 'primary')));
  view.replaceChildren(element('div', 'panel-shell', head, body, foot));
  fitPanel();
}

function renderPanel(state, data, syncing = false, errorText = '') {
  const name = data?.account?.displayName || data?.account?.username || state?.displayName || state?.username || 'BitTunnel';
  const group = data?.account?.group || state?.group || '';

  const logo = element('img', 'panel-logo');
  logo.src = 'icons/bittunnel-color.svg';
  logo.alt = '';
  const userMeta = element('div', 'panel-user',
    element('strong', '', name),
    group ? element('span', 'meta-badge', group) : '');
  const head = element('div', 'panel-head',
    element('div', 'panel-brand', logo, userMeta),
    element('div', 'panel-head-actions',
      panelRefreshBtn(syncing, () => loadPanel(state, false)),
      button('Open main window', () => windowAction('main'), 'panel-open-btn')));

  const content = element('div', 'panel-body');

  if (!data && errorText) {
    content.append(element('div', 'group panel-card panel-error',
      element('p', '', errorText),
      button('Retry', () => loadPanel(state, false))));
  } else if (!data) {
    content.append(element('div', 'group panel-card',
      element('div', 'panel-balance-top',
        element('div', '', element('span', 'skel-line sm'), element('span', 'skel-line xl'))),
      element('div', 'panel-stats',
        element('div', 'panel-stat', element('span', 'skel-line sm'), element('span', 'skel-line md')),
        element('div', 'panel-stat', element('span', 'skel-line sm'), element('span', 'skel-line md')),
        element('div', 'panel-stat', element('span', 'skel-line sm'), element('span', 'skel-line md')))));
  } else {
    const { wallet, plans, usage, site } = data;
    const balanceText = window.btWallet && site?.quota_display
      ? btWallet.format(wallet.quota_raw, site.quota_display)
      : money(wallet.balanceUSD);

    const planList = plans || [];
    const heroCard = element('div', 'group panel-card');
    const heroHead = element('div', 'panel-hero-head',
      element('span', 'panel-hero-title', t('Plan remaining')),
      element('span', 'panel-wallet-pill', `${t('Balance')} ${balanceText}`));
    heroCard.append(heroHead);

    const plansBody = element('div', 'panel-plans-body');
    if (planList.length) {
      for (const plan of planList.slice(0, 3)) {
        const pct = Math.max(0, Math.min(100, Number(plan.percentLeft) || 0));
        const item = element('div', 'panel-plan-item');
        const headRow = element('div', 'panel-plan-top',
          element('span', 'panel-plan-name',
            element('span', 'dot ' + plan.status),
            element('strong', '', plan.name),
            element('small', plan.status === 'active' ? 'connected' : '', t(plan.status))),
          plan.unlimited || !plan.totalUSD
            ? element('strong', 'panel-plan-big', t(plan.unlimited ? 'Unlimited' : 'Quota unavailable'))
            : element('span', 'panel-plan-right',
              element('strong', 'panel-plan-big', money(plan.remainingUSD)),
              element('small', '', `/ ${money(plan.totalUSD)} · ${pct}%`)));
        item.append(headRow);
        if (!plan.unlimited && plan.totalUSD) {
          const fill = element('span', '');
          fill.style.width = `${pct}%`;
          item.append(element('div', 'quota-bar', fill));
        }
        const meta = [`${t('Used')} ${money(plan.usedUSD)}`];
        if (plan.windowTotalUSD) {
          meta.push(`${t(plan.windowLabel || '')} ${t('Cycle remaining')} ${money(Math.max(0, plan.windowTotalUSD - (plan.windowUsedUSD || 0)))} / ${money(plan.windowTotalUSD)}`);
        }
        if (plan.resetAt && plan.status === 'active') meta.push(`${t('Resets')} ${timestamp(plan.resetAt)}`);
        else if (plan.expiresAt) meta.push(`${t('Expires')} ${timestamp(plan.expiresAt)}`);
        item.append(element('p', 'panel-plan-meta', meta.join(' · ')));
        plansBody.append(item);
      }
    } else {
      plansBody.append(element('p', 'panel-plan-empty', t('No plan data')));
    }
    heroCard.append(plansBody);

    heroCard.append(element('div', 'panel-stats',
      element('div', 'panel-stat', element('span', 'panel-label', t('Today’s cost')), element('strong', '', money(usage?.totalUSD))),
      element('div', 'panel-stat', element('span', 'panel-label', t('Today’s tokens')), element('strong', '', count(usage?.totalTokens))),
      element('div', 'panel-stat', element('span', 'panel-label', t('Today’s requests')), element('strong', '', count(usage?.totalCalls)))));
    content.append(heroCard);

    const topModels = (usage?.models || []).slice(0, 3);
    if (topModels.length) {
      const maxVal = Math.max(1, ...topModels.map(m => m.tokens || 0));
      const modelCard = element('div', 'group panel-card panel-section',
        element('div', 'panel-sec-head', element('span', '', t('Top models today'))));
      for (const m of topModels) {
        const bar = element('span', '');
        bar.style.width = `${Math.max(4, Math.round((m.tokens || 0) / maxVal * 100))}%`;
        modelCard.append(element('div', 'panel-model',
          element('div', 'panel-model-top',
            element('span', 'panel-model-name', m.model),
            element('span', 'panel-model-val', `${count(m.tokens)} · ${money(m.costUSD)}`)),
          element('div', 'rank-track', bar)));
      }
      content.append(modelCard);
    }
  }

  const versionNode = element('span', 'panel-version');
  applyVersion(versionNode);
  const foot = element('div', 'panel-foot',
    versionNode,
    element('div', 'panel-foot-actions',
      button('Quit', () => windowAction('quit'), 'panel-ghost'),
      button('Close', () => windowAction('hide'), 'panel-ghost')));

  view.replaceChildren(element('div', 'panel-shell', head, content, foot));
  fitPanel();
}

async function loadPanel(state, silent = false) {
  if (!state?.signedIn) return renderPanelGuest(state);
  const current = ++revision;
  const cacheKey = `${state.userID || 0}:today`;
  const cached = overviewCache.get(cacheKey);
  if (cached) {
    renderPanel(state, cached, true);
  } else if (!silent) {
    renderPanel(state, null, true);
  }
  try {
    const data = await api('bittunnel/overview?period=today');
    if (current !== revision) return;
    if (data.account?.userID && data.account.userID !== state.userID) {
      await checkSession();
      return;
    }
    overviewCache.set(cacheKey, data);
    renderPanel(state, data, false);
  } catch (error) {
    if (current !== revision) return;
    if (cached) renderPanel(state, cached, false);
    else renderPanel(state, null, false, error.message);
  }
}

async function checkSession() {
  if (writing) return;
  const current = revision;
  try {
    const state = await api('bittunnel/auth');
    if (current !== revision) return;
    if (state.signedIn !== session?.signedIn || state.userID !== session?.userID) showSession(state);
    else if (panel && state.signedIn) loadPanel(state, true);
  } catch (error) { message.textContent = error.message; }
}
window.addEventListener('focus', checkSession);
start().then(() => {
  if (desktop && new URLSearchParams(location.search).get('ask') === 'quit') window.askQuit();
});
