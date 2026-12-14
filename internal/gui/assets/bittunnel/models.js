'use strict';

function modelVendor(source) {
  const families = [
    ['OpenAI', /^(openai|gpt|chatgpt|o[134]|codex|dall-e|sora)/],
    ['Anthropic', /^(anthropic|claude)/], ['Google', /^(google|gemini|gemma|veo|imagen)/],
    ['DeepSeek', /^deepseek/], ['Qwen', /^(qwen|qwq|alibaba)/], ['xAI', /^(xai|x-ai|grok)/],
    ['Moonshot', /^(moonshot|kimi)/], ['Z.ai', /^(glm|zhipu|z-ai)/], ['MiniMax', /^minimax/],
    ['Meta', /^(meta|llama)/], ['Mistral', /^(mistral|codestral)/],
  ];
  return families.find(([, pattern]) => pattern.test(source.toLowerCase()))?.[0] || t('Other');
}

function openModels(current, active = 'Model list') {
  message.textContent = '';
  const tabs = element('div', 'model-tabs');
  for (const name of ['Model list', 'Local subscriptions', 'Routing groups']) {
    const control = button(name, () => openModels(++revision, name), name === active ? 'selected' : '');
    control.setAttribute('aria-pressed', name === active);
    tabs.append(control);
  }
  view.replaceChildren(tabs);
  if (active === 'Local subscriptions') view.append(localSources(current));
  else if (active === 'Routing groups') openEmbedded('groups', active);
  else modelList(current);
}

function localSources(current) {
  const rows = element('div', 'group');
  const feedback = element('p', 'model-notice');
  feedback.setAttribute('role', 'status');
  const refresh = button('Check local sign-ins', () => sync(undefined, true));
  const description = element('small', '', t('Enable a signed-in app to use its models in Agents. Requests use that subscription’s quota.'));
  const section = element('section', 'model-page local-sources',
    element('div', 'line model-service', element('div', '', element('h2', '', t('Local subscriptions')), description), refresh), rows, feedback);

  let request = 0;
  async function sync(body, scan = false) {
    const active = ++request;
    section.inert = true;
    feedback.textContent = t('Loading…');
    try {
      const sources = await api('bittunnel/sources' + (scan ? '?scan=1' : ''), body);
      if (current !== revision) return;
      const quotas = new Map();
      rows.replaceChildren(...sources.map(source => row(source, scan, quotas)));
      if (sources.some(source => source.enabled && source.available)) {
        section.inert = false;
        feedback.textContent = t('Reading subscription usage…');
        const readings = await api('bittunnel/sources?usage=1');
        if (current !== revision || active !== request) return;
        for (const [id, quota] of quotas) {
          const source = readings.find(item => item.id === id) || sources.find(item => item.id === id);
          const windows = source.available && source.enabled && source.windows;
          quota.replaceChildren(...(windows?.length ? windows.map(quotaLine) : [t('Quota unavailable')]));
        }
      }
      feedback.textContent = '';
    } catch (error) {
      if (active === request) feedback.textContent = t(error.message.trim());
    } finally { if (active === request) section.inert = false; }
  }

  function quotaLine(period) {
    const reset = period.resetsAt && new Date(period.resetsAt);
    const expired = reset && reset <= new Date();
    const track = element('span', 'quota-track');
    let left = t('Quota unavailable');
    if (!period.notReadSince && !expired) {
      if (period.text) left = period.display || left;
      else if (period.unlimited) left = t('Unlimited');
      else if (Number.isFinite(period.used)) {
        const remaining = Math.min(100, Math.max(0, 100 - period.used));
        left = `${remaining.toFixed(1)}% ${t('remaining')}`;
        const fill = element('span', '');
        fill.style.width = `${remaining}%`;
        track.append(fill);
      }
    }
    const time = element('span', 'quota-reset');
    if (reset && reset > new Date()) {
      time.textContent = `${t('Resets')} ${reset.toLocaleString(language, {month:'short', day:'numeric', hour:'2-digit', minute:'2-digit', hour12:false})}`;
      time.title = reset.toLocaleString(language);
    }
    return element('div', 'quota-line', element('span', '', period.name), track, element('span', 'quota-left', left), time);
  }

  function row(source, scanned, quotas) {
    const name = source.id === 'codex' ? 'Codex · ChatGPT' : 'Claude Code';
    const toggle = button('', async () => {
      if (!source.enabled && !await ask(name, 'Use this app’s current sign-in for models? Turning this off does not sign you out of the app.', 'Enable')) return;
      if (current === revision) sync({ id: source.id, enabled: !source.enabled });
    }, 'model-switch');
    toggle.setAttribute('role', 'switch');
    toggle.setAttribute('aria-checked', source.enabled);
    toggle.setAttribute('aria-label', name);
    const icon = element('img', 'source-icon');
    icon.src = `icons/${source.id === 'codex' ? 'codex' : 'claude'}-color.svg`;
    icon.alt = '';
    const title = element('div', 'model-name', element('strong', '', name));
    const entry = element('div', 'model-row', icon, title, toggle);
    if (source.available && source.enabled) {
      title.append(element('small', '', [source.user, source.plan].filter(Boolean).join(' · ')));
      const quota = element('small', 'source-quota');
      quotas.set(source.id, quota);
      entry.append(quota);
    }
    if (source.models?.length) {
      entry.append(element('details', '', element('summary', '', `${t('Models available')} · ${source.models.length}`),
        element('div', 'source-models', ...source.models.map(model => element('span', '', model)))));
    } else {
      let label = 'Off';
      if (scanned) label = source.available ? 'Signed in · Off' : 'No local sign-in detected';
      if (source.enabled) label = source.available ? 'Signed in, no models found' : 'Sign-in missing or changed. Reconnect to use this source.';
      title.append(element('small', '', t(label)));
    }
    return entry;
  }
  sync();
  return section;
}

