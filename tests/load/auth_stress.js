import { check } from 'k6';
import http from 'k6/http';
import { Counter } from 'k6/metrics';
import { assertLocalLoadTarget } from './lib/guard.js';

const rateLimited429 = new Counter('expected_429');
const unexpected5xx = new Counter('unexpected_5xx');

export const options = {
  vus: 6,
  iterations: 18,
};

export default function () {
  const baseUrl = assertLocalLoadTarget();
  const res = http.post(
    `${baseUrl}/api/v1/auth/login`,
    JSON.stringify({
      email: 'nonexistent-k6@gmail.com',
      password: 'wrong-password-123',
      turnstileToken: 'test-token',
    }),
    { headers: { 'Content-Type': 'application/json', Origin: 'http://localhost:5173' } },
  );
  check(res, {
    'expected 401 or 429': (r) => r.status === 401 || r.status === 429,
  });
  if (res.status === 429) rateLimited429.add(1);
  if (res.status >= 500) unexpected5xx.add(1);
}
