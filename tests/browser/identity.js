// Output goes directly to the Go test process. Never log redirect URLs or authorization codes.
const {chromium} = require('playwright-core');
const fs = require('node:fs');
(async () => {
 const browser=await chromium.launch({args:['--no-proxy-server']});
 try {
  const page=await browser.newPage();
  const cdp=await page.context().newCDPSession(page);
  await cdp.send('Fetch.enable',{patterns:[{urlPattern:'http://localhost:4000/auth/callback*'}]});
  const callback = new Promise(resolve=>cdp.on('Fetch.requestPaused',async ({requestId,request})=>{
   const url=new URL(request.url);
   await cdp.send('Fetch.fulfillRequest',{requestId,responseCode:200,body:''});
   if(url.origin!=='http://localhost:4000'||url.pathname!=='/auth/callback')return;
   resolve({state:url.searchParams.get('state'),code:url.searchParams.get('code')});
  }));
  await page.goto(process.env.AUTH_URL);
  await page.locator('#username').fill(process.env.REALM);
  await page.locator('#password').fill(fs.readFileSync('tmp/identity/password','utf8'));
  await page.locator('#kc-login').click();
  const review=page.locator('form:has(#firstName)');
  if(await Promise.race([callback.then(()=>false),review.waitFor({timeout:9000}).then(()=>true)])){
   for (const [field,text] of Object.entries({firstName:'Local',lastName:'Demo',email:process.env.REALM+'@example.org'})){
    const input=page.locator('#'+field);
    if(await input.isEditable({timeout:2000}).catch(()=>false))await input.fill(text);
   }
   await review.locator('[type=submit]').first().click();
  }
  const result=await Promise.race([callback,new Promise(resolve=>{
    const timer=setTimeout(()=>resolve(null),6000);timer.unref();
  })]);
  if(!result?.code)throw Error('Provider login failed at '+await page.title());
  process.stdout.write(JSON.stringify(result));
 } finally {await browser.close()}
})().catch(()=>{console.error('Identity browser check failed');process.exitCode=1});
