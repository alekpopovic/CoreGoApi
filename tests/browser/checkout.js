// Optional browser step for make paddle-tunnel with a sandbox trial transaction.
// Never fall back to a live environment. The token and transaction stay in memory.
const {chromium} = require('playwright-core');
const http = require('node:http');

async function checkout(){
  const token=process.env.PADDLE_TEST_CLIENT_TOKEN;
  const transactionId=process.env.PADDLE_TEST_TRANSACTION;
  if(!token?.startsWith('test_')||!/^txn_[a-z0-9]+$/.test(transactionId))throw Error();
  const browser=await chromium.launch();
  const server=http.createServer((_,response)=>{
    response.setHeader('Content-Type','text/html');
    response.end('<!doctype html><title>CoreGoApi Sandbox</title><script src="https://cdn.paddle.com/paddle/v2/paddle.js"></script>');
  });
  try{
    await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
    const page=await browser.newPage({viewport:{width:1310,height:920}});
    await page.goto('http://127.0.0.1:'+server.address().port);
    await page.evaluate(({token,transactionId})=>{
      Paddle.Environment.set('sandbox');
      Paddle.Initialize({token,eventCallback:e=>{if(e.name==='checkout.completed')window.paid=true}});
      Paddle.Checkout.open({transactionId,settings:{locale:'en',displayMode:'overlay',theme:'light'}});
    },{token,transactionId});
    const frame=page.frameLocator('iframe[src^="https://sandbox-buy.paddle.com/"]').first();
    await frame.locator('#email').fill('corego-local-checkout@example.com');
    await frame.locator('#countryCode').selectOption('US');
    await frame.locator('input[autocomplete="postal-code"],input[name=postalCode],input[name=postcode]').first().fill('10001');
    await frame.getByRole('button',{name:'Continue',exact:true}).click();
    // Paddle's published no-3DS sandbox fixture.
    const fields={cardNumber:'4242'.repeat(4),cardHolder:'Sandbox Demo',expiry:'12'+String(new Date().getFullYear()+4).slice(-2),cvv:'100'};
    for(const [field,value] of Object.entries(fields))await frame.locator('#'+field).pressSequentially(value,{delay:20});
    await frame.getByRole('button',{name:'Start your free trial',exact:true}).click();
    await page.waitForFunction(()=>window.paid===true);
    console.log('Sandbox checkout completed');
  }finally{server.close();await browser.close()}
}
checkout().catch(()=>{console.error('Sandbox trial checkout failed');process.exitCode=1});
