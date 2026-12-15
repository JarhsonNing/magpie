'use strict';
const find = selector => document.querySelector(selector);
const view = find('#view');
const message = find('#message');
const panel = new URLSearchParams(location.search).get('mode') === 'panel';
const desktop = !window.bootPrefs?.web;
const runtime = desktop ? import('/wails/runtime.js').catch(() => null) : Promise.resolve(null);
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

async function write(path, body) {
  if (writing) return;
  writing = true;
  revision++;
  find('main').inert = true;
  find('nav').inert = find('#tools').inert = true;
  const submit = view.querySelector('.login .primary');
  if (submit) {
    submit.textContent = t('Signing in…');
    message.textContent = '';
    view.querySelector('.feedback').textContent = '';
  } else message.textContent = t('Loading…');
  try {
    const data = await api(path, body);
    showSession(data);
  } catch (error) {
    const feedback = view.querySelector('.feedback') || message;
    feedback.textContent = error.message;
  } finally {
    if (submit) submit.textContent = t('Sign in');
    writing = false;
    find('main').inert = find('nav').inert = find('#tools').inert = false;
  }
}

let stopTunnel;

function tunnel(entry) {
  const canvas = entry.querySelector('canvas');
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  let width = 0;
  let height = 0;
  let dpr = Math.min(window.devicePixelRatio || 1, 2);

  const DEPTH = 1400;
  const STAR_COUNT = 220;
  const RING_COUNT = 14;

  let stars = [];
  let rings = [];

  const pointer = { nx: 0, ny: 0, tx: 0, ty: 0 };
  let isHolding = false;
  let isHoverWarp = false;
  let pulseBoost = 0;
  let speed = 3.2;

  const palette = [
    { r: 245, g: 225, b: 184 },
    { r: 212, g: 175, b: 55 },
    { r: 226, g: 232, b: 240 }
  ];

  function createStar(randomZ = true) {
    const angle = Math.random() * Math.PI * 2;
    const radius = 150 + Math.random() * 520;
    const z = randomZ ? Math.random() * DEPTH : DEPTH;
    return {
      angle,
      radius,
      z,
      prevZ: z,
      size: 0.7 + Math.random() * 1.4,
      color: palette[Math.floor(Math.random() * palette.length)]
    };
  }

  function resize() {
    width = window.innerWidth;
    height = window.innerHeight;
    dpr = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = width * dpr;
    canvas.height = height * dpr;
    ctx.fillStyle = '#030406';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    if (!stars.length) {
      stars = Array.from({ length: STAR_COUNT }, () => createStar(true));
      rings = Array.from({ length: RING_COUNT }, (unused, index) => ({
        z: (index / RING_COUNT) * DEPTH
      }));
    }
  }

  let frame;
  const submit = entry.querySelector('.primary');
  entry.onpointermove = event => {
    pointer.tx = (event.clientX / width - 0.5) * 2;
    pointer.ty = (event.clientY / height - 0.5) * 2;
  };
  entry.onpointerdown = event => {
    if (event.target.closest('button, input, label')) return;
    entry.setPointerCapture(event.pointerId);
    isHolding = true;
  };
  entry.onlostpointercapture = () => { isHolding = false; };
  submit.onmouseenter = () => { isHoverWarp = true; };
  submit.onmouseleave = () => { isHoverWarp = false; };
  entry.addEventListener('submit', () => { pulseBoost = 22; });

  let rot = 0;

  function render() {

    pointer.nx += (pointer.tx - pointer.nx) * 0.05;
    pointer.ny += (pointer.ty - pointer.ny) * 0.05;

    const isWarping = isHolding || isHoverWarp;
    const targetSpeed = isWarping ? 30 : 3.2;
    speed += (targetSpeed + pulseBoost - speed) * 0.065;
    pulseBoost *= 0.92;
    rot += 0.0012 + speed * 0.00016;

    ctx.fillStyle = isWarping ? "rgba(3, 4, 6, 0.26)" : "rgba(3, 4, 6, 0.45)";
    ctx.fillRect(0, 0, width, height);

    const cx = width * 0.5 - pointer.nx * 110;
    const cy = height * 0.48 - pointer.ny * 75;
    const fov = Math.min(width, height) * 0.72;

    for (let index = 0; index < rings.length; index++) {
      const ring = rings[index];
      ring.z -= speed;
      if (ring.z <= 20) ring.z = DEPTH;

      const scale = fov / ring.z;
      const radius = 340 * scale;
      const alpha = Math.max(0, Math.min(0.22, (1 - ring.z / DEPTH) * 0.24));

      if (radius > 8 && radius < Math.max(width, height) * 1.3) {
        ctx.beginPath();
        ctx.ellipse(
          cx + Math.sin(rot + index * 0.35) * 10 * scale,
          cy + Math.cos(rot + index * 0.35) * 6 * scale,
          radius,
          radius * 0.62,
          rot * 0.25,
          0,
          Math.PI * 2
        );
        ctx.strokeStyle = `rgba(212, 175, 55, ${alpha * (isWarping ? 1.45 : 1)})`;
        ctx.lineWidth = Math.max(0.5, scale * 0.9);
        ctx.stroke();
      }
    }

    for (let index = 0; index < stars.length; index++) {
      const star = stars[index];
      star.prevZ = star.z;
      star.z -= speed;

      if (star.z <= 18) {
        Object.assign(star, createStar(false));
        continue;
      }

      const angle = star.angle + rot;
      const x3d = Math.cos(angle) * star.radius;
      const y3d = Math.sin(angle) * star.radius * 0.68;

      const scale = fov / star.z;
      const px = cx + x3d * scale;
      const py = cy + y3d * scale;

      const trailZ = Math.min(DEPTH, star.prevZ + speed * (isWarping ? 2.6 : 0.8));
      const prevScale = fov / trailZ;
      const ppx = cx + x3d * prevScale;
      const ppy = cy + y3d * prevScale;

      if (px < -80 || px > width + 80 || py < -80 || py > height + 80) continue;

      const depthAlpha = Math.max(0.05, Math.min(0.92, (1 - star.z / DEPTH) * 1.05));
      const { r: red, g: green, b: blue } = star.color;

      ctx.beginPath();
      ctx.moveTo(ppx, ppy);
      ctx.lineTo(px, py);
      ctx.strokeStyle = `rgba(${red}, ${green}, ${blue}, ${depthAlpha * 0.72})`;
      ctx.lineWidth = Math.max(0.6, star.size * scale * 0.85);
      ctx.lineCap = "round";
      ctx.stroke();

      ctx.beginPath();
      ctx.arc(px, py, Math.max(0.6, star.size * scale * 0.75), 0, Math.PI * 2);
      ctx.fillStyle = `rgba(${red}, ${green}, ${blue}, ${depthAlpha})`;
      ctx.fill();
    }

    frame = requestAnimationFrame(render);
  }

  function restart() {
    if (entry.dataset.motion === 'off') return;
    cancelAnimationFrame(frame);
    resize();
    render();
  }
  window.addEventListener('resize', restart);
  stopTunnel = () => {
    cancelAnimationFrame(frame);
    window.removeEventListener('resize', restart);
  };
  const toggle = button('Animation', () => {
    setMotion(entry.dataset.motion !== 'on');
  }, 'motion-toggle');
  toggle.setAttribute('role', 'switch');
  function setMotion(enabled) {
    entry.dataset.motion = enabled ? 'on' : 'off';
    toggle.setAttribute('aria-checked', String(enabled));
    if (enabled) restart();
    else cancelAnimationFrame(frame);
  }
  setMotion(true);
  entry.append(toggle);
}

