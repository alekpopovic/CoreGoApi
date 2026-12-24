const {chromium} = require('playwright-core');
const fs = require('node:fs');
(async () => {
  const browser=await chromium.launch({args:['--no-proxy-server']});
  try {
    const page=await browser.newPage({viewport:{width:390,height:844}});
    page.setDefaultTimeout(12000);
    const origin='http://localhost:4000';
    await page.route(origin+'/**',async route=>{
      const u=new URL(route.request().url());
      const response=await route.fetch({url:process.env.LOCAL_TEST_SERVER+u.pathname+u.search});
      await route.fulfill({response});
    });
    await page.goto(origin+'/auth/login');
    await page.click(process.env.REALM==='corego'?'#oidc':'#saml');
    await page.fill('#username',process.env.REALM);
    await page.fill('#password',fs.readFileSync('tmp/identity/password','utf8'));
    await page.click('#kc-login');
    await page.click('#finish button');
    await page.waitForSelector('#logout:visible');
    if(!(await page.textContent('#message')).includes(process.env.REALM+'@example.org'))throw Error();
    if(new URL(page.url()).search)throw Error();
    await page.click('#logout');
    await page.waitForURL(origin+'/auth/login');
  } finally {await browser.close()}
})().catch(()=>{console.error('Local login UI check failed');process.exitCode=1});
