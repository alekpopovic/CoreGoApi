import {checkConsoleAndSeats} from './operator.ts';
import assert from 'node:assert/strict';
import DefaultApi from '../../tmp/sdk/javascript/src/api/DefaultApi.js';
import ApiClient from '../../tmp/sdk/javascript/src/ApiClient.js';
import {api} from '../../tmp/client/client.ts';

async function main(){
  const client=new ApiClient();
  client.basePath=process.env.FIXTURE_URL;
  client.authentications.Bearer.accessToken='fixture';
  const js=new DefaultApi(client);
  const org={organization:17},auth={...org,xMFACode:'fixture'},plan={plan:'enterprise_annual',seats:3};
  const invoke=(method,...args)=>new Promise((resolve,reject)=>js[method](...args,(err,data)=>err?reject(err):resolve(data)));
  assert.ok((await invoke('sandboxCheckout',{...org,sandboxCheckoutRequest:plan})).checkout_url);
  const response=await new Promise((resolve,reject)=>{
    js.getSubscription({organization:17},(error,data)=>error?reject(error):resolve(data));
  });
  assert.equal(response.subscription.seats,3);
  assert.equal(response.subscription.tier,'business');
  await invoke('previewPlan',plan,org);
  assert.equal((await invoke('changeSubscription',{...auth,changeSubscriptionRequest:plan})).change,'submitted');
  const schedule={...plan,effective_at:new Date('2030-06-15T14:30:00Z')};
  assert.equal((await invoke('changeSubscription',{...auth,changeSubscriptionRequest:schedule})).change,'scheduled');
  await invoke('configureSeatSync',17,{enabled:false},auth);
  for(const method of ['deletePlanSchedule','pauseSubscription','resumeSubscription','cancelSubscription','uncancelSubscription'])await invoke(method,auth);
  for(const method of ['listPlanChanges','subscriptionHistory','payments','portal'])await invoke(method,org);
  const ts=api(client.basePath,'fixture');
  const {data}=await ts.GET('/v1/me/subscription',{params:{query:{organization:17}}});
  assert.equal(data.subscription.seats,3);
  assert.equal(data.subscription.auto_seats,true);
  await checkConsoleAndSeats(client.basePath);
}
main().catch(e=>{console.error(e.message);process.exitCode=1});