function modelList(current) {
  let models = [];
  message.textContent = '';
  const key = `bittunnel:favorites:${session.baseURL}:${session.userID || session.username}`;
  let favorites = new Set();
  try { favorites = new Set(JSON.parse(localStorage.getItem(key))); } catch {}
  const results = new Map();
  let filter = 'All models';
  let visible = [];
  const list = element('div', 'model-list');
  const tabs = element('div', 'ranges');
  const search = element('input', '');
  search.type = 'search';
  search.placeholder = t('Search models');
  search.setAttribute('aria-label', search.placeholder);
  const vendor = element('select', '');
  vendor.setAttribute('aria-label', t('All vendors'));
  const status = element('small', '');
  const notice = element('p', 'model-notice');
  notice.setAttribute('role', 'status');
  const refresh = button('Refresh models', () => change('refresh', {}));
  const batch = button('Test visible models', () => test(visible));
  const toolbar = element('div', 'model-tools', search, vendor, batch);
  const section = element('section', 'model-page',
    element('div', 'line model-service', element('div', '', element('h2', '', t('BitTunnel models')), status), refresh),
    toolbar, tabs, notice, list);
  view.append(section);
  search.oninput = vendor.onchange = render;
  change('load');

  function update() {
    const previous = vendor.value;
    const vendors = [...new Set(models.map(model => modelVendor(model.source)))].sort();
    vendor.replaceChildren(new Option(t('All vendors'), ''), ...vendors.map(name => new Option(name, name)));
    if (vendors.includes(previous)) vendor.value = previous;
    render();
  }

  async function change(action, body) {
    section.inert = true;
    notice.textContent = t('Loading…');
    try {
      const data = await api('bittunnel/models' + (action === 'load' ? '' : '/' + action), body);
      if (current !== revision) return;
      models = Array.isArray(data) ? data : await api('bittunnel/models');
      if (action === 'refresh') results.clear();
      notice.textContent = '';
      update();
    } catch (error) { notice.textContent = t(error.message.trim()); }
    finally { section.inert = false; }
  }

  async function test(selection) {
    if (!await ask(`${t('Test')} · ${selection.length}`, 'This sends real requests and may use your quota.', 'Test')) return;
    section.inert = true;
    try {
      for (const model of selection) {
        if (current !== revision) break;
        notice.textContent = `${t('Testing…')} ${model.id}`;
        const result = await api('bittunnel/models/test', { id: model.id });
        results.set(model.source, result.ok ? `${result.ms} ms` : t('Failed'));
        render();
      }
      notice.textContent = '';
    } catch (error) { notice.textContent = t(error.message.trim()); }
    finally { section.inert = false; }
  }

  function edit(model, row) {
    const existing = list.querySelector('.model-edit');
    const close = existing?.previousElementSibling === row;
    existing?.remove();
    if (close) return;
    const input = element('input', '');
    input.placeholder = model.source;
    input.value = model.id === model.source ? '' : model.id;
    input.setAttribute('aria-label', t('Local model ID'));
    const form = element('form', 'model-edit', element('small', '', t('Clear to restore the original ID. Only the name used by agents changes.')),
      input, button('Cancel', () => form.remove()), element('button', 'primary', t('Apply')));
    form.onsubmit = event => {
      event.preventDefault();
      change('map', { id: model.id, alias: input.value.trim() });
    };
    row.after(form);
    input.focus();
  }

  function modelRow(model) {
    const starred = favorites.has(model.source);
    const star = button(starred ? '★' : '☆', () => {
      if (starred) favorites.delete(model.source); else favorites.add(model.source);
      try { localStorage.setItem(key, JSON.stringify([...favorites])); } catch (error) { notice.textContent = error.message; }
      render();
    }, 'model-star');
    star.setAttribute('aria-label', `${t('Favorite')} ${model.id}`);
    star.setAttribute('aria-pressed', starred);
    const toggle = button('', () => change('toggle', { id: model.id, enabled: !model.enabled }), 'model-switch');
    toggle.setAttribute('role', 'switch');
    toggle.setAttribute('aria-checked', model.enabled);
    toggle.setAttribute('aria-label', model.id);
    const details = [model.id !== model.source && `→ ${model.source}`, model.context && `${t('Context')} ${count(model.context)}`,
      model.vision && t('Vision'), model.reasoning && t('Reasoning')].filter(Boolean);
    const title = element('div', 'model-name', element('strong', '', model.id));
    if (details.length) title.append(element('small', '', details.join(' · ')));
    const row = element('div', 'model-row', star, title, button('Map ID', () => edit(model, row)),
      button(results.get(model.source) || 'Test', () => test([model])), toggle);
    return row;
  }

  function render() {
    const query = search.value.trim().toLowerCase();
    const matches = models.filter(model => (!vendor.value || modelVendor(model.source) === vendor.value) &&
      `${model.id} ${model.source}`.toLowerCase().includes(query));
    const filters = new Map([['All models', matches], ['Enabled', matches.filter(model => model.enabled)],
      ['Favorites', matches.filter(model => favorites.has(model.source))]]);
    status.textContent = `${t('Enabled')} ${models.filter(model => model.enabled).length} / ${models.length}`;
    tabs.replaceChildren(...Array.from(filters, ([name, items]) => button(`${t(name)} ${items.length}`, () => {
      filter = name;
      render();
    }, name === filter ? 'active' : '')));
    visible = filters.get(filter);
    batch.disabled = !visible.length;
    const groups = new Map();
    for (const model of visible) {
      const name = modelVendor(model.source);
      if (!groups.has(name)) groups.set(name, element('div', 'group'));
      groups.get(name).append(modelRow(model));
    }
    list.replaceChildren();
    for (const [name, rows] of groups) list.append(element('h3', '', name, element('small', '', `  ${rows.childElementCount}`)), rows);
    if (!visible.length) list.append(element('p', '', t('No matching models')));
  }
}
