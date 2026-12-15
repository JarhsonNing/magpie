// End-to-end UI regression for BitTunnel's mandatory login gate, sidebar
// account bar, and card-based Home dashboard (wallet, plans, usage breakdown,
// model filter linkage, and expandable request logs) across Chromium & WebKit.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");

function makeServer(lang, shell = false) {
  let signedIn = shell;
  const transactions = [];
  let balance = 12500000;
  const display = { quota_display_type: "USD", quota_per_unit: 500000 };
  const logQueries = [];
  const authObj = () => ({
    required: true,
    signedIn,
    baseURL: "https://model.bittunnel.cc",
    ...(signedIn ? { userID: 42, username: "alice", displayName: "Alice Chen", group: "vip" } : {}),
  });

  const allLogs = [
    {
      id: 901,
      createdAt: Math.floor(Date.now() / 1000) - 60,
      model: "claude-sonnet-4-5",
      tokenName: "magpie",
      stream: true,
      promptTokens: 1400,
      completionTokens: 380,
      cacheTokens: 900,
      totalTokens: 1780,
      quotaRaw: 25000,
      costUSD: 0.05,
      useTimeSec: 3,
      firstTokenMs: 410,
      billingSource: "plan",
      group: "vip",
      modelRatio: 1.5,
      completionRatio: 5,
      groupRatio: 0.8,
      ip: "127.0.0.1",
    },
    {
      id: 902,
      createdAt: Math.floor(Date.now() / 1000) - 180,
      model: "gpt-5.4",
      tokenName: "magpie",
      stream: false,
      promptTokens: 800,
      completionTokens: 200,
      cacheTokens: 0,
      totalTokens: 1000,
      quotaRaw: 10000,
      costUSD: 0.02,
      useTimeSec: 2,
      firstTokenMs: 0,
      billingSource: "wallet",
      group: "vip",
      modelRatio: 1.0,
      completionRatio: 4,
      groupRatio: 1.0,
      ip: "127.0.0.1",
    },
  ];

  const handler = async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const json = (data, status = 200) => route.fulfill({ status, json: data });

    if (url.pathname === "/boot.js") {
      const boot = { lang, theme: "light", web: false, btAuth: authObj() };
      const pre = !signedIn ? 'document.documentElement.dataset.btLocked="1";\n' : "";
      return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = ${JSON.stringify(boot)};\n${pre}` });
    }
    if (url.pathname === "/wails/runtime.js") {
      return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    }
    if (url.pathname === "/api/bittunnel/auth") return json(authObj());
    if (url.pathname === "/api/bittunnel/login") {
      const body = JSON.parse(req.postData() || "{}");
      if (body.username !== "alice" || body.password !== "secret123") {
        return json({ error: "用户名或密码错误" }, 400);
      }
      signedIn = true;
      return json(authObj());
    }
    if (url.pathname === "/api/bittunnel/logout") {
      signedIn = false;
      return json(authObj());
    }
    if (url.pathname === "/api/bittunnel/subscription/plans") return json({ user_id: 42, quota_display: display, balance_raw: String(balance), plans: [
      { id: 9, title: "Monthly", duration_unit: "month", duration_value: 1, amount_raw: "0", cost_raw: "15000000", quota_reset_period: "daily", snapshot: "a".repeat(64) },
      { id: 10, title: "Trial", duration_unit: "custom", custom_seconds: 3600, amount_raw: "500000", cost_raw: "0", max_purchase_per_user: 1, purchased: 1 },
    ] });
    if (url.pathname === "/api/bittunnel/wallet/redeem") {
      transactions.push(req.postDataJSON());
      balance += 5000000;
      return json({ amount_raw: "5000000" });
    }
    if (url.pathname === "/api/bittunnel/subscription/purchase") {
      transactions.push(req.postDataJSON());
      balance -= 15000000;
      return route.fulfill({ status: 204 });
    }
    if (url.pathname === "/api/bittunnel/overview") {
      if (!signedIn) return json({ error: "unauthorized" }, 401);
      const period = url.searchParams.get("period") || "7d";
      return json({
        account: { userID: 42, username: "alice", displayName: "Alice Chen", group: "vip", baseURL: "https://model.bittunnel.cc" },
        site: { quota_display: display, systemName: "BitTunnel", quotaPerUnit: 500000, displayInCurrency: true, usdExchangeRate: 7.2 },
        wallet: { quota_raw: String(balance), balanceUSD: balance / 500000, usedUSD: 7.5, affBalanceUSD: 2.0, rawQuota: 12500000, rawUsedQuota: 3750000, requestCount: 128 },
        plans: shell && transactions.length < 2 ? [] : [
          {
            id: 7,
            name: "Pro 编程月卡",
            status: "active",
            totalUSD: 50.0,
            usedUSD: 10.0,
            remainingUSD: 40.0,
            percentLeft: 80.0,
            expiresAt: Math.floor(Date.now() / 1000) + 86400 * 15,
          },
        ],
        usage: {
          period,
          totalUSD: 5.25,
          totalTokens: 225000,
          totalCalls: 55,
          rpm: 3,
          tpm: 8400,
          series: [
            { label: "11-28", timestamp: 1700000000, costUSD: 2.0, tokens: 95000, calls: 20 },
            { label: "11-29", timestamp: 1700086400, costUSD: 3.25, tokens: 130000, calls: 35 },
          ],
          models: [
            { model: "claude-sonnet-4-5", calls: 40, tokens: 180000, costUSD: 4.2, share: 80.0 },
            { model: "gpt-5.4", calls: 15, tokens: 45000, costUSD: 1.05, share: 20.0 },
          ],
        },
      });
    }
    if (url.pathname === "/api/bittunnel/logs") {
      if (!signedIn) return json({ error: "unauthorized" }, 401);
      const model = url.searchParams.get("model") || "";
      logQueries.push(model);
      const filtered = model ? allLogs.filter((x) => x.model === model) : allLogs;
      return json({ items: filtered, total: filtered.length, page: 1, pageSize: 20 });
    }
    if (url.pathname === "/api/state") {
      return json({ agents: [], profiles: [], settings: { lang, theme: "light", currency: "usd" }, fx: { rate: 7.2 } });
    }
    if (url.pathname === "/api/providers") {
      return json({
        providers: [
          { id: "bittunnel", name: "BitTunnel", icon: "bittunnel-color", host: "model.bittunnel.cc", chat: "https://model.bittunnel.cc/v1", models: [] },
        ],
        presets: [],
        excluded: [],
        gateway: { running: true, window: true, url: "http://127.0.0.1:3425" },
      });
    }
    if (url.pathname === "/api/groups") return json({ groups: [] });
    if (url.pathname === "/api/usage/quotas") return json([]);
    if (url.pathname === "/api/window/fit") return route.fulfill({ status: 204 });
    if (url.pathname.startsWith("/api/")) return json({});

    const file = path.join(assets, url.pathname === "/" ? (shell ? "bittunnel/shell.html" : "index.html") : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };

  return { handler, logQueries, transactions };
}

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  for (const lang of ["zh", "en"]) {
    test(`${engine} (${lang}): BitTunnel login gate, Home dashboard cards, model filter linkage, and logout`, async (t) => {
      const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
      t.after(() => browser.close());

      const context = await browser.newContext({ viewport: { width: 1120, height: 820 }, reducedMotion: "reduce" });
      const page = await context.newPage();
      page.setDefaultTimeout(5000);
      const errors = [];
      page.on("pageerror", (e) => errors.push(e.message));

      const srv = makeServer(lang);
      await page.route("**/*", srv.handler);
      await page.goto("http://magpie.test/");

      // 1. Locked before login: main nav hidden, login card visible
      await page.locator("#btAuthGate").waitFor({ state: "visible" });
      assert.equal(await page.evaluate(() => document.documentElement.dataset.btLocked), "1");
      assert.equal(await page.locator("#side").isVisible(), false);
      if (process.env.ARTIFACT_DIR && lang === "zh" && engine === "chromium") {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, "bittunnel-login-zh.png") });
      }

      // 2. Bad password shows error message
      await page.locator("#btLoginUser").fill("alice");
      await page.locator("#btLoginPass").fill("wrong");
      await page.locator("#btAuthGate button.bt-submit").click();
      await page.locator("#btLoginError").waitFor({ state: "visible" });
      assert.match(await page.locator("#btLoginError").textContent(), /用户名或密码错误/);

      // 3. Valid credentials unlock onto Home dashboard (#view-home)
      await page.locator("#btLoginPass").fill("secret123");
      await page.locator("#btAuthGate button.bt-submit").click();
      await page.locator("#view-home:not([hidden]) .bt-wallet-card").waitFor({ state: "visible" });
      assert.equal(await page.evaluate(() => document.documentElement.dataset.btLocked), undefined);

      // 4. Verify Wallet Card & USD -> CNY currency toggle
      assert.match(await page.locator(".bt-wallet-card .bt-hero-val").textContent(), /\$25\.00/);
      await page.locator(".bt-wallet-card .bt-cur-btn").click();
      assert.match(await page.locator(".bt-wallet-card .bt-hero-val").textContent(), /¥180\.00/);

      // 5. Verify Plan Allowance Card
      assert.match(await page.locator(".bt-plan-card .bt-plan-name").textContent(), /Pro 编程月卡/);
      assert.match(await page.locator(".bt-plan-card .bt-meter-pct").textContent(), /80\.0%/);

      await page.locator(".bt-plan-card button.bt-act-link").click();
      await page.locator("dialog.bt-checkout").getByText("Monthly").waitFor();
      await page.keyboard.press("Escape");

      // 6. Verify Model Breakdown click filters Request Detail Logs below
      assert.equal(await page.locator(".bt-logs-card tbody tr.bt-log-row").count(), 2);
      await page.locator(".bt-models-card .bt-model-row").first().click();
      await page.waitForFunction(() => document.querySelectorAll(".bt-logs-card tbody tr.bt-log-row").length === 1);
      assert.equal(srv.logQueries.at(-1), "claude-sonnet-4-5");

      // 7. Click request row to expand billing ratio details
      await page.locator(".bt-logs-card tbody tr.bt-log-row").first().click();
      await page.locator(".bt-logs-card tbody tr.bt-log-detail").waitFor({ state: "visible" });
      assert.match(await page.locator(".bt-logs-card tbody tr.bt-log-detail").textContent(), /1\.5×/);

      if (process.env.ARTIFACT_DIR && lang === "zh" && engine === "chromium") {
        await fs.mkdir(process.env.ARTIFACT_DIR, { recursive: true });
        await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, "bittunnel-home-zh.png"), fullPage: true });
      }

      // 8. Sidebar account bar shows signed-in user & Sign out re-locks UI
      assert.ok(await page.locator("#btAccountBar").isVisible());
      await page.locator("#btAccountBar .bt-acct-out").click();
      await page.locator("#btAuthGate").waitFor({ state: "visible" });
      assert.equal(await page.evaluate(() => document.documentElement.dataset.btLocked), "1");

      assert.deepEqual(errors, []);
      await context.close();
    });
  }
}

test("BitTunnel desktop wallet redeems the shortfall and buys the selected plan", async t => {
  const browser = await chromium.launch();
  t.after(() => browser.close());
  const page = await browser.newPage({ viewport: { width: 960, height: 780 } });
  page.setDefaultTimeout(5000);
  const srv = makeServer("zh", true);
  await page.route("**/*", srv.handler);
  await page.goto("http://magpie.test/");
  const dialog = page.locator("dialog.bt-checkout");
  const action = name => dialog.getByRole("button", { name, exact: true });
  await page.getByRole("button", { name: "浏览套餐" }).click();
  await dialog.getByText("$5", { exact: true }).waitFor();
  assert.ok(await action("已达限购次数").isDisabled());
  if (process.env.ARTIFACT_DIR) await page.screenshot({ path: path.join(process.env.ARTIFACT_DIR, "wallet.png") });
  await dialog.locator(".bt-offer").filter({ hasText: "Monthly" }).getByText("兑换余额").click();
  await dialog.getByLabel("兑换码").fill("  Test-Code  ");
  await action("确认兑换").click();
  await dialog.getByText("兑换成功").waitFor();
  await dialog.getByText("$35", { exact: true }).waitFor();
  await page.setViewportSize({ width: 420, height: 660 });
  await action("购买套餐").click();
  await action("使用余额购买").click();
  assert.ok(await dialog.evaluate(d => d.scrollWidth <= d.clientWidth));
  await dialog.getByText("$5", { exact: true }).waitFor();
  await action("确认支付").click();
  await dialog.getByText("套餐已开通").waitFor();
  await action("完成").click();
  await page.locator(".wallet").getByText("$5", { exact: true }).waitFor();
  await page.getByText("Pro 编程月卡").waitFor();
  assert.deepEqual(srv.transactions, [{ user_id: 42, key: "Test-Code" }, { user_id: 42, plan_id: 9, snapshot: "a".repeat(64) }]);
});
