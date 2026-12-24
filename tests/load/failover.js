import http from 'k6/http';
import { check, sleep } from 'k6';
import { Counter } from 'k6/metrics';
const lost=new Counter('lost_primary');
const phase=__ENV.PHASE;
const live=phase==='failover';
export const options={vus:1,iterations:live?80:1,thresholds:{checks:['rate==1'],...(live?{lost_primary:['count>0']}:{})}};
const headers={'Content-Type':'application/json',Authorization:'Bearer '+__ENV.WRITE_SESSION};
function write(host,key){
 return http.post('http://'+host+':4000/v1/movies',JSON.stringify({title:'Recovery '+key,year:2000,genres:['drama']}),
 {headers:{...headers,'Idempotency-Key':key},timeout:'6s'});
}
let failedOver=false;
export default function(){
 if(live){
 const key='retry-'+__ITER;
 const first=failedOver?null:write('first',key);
 if(first&&first.status!==201){lost.add(1);failedOver=true}
 const peer=write('second',key);
 check(peer,{'retry reaches surviving API':r=>r.status===201&&(failedOver||first.json('movie.id')===r.json('movie.id'))});
 sleep(0.1);return;
 }
 const [service,mode]=phase.split('-');
 const reply=write('guarded',service);
 if(mode==='down'){
 check(reply,{'dependency outage is not acknowledged':r=>service==='redis'?r.status===503:[0,500,503,504].includes(r.status)});
 }else{
 const retry=write('second',service);
 check(reply,{'write recovered once':r=>r.status===201&&retry.status===201&&r.json('movie.id')===retry.json('movie.id')});
 }
}
