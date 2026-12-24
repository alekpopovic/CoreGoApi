import http from 'k6/http';
import { check } from 'k6';
import exec from 'k6/execution';

const register = __ENV.PHASE === 'register';
export const options = {
  scenarios: { accounts: { executor: 'shared-iterations', vus: 8, iterations: 32, maxDuration: '3m' } },
  thresholds: { http_req_failed: ['rate==0'], checks: ['rate==1'] },
};
export default function () {
  const id = exec.scenario.iterationInTest;
  const primary = id%2 ? 'http://first:4000' : 'http://second:4000';
  const secondary = id%2 ? 'http://second:4000' : 'http://first:4000';
  const account = {email:'member'+id+'@example.invalid',password:'local-replica-test'};
  const headers = {'Content-Type':'application/json'};
  if (register) {
    const result=http.post(primary+'/v1/users',JSON.stringify({...account,name:'Load test'}),{headers});
    check(result,{'registered':r=>r.status===201});
    return;
  }
  const login=http.post(primary+'/v1/tokens/authentication',JSON.stringify(account),{headers});
  if(!check(login,{'authenticated':r=>r.status===201}))return;
  headers.Authorization='Bearer '+login.json('authentication_token.token');
  const organization=http.post(secondary+'/v1/organizations',JSON.stringify({name:'Team '+id}),{headers});
  if(!check(organization,{'created organization on peer':r=>r.status===201}))return;
  const org=organization.json('id');
  for(let i=0;i<10;i++){
    const host=i%2?primary:secondary;
    check(http.get(host+'/v1/organizations/'+org,{headers}),{'read organization':r=>r.status===200});
    check(http.get(host+'/v1/me/subscription?organization='+org,{headers}),{'read subscription':r=>r.status===200&&r.json('subscription.status')==='active'});
    check(http.get(host+'/v1/me/usage?organization='+org,{headers}),{'seat count':r=>r.status===200&&r.json('usage.seats')===1});
  }
}
