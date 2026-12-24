const {chromium}=require('playwright-core');
const assert=require('node:assert/strict');
(async()=>{
 const browser=await chromium.launch();
 try{
  const page=await browser.newPage();
  page.setDefaultTimeout(6000);
  await page.goto(process.env.TEST_URL+'/admin');
  await page.fill('#access',process.env.FIXTURE);
  await page.click('form button');
  await page.waitForSelector('#details meter');
  assert.equal(await page.inputValue('#section'),'monthly');
  assert.equal(await page.locator('#section option:not([hidden])').count(),5);
  await page.selectOption('#section','growth');
  await page.waitForSelector('#details figure svg');
  assert.equal(await page.locator('#details rect').count(),12);
  for(const selector of ['.stats','#failures','#users','#coupon','#create-role']){
   assert.equal(await page.isVisible(selector),false);
  }
  await page.click('#lock');
  assert.equal(await page.textContent('#details'),'');
  console.log('Read-only report operator passed');
 }finally{await browser.close()}
})().catch(()=>{console.error('Report operator test failed');process.exitCode=1});
