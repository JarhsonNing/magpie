// BitTunnel Home Dashboard registration & pre-app.js login lock interceptor.
(() => {
  if (document.documentElement.classList.contains("bt-embedded")) return;
  const btBoot = window.bootPrefs?.btAuth;
  if (!btBoot) return;

  // 1. Hold non-auth /api/* calls while the mandatory login screen is locked,
  // so start.js's initial background reads don't flash 401 errors before login.
  let unlockWaiters = [];
  window.__btReleaseFetchGate = () => {
    const list = unlockWaiters;
    unlockWaiters = [];
    for (const resolve of list) resolve();
  };

  if (btBoot.required && !btBoot.signedIn) {
    document.documentElement.dataset.btLocked = "1";
    const origFetch = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      const raw = typeof input === "string" ? input : input?.url || "";
      if (document.documentElement.dataset.btLocked === "1" && raw.includes("/api/")) {
        const allow = /\/api\/(bittunnel\/|window\/|appearance\/|fonts|page-away|omarchy|quit|open|notices)/.test(raw);
        if (!allow) {
          await new Promise((r) => unlockWaiters.push(r));
        }
      }
      return origFetch(input, init);
    };
  }

  // 2. Insert "Home" (首页) at the top of #nav before app.js binds nav handlers.
  const nav = document.getElementById("nav");
  if (nav && !nav.querySelector('button[data-view="home"]')) {
    const btn = document.createElement("button");
    btn.dataset.view = "home";
    btn.innerHTML =
      '<svg class="nav-ic" viewBox="0 0 20 20" width="16" height="16" aria-hidden="true">' +
      '<g fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round">' +
      '<rect x="3.5" y="3.5" width="5.5" height="5.5" rx="1.2"/>' +
      '<rect x="11" y="3.5" width="5.5" height="5.5" rx="1.2"/>' +
      '<rect x="3.5" y="11" width="5.5" height="5.5" rx="1.2"/>' +
      '<rect x="11" y="11" width="5.5" height="5.5" rx="1.2"/>' +
      "</g></svg><span data-t>Home</span>";
    const firstGroup = nav.querySelector(".nav-gl");
    if (firstGroup) firstGroup.after(btn);
    else nav.prepend(btn);
  }

  // 3. Register the standalone Home dashboard view with the window kernel.
  magpie.plugin("home", (ctx) => {
    ctx.slots.add("page", {
      key: "home",
      title: "Home",
      html: '<div class="bt-home" id="btHomeRoot"></div>',
      open: () => window.__btHome?.open?.(),
      refresh: () => window.__btHome?.refresh?.(),
      reload: () => window.__btHome?.reload?.(),
      costs: () => window.__btHome?.paint?.(),
      relang: () => window.__btHome?.paint?.(),
    });
  });
})();
