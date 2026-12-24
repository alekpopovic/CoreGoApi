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
  const response=await new Promise((resolve,reject)=>{
    js.getSubscription({organization:17},(error,data)=>error?reject(error):resolve(data));
  });
  assert.equal(response.subscription.seats,3);
  assert.equal(response.subscription.tier,'business');
  const ts=api(client.basePath,'fixture');
  const {data}=await ts.GET('/v1/me/subscription',{params:{query:{organization:17}}});
  assert.equal(data.subscription.seats,3);
  assert.equal(data.subscription.auto_seats,true);
  await checkConsoleAndSeats(client.basePath);
}
main().catch(e=>{console.error(e.message);process.exitCode=1});
