import { check } from 'k6';
import http from 'k6/http';
import { Counter } from 'k6/metrics';
import { assertLocalLoadTarget } from './lib/guard.js';

const unexpectedErrors = new Counter('unexpected_http_errors');
const acceptedCount = new Counter('accepted_debits');
const rejected402 = new Counter('insufficient_credits_402');

export const options = {
  scenarios: {
    credit_contention: {
      executor: 'per-vu-iterations',
      vus: 20,
      iterations: 1,
      maxDuration: '30s',
    },
  },
};

export function setup() {
  const baseUrl = assertLocalLoadTarget();
  const email = `k6-race-${Date.now()}@gmail.com`;
  const reg = http.post(
    `${baseUrl}/api/v1/auth/register`,
    JSON.stringify({ email, password: 'k6-test-password-123', turnstileToken: 'test-token' }),
    { headers: { 'Content-Type': 'application/json', Origin: 'http://localhost:5173' } },
  );
  check(reg, { 'register 201': (r) => r.status === 201 });
  return { baseUrl, cookie: reg.headers['Set-Cookie'], resumeId: __ENV.TEST_RESUME_ID || '' };
}

export default function (data) {
  if (!data.resumeId) return;
  const res = http.post(
    `${data.baseUrl}/api/v1/resumes/${data.resumeId}/roast`,
    JSON.stringify({}),
    {
      headers: {
        'Content-Type': 'application/json',
        Origin: 'http://localhost:5173',
        'Idempotency-Key': `k6-vu-${__VU}-${Date.now()}`,
        Cookie: data.cookie || '',
      },
    },
  );
  if (res.status === 202) acceptedCount.add(1);
  else if (res.status === 402) rejected402.add(1);
  else if (res.status !== 429) unexpectedErrors.add(1);
}