function login() {
  const entry = find('#credentials').content.firstElementChild.cloneNode(true);
  tunnel(entry);
  const form = entry.querySelector('form');
  const reveal = form.querySelector('.reveal');
  reveal.setAttribute('aria-label', t('Show password'));
  reveal.onclick = () => {
    const password = form.elements.password;
    const show = password.type === 'password';
    password.type = show ? 'text' : 'password';
    reveal.setAttribute('aria-pressed', String(show));
  };
  for (const node of form.querySelectorAll('[data-text]')) node.textContent = t(node.dataset.text);
  const { username, password, remember } = form.elements;
  let saved = '';
  function syncSaved() {
    const active = saved && remember.checked && username.value.trim() === saved && !password.value;
    password.required = !active;
    password.placeholder = active ? '••••••••' : '';
    reveal.disabled = !!active;
  }
  if (desktop) api('bittunnel/remember').then(data => {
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
      form.querySelector('.feedback').textContent = error.message;
    }
    syncSaved();
  };
  form.onsubmit = event => {
    event.preventDefault();
    write('bittunnel/login', { username: username.value.trim(), password: password.value, remember: remember.checked, useSaved: !password.required });
  };
  view.replaceChildren(entry);
}

function showSession(state) {
  window.btWallet?.close();
  stopTunnel?.();
  stopTunnel = null;
  revision++;
  if (find('dialog').open) find('dialog').close('cancel');
  session = state;
  document.body.classList.toggle('signed', !!state?.signedIn);
  document.body.classList.toggle('panel', panel);
  message.textContent = state?.fileError || '';
  find('nav').replaceChildren();
  find('#tools').replaceChildren();
  if (panel) {
    view.replaceChildren(element('p', '', state?.displayName || state?.username || t('Sign in to your BitTunnel account')),
      button('Open BitTunnel', () => windowAction('main'), 'primary'), button('Close', () => windowAction('hide')));
    windowAction('fit?h=' + document.body.offsetHeight);
    return;
  }
  if (!state?.signedIn) return login();
  find('#tools').append(button('Sign out', async () => {
    if (await ask(state.username, 'Sign out of BitTunnel?', 'Sign out')) write('bittunnel/logout', {});
  }));
  load('Account');
}

