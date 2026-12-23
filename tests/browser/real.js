const { chromium } = require("playwright-core"),
  assert = require("node:assert");
(async () => {
  const browser = await chromium.launch();
  try {
    const p = await browser.newPage({ viewport: { width: 390, height: 844 } });
    p.setDefaultTimeout(6000);
    await p.goto(process.env.TEST_URL + "/admin");
    await p.fill("#access", process.env.FIXTURE);
    await p.click("form button");
    await p.waitForSelector("#panel");
    assert.equal(await p.textContent("#accounts"), "1");
    await p.waitForSelector("#details meter");
    for (const section of [
      "endpoints",
      "keys",
      "sessions",
      "permissions",
      "queue",
      "webhooks",
      "recurring",
      "refunds",
      "churn",
      "errors",
      "roles",
      "features",
      "subscriptions",
      "plans",
      "audit",
      "organizations",
      "revenue",
    ]) {
      const loaded = p.waitForResponse((r) =>
        r.url().includes("/console/" + section + "?"),
      );
      await p.selectOption("#section", section);
      assert.equal((await loaded).status(), 200);
    }
    await p.click("#failures button");
    await p.waitForSelector("text=No failed deliveries");
    await p.click("#lock");
    assert.equal(await p.textContent("#users"), "");
    console.log("Dashboard browser, real API and retry passed");
  } finally {
    await browser.close();
  }
})().catch(() => {
  console.error("UI check failed");
  process.exit(1);
});
