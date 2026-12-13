import { check, sleep } from 'k6';
import http from 'k6/http';
import { assertLocalLoadTarget } from './lib/guard.js';

export const options = {
  vus: 1,
  duration: '15s',
  thresholds: {
    http_req_failed: ['rate<0.01'],
  },
};

export default function () {
  const baseUrl = assertLocalLoadTarget();
  const health = http.get(`${baseUrl}/healthz`);
  check(health, { 'healthz 200': (r) => r.status === 200 });

  const ready = http.get(`${baseUrl}/readyz`);
  check(ready, { 'readyz 200': (r) => r.status === 200 });

  sleep(0.5);
}