async function load(target) {
  const current = ++revision;
  page = target;
  find('nav').replaceChildren(...['Account', 'Models', 'Agents', 'Local usage'].map(name => button(name, () => load(name), name === page ? 'active' : '')));
  view.replaceChildren();
  message.textContent = t('Loading…');
  if (page === 'Agents') return openEmbedded('agents');
  if (page === 'Local usage') return openEmbedded('usage');
  try {
    if (page === 'Models') {
      openModels(current);
      return;
    }
    const data = await api('bittunnel/overview?period=' + period);
    if (current !== revision) return;
    message.textContent = '';
    if (data.account.userID !== session?.userID) {
      await checkSession();
      return;
    }
    overview(data);
    return data;
  } catch (error) {
    if (current === revision) message.replaceChildren(t(error.message.trim()), button('Retry', () => load(target)));
  }
}

const money = amount => '$' + amount.toLocaleString('en-US', { minimumFractionDigits: 2, maximumFractionDigits: 6 });
const count = value => value.toLocaleString(language);
const timestamp = seconds => seconds ? new Date(seconds * 1000).toLocaleString(language, { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false }) : '—';

function metric(label, value) {
  return element('div', 'metric', element('small', '', t(label)), element('strong', '', value));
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
    const meter = element('progress', '');
    meter.max = 100;
    meter.value = plan.percentLeft;
    meter.setAttribute('aria-label', t('Remaining'));
    quota.append(element('div', 'line', element('strong', '', `${t('Remaining')} ${money(plan.remainingUSD)} / ${money(plan.totalUSD)}`),
      element('span', '', `${plan.percentLeft}%`)), meter);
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
  function plot(key, format) {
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
    models.replaceChildren();
    if (!sorted.length) models.append(element('p', 'empty', t('No usage data')));
    for (const model of sorted) {
      models.append(element('div', 'line', element('span', '', model.model), element('strong', '', format(model[key]))));
    }
  }
  for (const [key, label, format] of [['tokens', 'Tokens', count], ['costUSD', 'Cost', money], ['calls', 'Requests', count]]) {
    const tab = button(label, () => {
      for (const item of tabs.children) item.classList.toggle('active', item === tab);
      plot(key, format);
    }, key === 'tokens' ? 'active' : '');
    tabs.append(tab);
  }
  plot('tokens', count);
  return element('div', 'analysis', element('div', '', tabs, chart), element('div', '', element('h2', '', t('Model usage')), models));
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

function historySection(models) {
  const filter = element('select', '');
  filter.setAttribute('aria-label', t('Model'));
  filter.add(new Option(t('All models'), ''));
  for (const model of models || []) filter.add(new Option(model.model, model.model));
  const section = element('div', 'group records');
  view.append(element('div', 'line', element('h2', '', t('Usage history')), filter), section);
  let sequence = 0;
  async function fetchPage(number) {
    const request = ++sequence;
    const params = new URLSearchParams({ period, page: number, size: 10, model: filter.value });
    section.replaceChildren(element('p', 'empty', t('Loading…')));
    try {
      const data = await api('bittunnel/logs?' + params);
      if (request !== sequence || !section.isConnected) return;
      const labels = ['Time', 'Model', 'Input', 'Output', 'Total tokens', 'Cost'];
      section.replaceChildren(element('div', 'columns headings', ...labels.map(label => element('span', '', t(label)))));
      for (const item of data.items || []) section.append(logRow(item));
      if (!data.items?.length) section.append(element('p', 'empty', t('No records')));
      const pages = Math.max(1, Math.ceil(data.total / data.pageSize));
      const previous = button('Previous', () => fetchPage(number - 1));
      const next = button('Next', () => fetchPage(number + 1));
      previous.disabled = number <= 1;
      next.disabled = number >= pages;
      section.append(element('div', 'pager', element('small', '', `${t('Total')} ${count(data.total)}`), previous, `${number} / ${pages}`, next));
    } catch (error) {
      if (request === sequence) section.replaceChildren(element('div', 'empty', error.message, button('Retry', () => fetchPage(number))));
    }
  }
  filter.onchange = () => fetchPage(1);
  fetchPage(1);
}

function overview(data) {
  const { account, wallet, plans, usage, site } = data;
  const actions = window.btWallet?.attach(data, () => session?.userID, () => load('Account'));
  const identity = [account.username, account.email, account.group && `${t('Group')}: ${account.group}`, `ID: ${account.userID}`];
  const ranges = element('div', 'ranges');
  for (const [key, label] of [['today', 'Today'], ['7d', '7 days'], ['30d', '30 days']]) {
    ranges.append(button(label, () => { period = key; load('Account'); }, period === key ? 'active' : ''));
  }
  const name = account.displayName || account.username || 'BitTunnel';
  const profile = element('div', 'profile', element('span', 'avatar', Array.from(name)[0].toUpperCase()),
    element('div', '', element('strong', '', name), element('p', '', identity.filter(item => item && item !== name).join('  ·  '))));
  const walletRow = element('div', 'grid wallet', metric('Balance', actions && site?.quota_display ? btWallet.format(wallet.quota_raw, site.quota_display) : money(wallet.balanceUSD)),
    metric('Total spent', money(wallet.usedUSD)), metric('Lifetime requests', count(wallet.requestCount)));
  if (actions) walletRow.firstChild.append(actions.redeem);
  if (wallet.affBalanceUSD) profile.append(metric('Referral balance', money(wallet.affBalanceUSD)));
  const subscriptions = element('div', 'group');
  for (const plan of plans || []) subscriptions.append(planRow(plan));
  if (!plans?.length) subscriptions.append(element('p', 'empty', t('No plan data')));
  const totals = element('div', 'grid', metric('Total tokens', count(usage.totalTokens)),
    metric('Cost', money(usage.totalUSD)), metric('Requests', count(usage.totalCalls)));
  view.replaceChildren(
    element('div', 'line', element('h1', '', t('Account')), button('Refresh', () => load('Account'))),
    element('div', 'group', profile, walletRow),
    element('div', 'line', element('h2', '', t('Plans')), actions?.plans || ''), subscriptions,
    element('div', 'line', element('h2', '', t('Usage')), ranges),
    element('div', 'group usage', totals, trends(usage)));
  historySection(usage.models);
}

function openEmbedded(name, label = page) {
  const frame = element('iframe', name === 'groups' ? 'groups-frame' : 'agent-frame');
  frame.title = t(label);
  frame.src = name + '.html';
  frame.onload = () => {
    if (!frame.isConnected) return;
    message.textContent = '';
    if (!frame.contentDocument?.querySelector('#view-' + name)) checkSession();
  };
  if (name === 'groups') view.append(frame);
  else view.replaceChildren(frame);
}

window.addEventListener('message', event => {
  if (event.data === 'bittunnel:auth-check' && event.source === view.querySelector('iframe')?.contentWindow) checkSession();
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
async function checkSession() {
  if (writing) return;
  const current = revision;
  try {
    const state = await api('bittunnel/auth');
    if (current === revision && (state.signedIn !== session?.signedIn || state.userID !== session?.userID)) showSession(state);
  } catch (error) { message.textContent = error.message; }
}
window.addEventListener('focus', checkSession);
start().then(() => {
  if (desktop && new URLSearchParams(location.search).get('ask') === 'quit') window.askQuit();
});
