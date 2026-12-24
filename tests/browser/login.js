const {chromium} = require('playwright-core');
const fs = require('node:fs');
(async () => {
  const fixture=new URL(process.env.LOCAL_TEST_SERVER);
  if(fixture.protocol!=='http:'||fixture.hostname!=='127.0.0.1'||!fixture.port)throw Error();
  // Browser routing skips redirect targets. Resolve the registered origin to
  // httptest for every request, including the redirect back from Keycloak.
  const browser=await chromium.launch({args:[
    '--no-proxy-server','--host-resolver-rules=MAP localhost:4000 '+fixture.host,
  ]});
  try {
    const page=await browser.newPage({viewport:{width:390,height:844}});
    page.setDefaultTimeout(12000);
    const origin='http://localhost:4000';
    await page.goto(origin+'/auth/login');
    await page.click(process.env.REALM==='corego'?'#oidc':'#saml');
    await page.fill('#username',process.env.REALM);
    await page.fill('#password',fs.readFileSync('tmp/identity/password','utf8'));
    const [callback]=await Promise.all([
      page.waitForResponse(r=>r.url().startsWith(origin+'/auth/callback?')),
      page.click('#kc-login'),
    ]);
    if(!callback.ok()||(await callback.serverAddr())?.port!==Number(fixture.port))throw Error();
    await page.click('#finish button');
    await page.waitForSelector('#logout:visible');
    if(!(await page.textContent('#message')).includes(process.env.REALM+'@example.org'))throw Error();
    if(new URL(page.url()).search)throw Error();
    await page.click('#logout');
    await page.waitForURL(origin+'/auth/login');
  } finally {await browser.close()}
})().catch(()=>{console.error('Local login UI check failed');process.exitCode=1});
