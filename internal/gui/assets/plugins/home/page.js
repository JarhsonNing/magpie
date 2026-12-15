// BitTunnel Login Gate, Account Bar, and Card-Based Home Dashboard implementation.
(() => {
  if (document.documentElement.classList.contains("bt-embedded")) return;
  const btBoot = window.bootPrefs?.btAuth;
  if (!btBoot) return;

  let authState = { ...btBoot };
  let periodPick = "7d";
  let trendMetric = "cost"; // "cost" | "tokens"
  let showCNY = null; // null follows Settings' currency, boolean when toggled on card
  let planIdx = 0;
  let overview = null;
  let logsPage = { items: [], total: 0, page: 1, pageSize: 20 };
  let modelFilter = "";
  let textFilter = "";
  let expandedLogId = null;
  let loadingOverview = false;
  let loadingLogs = false;
  let hoverBarIdx = -1;

  // Open on the Home dashboard by default on first launch when no ?view= was asked.
  if (mode === "window" && !params.get("view")) {
    try {
      if (!localStorage.getItem("magpie.btHomeDefaulted")) {
        localStorage.setItem("magpie.btHomeDefaulted", "1");
        localStorage.setItem("magpie.lastView", "home");
      }
    } catch { /* ignore storage errors */ }
  }

  const hostLabel = (u) => {
    try { return new URL(u || "https://model.bittunnel.cc").host; } catch { return "model.bittunnel.cc"; }
  };

  function useCNY() {
    if (showCNY !== null) return showCNY;
    return (state?.settings?.currency || prefs?.currency) === "cny";
  }

  function fxRate() {
    return overview?.site?.usdExchangeRate > 0 ? overview.site.usdExchangeRate : (state?.fx?.rate > 0 ? state.fx.rate : 7.2);
  }

  function fmtMoney(usd, precise = false) {
    const v = Number(usd || 0);
    const cny = useCNY();
    const val = cny ? v * fxRate() : v;
    const sym = cny ? "¥" : "$";
    if (precise && val > 0 && val < 0.01) return sym + val.toFixed(6).replace(/0+$/, "").replace(/\.$/, ".00");
    if (precise) return sym + val.toFixed(4).replace(/00$/, "");
    return sym + val.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  }

  function fmtAltMoney(usd) {
    const v = Number(usd || 0);
    const cny = !useCNY();
    const val = cny ? v * fxRate() : v;
    const sym = cny ? "¥" : "$";
    return "≈ " + sym + val.toLocaleString(locale, { minimumFractionDigits: 2, maximumFractionDigits: 2 });
  }

  function fmtTok(n) {
    const v = Number(n || 0);
    if (v >= 1e6) return (v / 1e6).toFixed(2) + "M";
    if (v >= 1e3) return (v / 1e3).toFixed(1) + "K";
    return String(v);
  }

  function fmtTime(unixSec) {
    if (!unixSec) return "—";
    const d = new Date(unixSec * 1000);
    return d.toLocaleString(locale, { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
  }

  // ---------- Mandatory Login Overlay ----------
  let gateEl = null;
  function ensureGate() {
    if (gateEl) return gateEl;
    gateEl = el("div", "bt-gate");
    gateEl.id = "btAuthGate";
    gateEl.hidden = true;
    document.body.append(gateEl);
    return gateEl;
  }

  function renderGate() {
    const locked = !!(authState.required && !authState.signedIn);
    const g = ensureGate();
    if (!locked) {
      delete document.documentElement.dataset.btLocked;
      g.hidden = true;
      g.replaceChildren();
      window.__btReleaseFetchGate?.();
      renderAccountBar();
      return;
    }

    document.documentElement.dataset.btLocked = "1";
    g.hidden = false;
    g.replaceChildren();

    if (mode === "window" && !web) {
      g.append(el("div", "bt-gate-drag"));
    }

    const card = el("div", "bt-gate-card");
    const brand = el("div", "bt-gate-brand");
    const mark = el("span", "bt-gate-mark");
    const logoImg = document.createElement("img");
    logoImg.src = "icons/bittunnel-color.svg";
    logoImg.width = 36;
    logoImg.height = 36;
    logoImg.alt = "";
    mark.append(logoImg);
    brand.append(mark, el("div", "bt-gate-title", t("Sign in to BitTunnel")));

    const host = hostLabel(authState.baseURL);
    const sub = el("p", "bt-gate-sub");
    sub.append(
      document.createTextNode(t("Connect your {host} account to unlock models and gateway", { host }) + " "),
    );
    const chip = el("span", "bt-host-chip");
    chip.append(el("i", "bt-dot"), document.createTextNode(host));
    sub.append(chip);

    const form = el("form", "bt-form");
    const userField = el("div", "bt-field");
    const userLbl = el("label", "", t("BitTunnel username or email"));
    userLbl.htmlFor = "btLoginUser";
    const userInp = el("input", "bt-input");
    userInp.id = "btLoginUser";
    userInp.type = "text";
    userInp.autocomplete = "username";
    userInp.spellcheck = false;
    userInp.placeholder = t("Enter your account");
    userField.append(userLbl, userInp);

    const pwField = el("div", "bt-field");
    const pwLbl = el("label", "", t("BitTunnel password"));
    pwLbl.htmlFor = "btLoginPass";
    const pwWrap = el("div", "bt-input-wrap bt-pw-wrap");
    const pwInp = el("input", "bt-input");
    pwInp.id = "btLoginPass";
    pwInp.type = "password";
    pwInp.autocomplete = "current-password";
    pwInp.placeholder = t("Enter your password");
    const pwBtn = el("button", "bt-pw-toggle", t("Show password"));
    pwBtn.type = "button";
    pwBtn.onclick = () => {
      const show = pwInp.type === "password";
      pwInp.type = show ? "text" : "password";
      pwBtn.textContent = t(show ? "Hide password" : "Show password");
      pwInp.focus(NO_SCROLL);
    };
    pwWrap.append(pwInp, pwBtn);
    pwField.append(pwLbl, pwWrap);

    const errBox = el("div", "bt-err");
    errBox.id = "btLoginError";
    if (authState.fileError) {
      errBox.textContent = authState.fileError;
      errBox.hidden = false;
    } else {
      errBox.hidden = true;
    }

    const submit = el("button", "bt-submit", t("Sign in and connect"));
    submit.type = "submit";

    form.onsubmit = async (ev) => {
      ev.preventDefault();
      const username = userInp.value.trim();
      const password = pwInp.value;
      if (!username || !password) {
        errBox.textContent = !username ? t("Enter your account") : t("Enter your password");
        errBox.hidden = false;
        return;
      }
      errBox.hidden = true;
      submit.disabled = true;
      submit.textContent = t("Signing in and provisioning key…");
      try {
        const res = await api("bittunnel/login", { username, password });
        authState = { ...res };
        window.btWallet?.close();
        overview = null;
        renderGate();
        if (mode === "window") {
          try { localStorage.setItem("magpie.lastView", "home"); } catch {}
          await show("home");
        }
        load();
        loadProviders().catch(() => {});
      } catch (err) {
        errBox.textContent = err?.message || String(err);
        errBox.hidden = false;
        submit.disabled = false;
        submit.textContent = t("Sign in and connect");
        if (mode === "panel") fitGatePanel();
      }
    };

    form.append(userField, pwField, errBox, submit);
    card.append(brand, sub, form);
    g.append(card);

    requestAnimationFrame(() => {
      userInp.focus(NO_SCROLL);
      if (mode === "panel") fitGatePanel();
    });
  }

  function fitGatePanel() {
    if (mode !== "panel" || !gateEl || gateEl.hidden) return;
    const h = Math.ceil(gateEl.scrollHeight + 8);
    if (h > 80) fetch(`/api/window/fit?h=${h}`, { method: "POST" }).catch(() => {});
  }

  async function doSignOut() {
    try {
      const res = await api("bittunnel/logout", {});
      authState = { ...res };
      window.btWallet?.close();
      overview = null;
      logsPage = { items: [], total: 0, page: 1, pageSize: 20 };
      renderGate();
    } catch (err) {
      statusErr(err);
    }
  }

  // ---------- Sidebar Account Pill ----------
  function renderAccountBar() {
    let bar = document.getElementById("btAccountBar");
    if (!authState.signedIn) {
      bar?.remove();
      return;
    }
    const foot = document.querySelector("#side .side-foot");
    if (!foot) return;
    if (!bar) {
      bar = el("div", "bt-acct-bar");
      bar.id = "btAccountBar";
      foot.append(bar);
    }
    bar.replaceChildren();
    bar.append(el("i", "bt-dot"));
    const who = el("div", "bt-acct-who");
    who.append(
      el("div", "bt-acct-name", authState.displayName || authState.username || "BitTunnel"),
      el("div", "bt-acct-host", hostLabel(authState.baseURL)),
    );
    const out = el("button", "bt-acct-out", t("Sign out of BitTunnel"));
    out.type = "button";
    out.onclick = doSignOut;
    bar.append(who, out);
  }

  // ---------- Card-Based Home Dashboard ----------
  const ICON_WALLET = '<rect x="2.2" y="4" width="11.6" height="8" rx="1.6"/><path d="M2.2 6.8h11.6M10.5 9.4h1.5"/>';
  const ICON_PLAN = '<rect x="2.5" y="2.8" width="11" height="10.4" rx="1.6"/><path d="M5.5 6.2h5M5.5 9.2h3.2"/>';
  const ICON_TREND = '<path d="M3 12.5V8.5M6.3 12.5V5.5M9.7 12.5V7.2M13 12.5V3.5"/>';
  const ICON_MODELS = '<circle cx="8" cy="8" r="5.2"/><path d="M8 2.8V8l3.6 2.2"/>';
  const ICON_LOGS = '<rect x="2.5" y="3" width="11" height="10" rx="1.5"/><path d="M5.2 6.2h5.6M5.2 8.8h5.6M5.2 11.2h3.4"/>';
  const ICON_REFRESH = '<path d="M13.2 8a5.2 5.2 0 1 1-1.5-3.7M13.2 2.6v2.8h-2.8"/>';

  function cardIcon(paths) {
    const s = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    s.setAttribute("viewBox", "0 0 16 16");
    s.setAttribute("width", "14");
    s.setAttribute("height", "14");
    s.setAttribute("fill", "none");
    s.setAttribute("stroke", "currentColor");
    s.setAttribute("stroke-width", "1.5");
    s.setAttribute("stroke-linecap", "round");
    s.setAttribute("stroke-linejoin", "round");
    s.setAttribute("aria-hidden", "true");
    s.innerHTML = paths;
    return s;
  }

  async function fetchHomeAll(forceLogsPage1 = false) {
    if (!authState.signedIn) return;
    if (forceLogsPage1) logsPage.page = 1;
    loadingOverview = true;
    loadingLogs = true;
    paintHome();
    try {
      const [ov, lg] = await Promise.all([
        api(`bittunnel/overview?period=${encodeURIComponent(periodPick)}`),
        api(`bittunnel/logs?period=${encodeURIComponent(periodPick)}&page=${logsPage.page}&size=${logsPage.pageSize}${modelFilter ? "&model=" + encodeURIComponent(modelFilter) : ""}`),
      ]);
      if (!authState.signedIn || ov?.account?.userID !== authState.userID) {
        window.btWallet?.close();
        return;
      }
      overview = ov;
      if (planIdx >= (ov?.plans?.length || 0)) planIdx = 0;
      logsPage = lg || { items: [], total: 0, page: 1, pageSize: 20 };
      return ov;
    } catch (err) {
      if (err?.message?.includes("重新登录") || err?.message?.includes("尚未登录")) {
        const st = await api("bittunnel/auth").catch(() => null);
        if (st && !st.signedIn) { authState = st; renderGate(); return; }
      }
      statusErr(err);
    } finally {
      loadingOverview = false;
      loadingLogs = false;
      paintHome();
    }
  }

  async function fetchLogsOnly() {
    if (!authState.signedIn) return;
    loadingLogs = true;
    paintHome();
    try {
      const lg = await api(`bittunnel/logs?period=${encodeURIComponent(periodPick)}&page=${logsPage.page}&size=${logsPage.pageSize}${modelFilter ? "&model=" + encodeURIComponent(modelFilter) : ""}`);
      logsPage = lg || { items: [], total: 0, page: 1, pageSize: 20 };
    } catch (err) {
      statusErr(err);
    } finally {
      loadingLogs = false;
      paintHome();
    }
  }

  function paintHome() {
    const root = document.getElementById("btHomeRoot");
    if (!root) return;
    root.replaceChildren();

    // 1. Header Strip
    const head = el("div", "bt-head");
    const left = el("div", "bt-head-left");
    const acct = overview?.account || authState;
    const userBadge = el("span", "bt-user-badge", acct.displayName || acct.username || "BitTunnel");
    left.append(userBadge);
    if (acct.group) left.append(el("span", "bt-group-pill", acct.group));
    const hostChip = el("span", "bt-host-chip");
    hostChip.append(el("i", "bt-dot"), document.createTextNode(hostLabel(acct.baseURL)));
    left.append(hostChip);

    const right = el("div", "bt-head-right");
    const periodSegs = el("div", "segs");
    for (const [id, key] of [["today", "TodayRange"], ["7d", "Last7Days"], ["30d", "Last30Days"]]) {
      const b = el("button", id === periodPick ? "on" : "", t(key));
      b.type = "button";
      b.onclick = () => {
        if (periodPick === id) return;
        periodPick = id;
        hoverBarIdx = -1;
        fetchHomeAll(true);
      };
      periodSegs.append(b);
    }
    const refreshBtn = el("button", "icon" + (loadingOverview || loadingLogs ? " bt-spinning" : ""));
    refreshBtn.type = "button";
    refreshBtn.title = t("Refresh dashboard");
    refreshBtn.setAttribute("aria-label", t("Refresh dashboard"));
    refreshBtn.append(cardIcon(ICON_REFRESH));
    refreshBtn.onclick = () => fetchHomeAll(false);

    const outHeadBtn = el("button", "text bt-head-out", t("Sign out of BitTunnel"));
    outHeadBtn.type = "button";
    outHeadBtn.onclick = doSignOut;

    right.append(periodSegs, refreshBtn, outHeadBtn);
    head.append(left, right);
    root.append(head);

    // 2. Top Grid: Wallet Card + Plan Allowances Card
    const topGrid = el("div", "bt-top-grid");
    topGrid.append(buildWalletCard(), buildPlanCard());
    root.append(topGrid);

    // 3. Middle Grid: Usage Trend Card + Model Breakdown Card
    const midGrid = el("div", "bt-mid-grid");
    midGrid.append(buildTrendCard(), buildModelsCard());
    root.append(midGrid);

    // 4. Bottom Card: Request Detail Logs Table
    root.append(buildLogsCard());
  }

  function walletActions() {
    if (!overview || !window.btWallet) return;
    const actions = btWallet.attach(overview, () => authState.userID, () => fetchHomeAll(false));
    actions.redeem.className = "bt-act-link primary";
    actions.plans.className = "bt-act-link";
    return actions;
  }

  function buildWalletCard() {
    const card = el("section", "bt-card bt-wallet-card");
    const head = el("div", "bt-card-head");
    const title = el("div", "bt-card-title");
    title.append(cardIcon(ICON_WALLET), el("span", "", t("BitTunnel wallet balance")));
    const curBtn = el("button", "bt-cur-btn", useCNY() ? "¥ CNY" : "$ USD");
    curBtn.type = "button";
    curBtn.onclick = () => {
      showCNY = !useCNY();
      paintHome();
    };
    head.append(title, curBtn);

    const w = overview?.wallet;
    const hero = el("div", "bt-hero-row");
    hero.append(
      el("div", "bt-hero-val", w ? fmtMoney(w.balanceUSD) : "—"),
      el("div", "bt-hero-alt", w ? fmtAltMoney(w.balanceUSD) : ""),
    );

    const mini = el("div", "bt-mini-stats");
    const addMini = (k, v) => {
      const box = el("div", "bt-mini-item");
      box.append(el("span", "bt-mini-k", k), el("span", "bt-mini-v", v));
      mini.append(box);
    };
    addMini(t("BitTunnel cumulative spend"), w ? fmtMoney(w.usedUSD) : "—");
    addMini(t("BitTunnel total requests"), w ? Number(w.requestCount || 0).toLocaleString(locale) : "—");
    addMini(t("BitTunnel referral credit"), w ? fmtMoney(w.affBalanceUSD) : "—");

    const base = overview?.account?.baseURL || authState.baseURL || "https://model.bittunnel.cc";
    const actions = el("div", "bt-card-actions");
    const topup = el("button", "bt-act-link primary", t("Top up wallet ↗"));
    topup.type = "button";
    topup.onclick = () => api("open", { url: base.replace(/\/$/, "") + "/console/topup" }).catch(() => {});
    const toAgents = el("button", "bt-act-link", t("Configure agents ›"));
    toAgents.type = "button";
    toAgents.onclick = () => show("agents");
    actions.append(walletActions()?.redeem || topup, toAgents);

    card.append(head, hero, mini, actions);
    return card;
  }

  function buildPlanCard() {
    const card = el("section", "bt-card bt-plan-card");
    const head = el("div", "bt-card-head");
    const title = el("div", "bt-card-title");
    title.append(cardIcon(ICON_PLAN), el("span", "", t("BitTunnel plan allowances")));
    const plans = overview?.plans || [];
    const cur = plans[planIdx] || null;

    if (cur) {
      const pill = el("span", "bt-status-pill");
      const dotCls = cur.status === "active" ? "bt-dot" : cur.status === "exhausted" ? "bt-dot amber" : "bt-dot muted";
      const statusKey = cur.status === "active" ? "Plan active" : cur.status === "exhausted" ? "Plan exhausted" : cur.status === "pending" ? "Plan pending" : "Plan expired";
      pill.append(el("i", dotCls), document.createTextNode(t(statusKey)));
      head.append(title, pill);
    } else {
      head.append(title);
    }
    card.append(head);

    if (plans.length > 1) {
      const tabs = el("div", "bt-plan-tabs");
      plans.forEach((p, idx) => {
        const tb = el("button", "bt-plan-tab" + (idx === planIdx ? " on" : ""), p.name);
        tb.type = "button";
        tb.onclick = () => { planIdx = idx; paintHome(); };
        tabs.append(tb);
      });
      card.append(tabs);
    }

    if (!cur) {
      const empty = el("div", "bt-plan-empty");
      empty.append(
        el("b", "", t("No active subscription plan")),
        el("span", "", t("Requests are billed directly from your wallet balance at pay-as-you-go rates")),
      );
      const base = overview?.account?.baseURL || authState.baseURL || "https://model.bittunnel.cc";
      const actions = el("div", "bt-card-actions");
      const browse = el("button", "bt-act-link", t("Browse plans ↗"));
      browse.type = "button";
      browse.onclick = () => api("open", { url: base }).catch(() => {});
      actions.append(walletActions()?.plans || browse);
      card.append(empty, actions);
      return card;
    }

    const nameRow = el("div", "bt-plan-name-row");
    nameRow.append(el("div", "bt-plan-name", cur.name));
    if (cur.expiresAt > 0) {
      const daysLeft = Math.ceil((cur.expiresAt * 1000 - Date.now()) / 86400000);
      const expTxt = daysLeft > 0 ? t("Expires in {days}d", { days: daysLeft }) : t("Plan expires today");
      nameRow.append(el("span", "bt-plan-exp", expTxt));
    }

    const meter = el("div", "bt-meter-wrap");
    const labels = el("div", "bt-meter-labels");
    if (cur.unlimited) {
      labels.append(el("span", "bt-meter-left", t("Unlimited plan quota")));
    } else {
      labels.append(
        el("span", "bt-meter-left", fmtMoney(cur.remainingUSD)),
        el("span", "bt-meter-pct", t("{pct}% remaining", { pct: cur.percentLeft.toFixed(1) })),
      );
    }
    const bar = el("div", "bt-meter-bar");
    const fillPct = cur.unlimited ? 100 : Math.max(0, Math.min(100, cur.percentLeft));
    const fillCls = fillPct <= 10 ? "bt-meter-fill low" : fillPct <= 30 ? "bt-meter-fill warn" : "bt-meter-fill";
    const fill = el("div", fillCls);
    fill.style.width = `${fillPct}%`;
    bar.append(fill);

    const subMeta = el("div", "bt-sub-line", cur.unlimited
      ? ""
      : t("Remaining {left} of {total}", { left: fmtMoney(cur.remainingUSD), total: fmtMoney(cur.totalUSD) }));
    meter.append(labels, bar, subMeta);

    if (cur.windowTotalUSD > 0) {
      meter.append(el("div", "bt-sub-line", t("Window quota: {used} / {total}", {
        used: fmtMoney(cur.windowUsedUSD),
        total: fmtMoney(cur.windowTotalUSD),
      })));
    }

    card.append(nameRow, meter);
    const purchase = walletActions()?.plans;
    if (purchase) card.append(purchase);
    return card;
  }

  function buildTrendCard() {
    const card = el("section", "bt-card bt-trend-card");
    const head = el("div", "bt-card-head");
    const title = el("div", "bt-card-title");
    title.append(cardIcon(ICON_TREND), el("span", "", t("BitTunnel usage trend")));

    const metricSegs = el("div", "segs");
    for (const [id, key] of [["cost", "Trend by cost"], ["tokens", "Trend by tokens"]]) {
      const b = el("button", trendMetric === id ? "on" : "", t(key));
      b.type = "button";
      b.onclick = () => { trendMetric = id; paintHome(); };
      metricSegs.append(b);
    }
    head.append(title, metricSegs);

    const u = overview?.usage;
    const kpi = el("div", "bt-kpi-strip");
    const addKpi = (k, v) => {
      const item = el("div", "bt-mini-item");
      item.append(el("span", "bt-mini-k", k), el("span", "bt-mini-v", v));
      kpi.append(item);
    };
    addKpi(t("Period spend"), u ? fmtMoney(u.totalUSD) : "—");
    addKpi(t("Period calls"), u ? Number(u.totalCalls || 0).toLocaleString(locale) : "—");
    addKpi(t("Period tokens"), u ? fmtTok(u.totalTokens) : "—");
    addKpi(t("Live rate"), u ? `${u.rpm || 0} RPM · ${fmtTok(u.tpm || 0)} TPM` : "—");

    const series = u?.series || [];
    const hasAny = series.some((s) => s.costUSD > 0 || s.tokens > 0 || s.calls > 0);
    const chartBox = el("div", "bt-chart-box");

    if (!series.length || !hasAny) {
      chartBox.append(el("div", "bt-empty-box", t("No usage data in this period")));
    } else {
      const vals = series.map((s) => (trendMetric === "tokens" ? s.tokens : s.costUSD));
      const maxVal = Math.max(...vals, 1e-9);
      const W = 480, H = 118, padBottom = 18;
      const plotH = H - padBottom - 6;
      const step = W / series.length;
      const barW = Math.max(6, Math.min(28, step * 0.62));

      const svgNS = "http://www.w3.org/2000/svg";
      const svgEl = document.createElementNS(svgNS, "svg");
      svgEl.setAttribute("viewBox", `0 0 ${W} ${H}`);
      svgEl.setAttribute("class", "bt-chart-svg");

      const cap = el("div", "bt-chart-cap");
      const paintCap = (idx) => {
        const item = series[idx >= 0 ? idx : series.length - 1];
        if (!item) return;
        cap.replaceChildren(
          el("span", "", item.label),
          el("span", "", `${item.calls} req · ${fmtTok(item.tokens)} tok · ${fmtMoney(item.costUSD, true)}`),
        );
      };
      paintCap(hoverBarIdx);

      series.forEach((b, i) => {
        const v = vals[i];
        const h = v > 0 ? Math.max(4, (v / maxVal) * plotH) : 2;
        const x = i * step + (step - barW) / 2;
        const y = plotH + 4 - h;
        const rect = document.createElementNS(svgNS, "rect");
        rect.setAttribute("x", x.toFixed(1));
        rect.setAttribute("y", y.toFixed(1));
        rect.setAttribute("width", barW.toFixed(1));
        rect.setAttribute("height", h.toFixed(1));
        rect.setAttribute("rx", "3");
        rect.setAttribute("class", "bt-bar" + (i === hoverBarIdx ? " active" : ""));
        rect.onmouseenter = () => { hoverBarIdx = i; paintCap(i); };
        svgEl.append(rect);

        const stride = series.length > 14 ? 5 : series.length > 7 ? 2 : 1;
        if (i % stride === 0 || i === series.length - 1) {
          const txt = document.createElementNS(svgNS, "text");
          txt.setAttribute("x", (x + barW / 2).toFixed(1));
          txt.setAttribute("y", String(H - 3));
          txt.setAttribute("text-anchor", "middle");
          txt.setAttribute("fill", "currentColor");
          txt.setAttribute("font-size", "9.5");
          txt.setAttribute("opacity", "0.55");
          txt.textContent = b.label;
          svgEl.append(txt);
        }
      });

      chartBox.append(svgEl, cap);
    }

    card.append(head, kpi, chartBox);
    return card;
  }

  function buildModelsCard() {
    const card = el("section", "bt-card bt-models-card");
    const models = overview?.usage?.models || [];
    const head = el("div", "bt-card-head");
    const title = el("div", "bt-card-title");
    title.append(cardIcon(ICON_MODELS), el("span", "", t("BitTunnel model breakdown")));
    head.append(title, el("span", "bt-sub-line", t("{n} active models", { n: models.length })));
    card.append(head);

    if (!models.length) {
      card.append(el("div", "bt-empty-box", t("No usage data in this period")));
      return card;
    }

    const list = el("div", "bt-model-list");
    for (const m of models) {
      const row = el("button", "bt-model-row" + (modelFilter === m.model ? " on" : ""));
      row.type = "button";
      row.title = t("Click a model to filter request logs below");
      const top = el("div", "bt-model-top");
      top.append(
        el("span", "bt-model-name", m.model),
        el("span", "bt-model-cost", fmtMoney(m.costUSD, true)),
      );
      const meta = el("div", "bt-model-meta");
      meta.append(
        el("span", "", `${Number(m.calls).toLocaleString(locale)} req · ${fmtTok(m.tokens)} tok`),
        el("span", "", `${m.share.toFixed(1)}%`),
      );
      const bar = el("div", "bt-share-bar");
      const fill = el("div", "bt-share-fill");
      fill.style.width = `${Math.max(2, Math.min(100, m.share))}%`;
      bar.append(fill);

      row.onclick = () => {
        modelFilter = modelFilter === m.model ? "" : m.model;
        logsPage.page = 1;
        fetchLogsOnly();
      };
      row.append(top, meta, bar);
      list.append(row);
    }
    card.append(list);
    return card;
  }

  function buildLogsCard() {
    const card = el("section", "bt-card bt-logs-card");
    const head = el("div", "bt-card-head");
    const title = el("div", "bt-card-title");
    title.append(cardIcon(ICON_LOGS), el("span", "", t("BitTunnel request logs")));
    head.append(title, el("span", "bt-sub-line", t("{n} records", { n: Number(logsPage.total || 0).toLocaleString(locale) })));

    // Toolbar: app menu model selector + active filter chip + search input
    const tools = el("div", "bt-logs-tools");
    const modelOpts = [
      { v: "", name: t("All BitTunnel models"), literalName: true, note: "" },
      ...(overview?.usage?.models || []).map((m) => ({ v: m.model, name: m.model, literalName: true, note: `${m.calls} req` })),
    ];
    const modelBtn = el("button", "sess-pick");
    modelBtn.type = "button";
    modelBtn.textContent = modelFilter || t("All BitTunnel models");
    modelBtn.onclick = (ev) => {
      ev.stopPropagation();
      openProtoMenu(modelBtn, modelOpts, modelFilter, (picked) => {
        modelFilter = picked;
        logsPage.page = 1;
        fetchLogsOnly();
      }, t("BitTunnel model breakdown"), "", "left");
    };
    tools.append(modelBtn);

    if (modelFilter) {
      const chip = el("span", "bt-filter-chip");
      const clear = el("button", "", "×");
      clear.type = "button";
      clear.title = t("Clear model filter");
      clear.onclick = () => { modelFilter = ""; logsPage.page = 1; fetchLogsOnly(); };
      chip.append(document.createTextNode(modelFilter), clear);
      tools.append(chip);
    }

    const grow = el("span", "grow");
    const search = el("input", "sess-filter");
    search.type = "search";
    search.spellcheck = false;
    search.autocomplete = "off";
    search.placeholder = t("Filter model or token…");
    search.value = textFilter;
    search.oninput = () => {
      textFilter = search.value;
      renderLogsTableBody(tbody);
    };
    tools.append(grow, search);

    const wrap = el("div", "bt-table-wrap");
    const table = el("table", "bt-table");
    const thead = document.createElement("thead");
    const hr = document.createElement("tr");
    for (const [lbl, num] of [
      [t("Log time"), false],
      [t("Model & token"), false],
      [t("Prompt / Completion / Cache"), true],
      [t("Latency / TTFT"), true],
      [t("Billing & cost"), true],
    ]) {
      const th = el("th", num ? "num" : "", lbl);
      hr.append(th);
    }
    thead.append(hr);
    const tbody = document.createElement("tbody");
    renderLogsTableBody(tbody);
    table.append(thead, tbody);
    wrap.append(table);

    // Pagination
    const totalPages = Math.max(1, Math.ceil((logsPage.total || 0) / (logsPage.pageSize || 20)));
    const pager = el("div", "bt-pager");
    pager.append(el("span", "", t("Page {p} of {total}", { p: logsPage.page, total: totalPages })));
    const pBtns = el("div", "bt-pager-btns");
    const prev = el("button", "text", t("Prev page"));
    prev.type = "button";
    prev.disabled = logsPage.page <= 1 || loadingLogs;
    prev.onclick = () => { if (logsPage.page > 1) { logsPage.page--; fetchLogsOnly(); } };
    const next = el("button", "text", t("Next page"));
    next.type = "button";
    next.disabled = logsPage.page >= totalPages || loadingLogs;
    next.onclick = () => { if (logsPage.page < totalPages) { logsPage.page++; fetchLogsOnly(); } };
    pBtns.append(prev, next);
    pager.append(pBtns);

    card.append(head, tools, wrap, pager);
    return card;
  }

  function renderLogsTableBody(tbody) {
    tbody.replaceChildren();
    const q = textFilter.trim().toLowerCase();
    const items = (logsPage.items || []).filter((it) => !q || it.model.toLowerCase().includes(q) || (it.tokenName || "").toLowerCase().includes(q));
    if (!items.length) {
      const tr = document.createElement("tr");
      const td = el("td", "bt-empty-box", t("No request logs matching current filter"));
      td.colSpan = 5;
      tr.append(td);
      tbody.append(tr);
      return;
    }

    for (const it of items) {
      const tr = el("tr", "bt-log-row");
      const tdTime = el("td", "", fmtTime(it.createdAt));

      const tdModel = document.createElement("td");
      const mLine = el("div", "bt-log-model");
      mLine.append(el("code", "", it.model || "—"));
      if (it.stream) mLine.append(el("span", "bt-tag stream", "Stream"));
      tdModel.append(mLine);
      if (it.tokenName) tdModel.append(el("div", "bt-sub-line", `key: ${it.tokenName}`));

      const tdTok = el("td", "num");
      tdTok.append(el("div", "", `${fmtTok(it.promptTokens)} / ${fmtTok(it.completionTokens)}`));
      if (it.cacheTokens > 0 || it.cacheWriteTokens > 0) {
        tdTok.append(el("div", "bt-sub-line", `cache: ${fmtTok(it.cacheTokens)}`));
      }

      const tdLat = el("td", "num");
      tdLat.append(el("div", "", `${it.useTimeSec || 0}s`));
      if (it.firstTokenMs > 0) {
        tdLat.append(el("div", "bt-sub-line", `TTFT ${it.firstTokenMs}ms`));
      }

      const tdCost = el("td", "num");
      const srcTag = el("span", "bt-tag" + (it.billingSource === "plan" ? " plan" : ""), t(it.billingSource === "plan" ? "Billed to plan" : "Billed to wallet"));
      const costLine = el("div", "");
      costLine.append(srcTag, document.createTextNode(" " + fmtMoney(it.costUSD, true)));
      tdCost.append(costLine);

      tr.append(tdTime, tdModel, tdTok, tdLat, tdCost);
      tr.onclick = () => {
        expandedLogId = expandedLogId === it.id ? null : it.id;
        renderLogsTableBody(tbody);
      };
      tbody.append(tr);

      if (expandedLogId === it.id) {
        const dtr = el("tr", "bt-log-detail");
        const dtd = document.createElement("td");
        dtd.colSpan = 5;
        const grid = el("div", "bt-detail-grid");
        const addPair = (label, val) => {
          if (val === undefined || val === "" || val === 0) return;
          const sp = document.createElement("span");
          sp.append(el("b", "", label + ":"), document.createTextNode(String(val)));
          grid.append(sp);
        };
        addPair(t("Model ratio"), it.modelRatio ? `${it.modelRatio}×` : "");
        addPair(t("Completion ratio"), it.completionRatio ? `${it.completionRatio}×` : "");
        addPair(t("Group ratio"), it.groupRatio ? `${it.groupRatio}×` : "");
        addPair(t("Billing group"), it.group);
        if (it.cacheTokens > 0 || it.cacheWriteTokens > 0) {
          addPair(t("Cache read / write"), `${it.cacheTokens || 0} / ${it.cacheWriteTokens || 0}`);
        }
        addPair(t("Raw quota units"), Number(it.quotaRaw || 0).toLocaleString(locale));
        addPair(t("Client IP"), it.ip);
        dtd.append(grid);
        dtr.append(dtd);
        tbody.append(dtr);
      }
    }
  }

  window.__btHome = {
    open: () => (overview ? (paintHome(), fetchHomeAll(false)) : fetchHomeAll(false)),
    refresh: () => fetchHomeAll(false),
    reload: () => fetchHomeAll(false),
    paint: () => { renderAccountBar(); paintHome(); },
  };

  renderGate();
  renderAccountBar();
})();
