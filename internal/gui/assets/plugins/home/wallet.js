// Shared by the desktop Account view and the Home dashboard.
(() => {
  if (window.bootPrefs?.web) return;
  const t = window.btWalletText;
  const node = (tag, css, text) => {
    const n = document.createElement(tag);
    if (css) n.className = css;
    if (text != null) n.textContent = text;
    return n;
  };
  const btn = (label, run, primary = false) => {
    const b = node("button", "text" + (primary ? " primary" : ""), label);
    b.type = "button";
    b.onclick = run;
    return b;
  };
  const controls = (...items) => {
    const div = node("div", "bt-actions");
    div.append(...items);
    return div;
  };
  const integer = (raw) => /^-?\d+$/.test(String(raw)) ? BigInt(raw) : null;
  const number = (raw) => integer(raw)?.toLocaleString() ?? "—";

  function decimalRatio(value) {
    const parts = /^(\d+)(?:\.(\d+))?(?:e([+-]?\d+))?$/i.exec(String(value));
    if (!parts) return [1n, 1n];
    const fraction = parts[2] || "";
    const exponent = Number(parts[3] || 0) - fraction.length;
    const digits = BigInt(parts[1] + fraction);
    if (digits === 0n) return [1n, 1n];
    return exponent < 0 ? [digits, 10n ** BigInt(-exponent)] : [digits * 10n ** BigInt(exponent), 1n];
  }

  function formatQuota(raw, display, log = false) {
    const quota = integer(raw);
    if (quota === null || !display) return "—";
    const negative = quota < 0n;
    const magnitude = negative ? -quota : quota;
    const type = display.quota_display_type;
    if (type === "TOKENS") {
      if (log || magnitude < 1000n) return quota.toString();
      const tenths = (magnitude + 50n) / 100n;
      const suffix = tenths % 10n;
      return `${negative ? "-" : ""}${tenths / 10n}${suffix ? "." + suffix : ""}k`;
    }
    const [units, unitScale] = decimalRatio(display.quota_per_unit);
    const [rate, rateScale] = decimalRatio(type === "CNY" ? display.usd_exchange_rate : type === "CUSTOM" ? display.custom_currency_exchange_rate : 1);
    const numerator = magnitude * rate * unitScale;
    const denominator = units * rateScale;
    const digits = numerator >= denominator ? (log ? 4 : 2) : (log ? 6 : 4);
    const place = 10n ** BigInt(digits);
    const rounded = (numerator * place * 2n + denominator) / (denominator * 2n);
    const scaled = magnitude && rounded === 0n ? 1n : rounded;
    const whole = scaled / place;
    const fraction = String(scaled % place).padStart(digits, "0").replace(/0+$/, "");
    const price = type === "CUSTOM" ? {} : { style: "currency", currency: type === "CNY" ? "CNY" : "USD", currencyDisplay: "narrowSymbol" };
    const format = new Intl.NumberFormat(undefined, { ...price, minimumFractionDigits: 0, maximumFractionDigits: 0 });
    const value = negative ? (whole === 0n ? -0 : -whole) : whole;
    const parts = format.formatToParts(value);
    if (fraction) {
      const decimal = new Intl.NumberFormat().formatToParts(0.1).find(part => part.type === "decimal").value;
      const finalDigit = parts.map(part => part.type).lastIndexOf("integer");
      const localized = Number(fraction).toLocaleString(undefined, { useGrouping: false, minimumIntegerDigits: fraction.length });
      parts.splice(finalDigit + 1, 0, { value: decimal + localized });
    }
    const formatted = parts.map(part => part.value).join("");
    return type === "CUSTOM" ? `${display.custom_currency_symbol} ${formatted}` : formatted;
  }

  function quotaValue(raw, display, css, log = false) {
    const value = node("span", css, display ? formatQuota(raw, display, log) : number(raw));
    if (integer(raw) !== null) value.title = t("Raw quota") + " · " + number(raw);
    return value;
  }
  const card = (title) => {
    const section = node("section", "bt-offer-card");
    section.append(node("h3", "", title));
    return section;
  };
  const notice = (message) => {
    const n = node("div", "bt-alert", message);
    n.setAttribute("role", "status");
    return n;
  };
  const issue = (err) => {
    switch (err?.code || err) {
      case "ACCOUNT_CHANGED": return t("Account changed. Reopen the account page.");
      case "DISPLAY_UNAVAILABLE": return t("Refresh to load currency settings before buying.");
      case "PLAN_CHANGED": return t("The plan changed. Review the latest terms before confirming.");
      case "PLAN_LIMIT": return t("Purchase limit reached.");
      case "BALANCE_LOW": return t("Insufficient wallet balance.");
      case "PAYMENT_DISABLED": return t("Payments and redemptions are unavailable.");
      case "PAYMENT_BUSY": return t("A transaction is pending or requests are too frequent.");
      case "AUTH_REQUIRED": return t("Authentication required");
      default: return t("Could not load account data. Try again.");
    }
  };
  async function request(path, method = "GET", body) {
    const response = await fetch("/api/bittunnel/" + path, {
      method, cache: "no-store",
      ...(body === undefined ? {} : { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }),
    });
    if (response.status === 204) return;
    const data = await response.json().catch(() => null);
    if (!response.ok || data === null) throw Object.assign(new Error("BitTunnel request failed"), { code: data?.code });
    return data;
  }
  let dialog;
  function closeModal() {
    dialog?.close();
    dialog?.remove();
    dialog = null;
  }
  const currentTrade = (box, id) => dialog?.open && dialog.contains(box) && accountID() === id;
  let accountID, refresh;
  function tradeSheet(title, wide = false) {
    if (!dialog) {
      dialog = node("dialog", "bt-checkout");
      document.body.append(dialog);
      dialog.oncancel = e => {
        e.preventDefault();
        if (!dialog.querySelector('[aria-busy="true"]')) closeModal();
      };
    }
    const box = node("div", "bt-form");
    return { box, open() {
      dialog.classList.toggle("wide", wide);
      dialog.setAttribute("aria-label", title);
      dialog.replaceChildren(node("h2", "", title), box);
      if (!dialog.open) dialog.showModal();
      dialog.scrollTop = 0;
      dialog.querySelector("input,button:not(:disabled)")?.focus({ preventScroll: true });
    } };
  }
  const redeemLabel = () => t("Redeem code");
  const buyLabel = () => t("Buy a plan");
  const done = () => btn(t("Done"), closeModal);
  const cancel = () => btn(t("Cancel"), closeModal);
  function tradeRow(label, value) {
    const row = node("div", "bt-trade-row");
    row.append(node("span", "bt-muted", label), typeof value === "string" ? node("strong", "", value) : value);
    return row;
  }

  function redeem(data, selected) {
    const { box, open } = tradeSheet(redeemLabel());
    const input = node("input", "bt-control");
    input.autocomplete = "off";
    input.spellcheck = false;
    input.placeholder = t("Enter a redemption code");
    const label = node("label", "", t("Redemption code"));
    label.append(input);
    const submit = btn(t("Confirm redemption"), () => {
      const key = input.value.trim();
      if (!key) return;
      input.value = "";
      void transact(box, data, { key }, selected);
    }, true);
    submit.disabled = true;
    input.oninput = () => { submit.disabled = !input.value.trim(); };
    box.append(tradeRow(t("Account"), data.username),
      tradeRow(t("Wallet balance"), quotaValue(data.wallet.quota_raw, data.quota_display)), label,
      node("p", "bt-muted", t("The credit will be added to this account’s wallet.")), controls(cancel(), submit));
    open();
    input.focus();
  }

  function term(p) {
    const n = p.duration_unit === "custom" ? p.custom_seconds : p.duration_value;

    const unit = p.duration_unit === "custom" ? "second" : p.duration_unit;
    return new Intl.NumberFormat(document.documentElement.lang || undefined, { style: "unit", unit, unitDisplay: "long" }).format(n);
  }

  function showOffer(p, display) {
    const item = card(p.title);
    item.classList.add("bt-offer");
    if (p.subtitle) item.append(node("p", "bt-muted", p.subtitle));
    const reset = { daily: t("Daily"), weekly: t("Weekly"), monthly: t("Monthly"),
      custom: t("Every {n} seconds").replace("{n}", number(p.quota_reset_custom_seconds)) };
    item.append(p.cost_raw === "0" ? node("strong", "bt-value", t("Free")) : quotaValue(p.cost_raw, display, "bt-value"),
      tradeRow(t("Duration"), term(p)),
      tradeRow(t("Quota"), p.amount_raw === "0" ? t("Unlimited") : quotaValue(p.amount_raw, display)),
      tradeRow(t("Reset"), reset[p.quota_reset_period] || t("Never")));
    if (p.max_purchase_per_user) item.append(tradeRow(t("Purchases / limit"), `${number(p.purchased)} / ${number(p.max_purchase_per_user)}`));
    if (p.upgrade_group) item.append(tradeRow(t("Upgraded group"), p.upgrade_group));
    if (p.downgrade_group) item.append(tradeRow(t("Group on expiry"), p.downgrade_group));
    if (p.allow_wallet_overflow === false) item.append(node("p", "bt-muted", t("No wallet fallback after quota runs out.")));
    return item;
  }

  async function browse(data, selected) {
    const { box, open } = tradeSheet(buyLabel(), true);
    box.append(notice(t("Loading plans…")), cancel());
    open();
    let catalog;
    try { catalog = await request("subscription/plans"); }
    catch (e) {
      if (currentTrade(box, data.user_id)) box.replaceChildren(notice(issue(e)), controls(cancel(), btn(t("Retry"), () => browse(data, selected))));
      return;
    }
    if (!currentTrade(box, data.user_id)) return;
    if (catalog.user_id !== data.user_id) return closeModal();
    const display = catalog.quota_display;
    const fresh = { ...data, quota_display: display, wallet: { quota_raw: catalog.balance_raw } };
    const grid = node("div", "bt-offers");
    box.replaceChildren(tradeRow(t("Available balance"), quotaValue(catalog.balance_raw, display)),
      controls(btn(redeemLabel(), () => redeem(fresh, selected)), done()), grid);
    if (!catalog.plans.length) grid.append(notice(t("No plans are available for wallet payment.")));
    for (const p of catalog.plans) {
      const item = showOffer(p, display);
      const left = integer(catalog.balance_raw) - integer(p.cost_raw);
      const limited = p.max_purchase_per_user > 0 && p.purchased >= p.max_purchase_per_user;
      const short = left < 0n && p.cost_raw !== "0";
      if (short && !limited) item.append(tradeRow(t("Shortfall"), quotaValue(-left, display)));
      const action = btn(limited ? t("Limit reached") : short ? redeemLabel() : t("Buy with balance"),
        () => short ? redeem(fresh, p.id) : confirmPlan(fresh, p, left), !limited);
      action.disabled = limited;
      item.append(action);
      grid.append(item);
      if (selected === p.id) {
        item.classList.add("bt-selected");
        dialog.scrollTop = Math.max(0, item.offsetTop - 16);
      }
    }
  }

  function confirmPlan(data, p, left) {
    const { box, open } = tradeSheet(t("Confirm purchase"));
    const value = raw => quotaValue(raw, data.quota_display, "", true);
    box.append(tradeRow(t("Account"), data.username), showOffer(p, data.quota_display),
      tradeRow(t("Wallet balance"), value(data.wallet.quota_raw)),
      tradeRow(t("Wallet payment"), value(p.cost_raw)),
      tradeRow(t("Estimated balance"), value(left)),
      controls(btn(t("Back"), () => browse(data, p.id)),
        btn(t("Confirm payment"), () => transact(box, data, { plan_id: p.id, snapshot: p.snapshot }, p.id), true)));
    open();
  }

  async function transact(box, data, payload, selected) {
    if (!currentTrade(box, data.user_id) || box.ariaBusy === "true") return;
    box.ariaBusy = "true";
    box.replaceChildren(notice(t("Processing…")));
    const buying = !!payload.plan_id;
    let result, unknown = false;
    try {
      result = await request(buying ? "subscription/purchase" : "wallet/redeem", "POST", { user_id: data.user_id, ...payload });
      unknown = buying ? result !== undefined : !(integer(result?.amount_raw) > 0n);
    } catch (e) {
      unknown = !e.code || e.code === "PAYMENT_UNKNOWN";
      if (!unknown) {
        if (!currentTrade(box, data.user_id)) return;
        box.ariaBusy = "false";
        const message = e.code === "PAYMENT_REJECTED" ? (buying ? t("Purchase declined. Check availability and balance.") : t("Redemption failed. Check the code or contact support.")) : issue(e);
        box.replaceChildren(notice(message), controls(done()));
        if (!["ACCOUNT_CHANGED", "PAYMENT_DISABLED", "AUTH_REQUIRED", "PAYMENT_BUSY"].includes(e.code)) {
          box.lastChild.append(btn(buying ? buyLabel() : redeemLabel(), () => buying ? browse(data, selected) : redeem(data, selected)));
        }
        return;
      }
    }
    if (!currentTrade(box, data.user_id)) return;
    box.replaceChildren(notice(unknown ? t("Result pending. Checking your balance…") : t("Success. Refreshing your account…")));
    const updated = await refresh().catch(() => null);
    if (!currentTrade(box, data.user_id)) return;
    if (updated && updated.account?.userID !== data.user_id) return closeModal();
    box.ariaBusy = "false";
    const fresh = updated?.account?.userID === data.user_id ? walletData(updated) : null;
    const display = fresh?.quota_display || data.quota_display;
    const title = unknown ? t("Result pending. Check your wallet and subscriptions before trying again.") :
      buying ? t("Subscription activated") : t("Code redeemed");
    box.replaceChildren(notice(title));
    if (!unknown && !buying) box.append(tradeRow(t("Credited"), display ? quotaValue(result.amount_raw, display, "", true) : number(result.amount_raw)));
    if (fresh) box.append(tradeRow(t("Wallet balance"), quotaValue(fresh.wallet.quota_raw, display)));
    if (!fresh || fresh.plans_stale) box.append(notice(t("Account refresh incomplete. Refresh to check your benefits.")));
    if (buying && !unknown && (fresh || data).billing_preference === "wallet_only") box.append(notice(t("Billing is wallet only. Change billing preferences on the site to use the plan.")));
    const actions = controls(done());
    if (!unknown && !buying) actions.append(btn(buyLabel(), () => browse(fresh || data, selected), true));
    box.append(actions);
  }

  function walletData(overview) {
    const { account, wallet, site } = overview;
    return { user_id: account.userID, username: account.username, billing_preference: overview.billing_preference,
      wallet: { quota_raw: wallet.quota_raw ?? String(wallet.rawQuota) }, quota_display: site?.quota_display,
      plans_stale: overview.plans_stale };
  }

  window.btWallet = {
    close: closeModal,
    format: formatQuota,
    attach(overview, getID, reload) {
      if (accountID && accountID() !== overview.account.userID) closeModal();
      accountID = getID;
      refresh = reload;
      const data = walletData(overview);
      return {
        redeem: btn(redeemLabel(), () => redeem(data)),
        plans: btn(overview.plans?.length ? buyLabel() : t("Browse plans"), () => browse(data), true),
      };
    },
  };
})();
