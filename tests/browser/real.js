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
    await p.getByRole('button',{name:'Account activity'}).first().click();
    await p.waitForSelector('#users .record:visible');
    for (const section of [
      "health","growth","review",
      "configuration",
      "security",
      "deliveries",
      "coupons",
      "monthly",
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
    await p.selectOption("#section","organizations");
    await p.waitForSelector("#next:visible");
    await p.getByRole('button',{name:'Resource usage'}).first().click();
    await p.waitForSelector('#details .record meter');
    const delayed="**/console/organizations?after=50&*";
    await p.route(delayed,async route=>{await new Promise(r=>setTimeout(r,400));await route.continue()});
    await p.click('#export');
    await p.waitForSelector('#cancel-export:visible');
    await p.click('#cancel-export');
    await p.waitForSelector('#export-status',{state:'hidden'});
    await p.unrouteAll({behavior:"wait"});
    const all=p.waitForEvent("download");
    await p.click("#export");
    const orgCSV=require("node:fs").readFileSync(await (await all).path(),"utf8");
    assert.equal(orgCSV.split("\r\n").length,74);
    await p.selectOption("#section","monthly");
    await p.waitForSelector("#details meter");
    await p.waitForSelector("#details figure svg");
    assert.equal(await p.locator("#details figure").count(),2);
    await p.fill("#find","usd");
    const loaded=p.waitForResponse(r=>r.url().includes("q=usd"));
    await p.click("#apply");
    assert.equal((await loaded).status(),200);
    p.once('dialog',d=>d.accept('Monthly USD'));
    await p.click('#save');
    await p.waitForSelector('#saved option[value="Monthly USD"]',{state:'attached'});
    await p.fill('#find','EUR');
    const restored=p.waitForResponse(r=>r.url().includes("q=usd"));
    await p.selectOption('#saved','Monthly USD');
    await restored;
    assert.equal(await p.inputValue('#find'),'usd');
    await p.waitForSelector('#export:visible');
    const download=p.waitForEvent("download");
    await p.click("#export");
    const csv=require("node:fs").readFileSync(await (await download).path(),"utf8");
    assert.ok(csv.includes("net_minor") && csv.includes("USD") && !csv.includes("EUR"));
    assert.ok(await p.evaluate(()=>csvCell(" =1+1").includes("' =1+1")));
    await p.click("#language");
    await p.locator("#panel h1").filter({hasText:"Pregled"}).waitFor();
    assert.equal(await p.getAttribute("html","lang"),"sr-Latn");
    await p.locator("#details .row").filter({hasText:"bruto"}).first().waitFor();
    assert.equal(await p.getAttribute("#section","aria-label"),"Odeljak");
    assert.ok((await p.textContent("#failures")).includes("greška pri slanju"));
    await p.click("#language");
    await p.waitForSelector("text=Overview");
    await p.click("#failures button");
    await p.waitForSelector("text=No failed deliveries");
    await p.click("#lock");
    assert.equal(await p.textContent("#users"), "");
    console.log("Dashboard browser, real API and retry passed");
  } finally {
    await browser.close();
  }
})().catch((error) => {
  console.error("UI check failed", error.name, String(error.stack).match(/real.js:\d+/i)?.[0]);
  process.exit(1);
});
