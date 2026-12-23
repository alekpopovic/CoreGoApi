import http from 'k6/http';
import { check, sleep } from 'k6';

const profiles = {
  smoke: { vus: 1, duration: '10s' },
  load: { vus: 10, duration: '2m' },
  stress: { stages: [{duration:'1m',target:25},{duration:'2m',target:80},{duration:'30s',target:0}] },
  soak: { vus: 5, duration: '1h' },
};
const base = __ENV.URL || 'http://127.0.0.1:4000';
const profile = profiles[__ENV.PROFILE || 'smoke'];
if (!profile) throw Error('Unknown profile');
export const options = {
  ...profile,
  thresholds: { http_req_failed: ['rate<0.01'], http_req_duration: ['p(95)<500','p(99)<1000'], checks: ['rate>0.99'] }
};
export default function () {
  const res = __ENV.ACCESS_TOKEN ?
    http.get(base+'/v1/movies?cursor=true&page_size=10',{headers:{Authorization:'Bearer '+__ENV.ACCESS_TOKEN}}) :
    http.get(base+'/v1/healthcheck');
  check(res, { 'successful response': r => r.status === 200 });
  sleep(0.6);
}
