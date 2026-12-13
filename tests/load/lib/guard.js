import exec from 'k6/execution';

export function assertLocalLoadTarget() {
  if (__ENV.ALLOW_LOAD_TEST !== '1') {
    exec.test.abort('Refusing to run k6 without ALLOW_LOAD_TEST=1');
  }
  const baseUrl = __ENV.BASE_URL || 'http://127.0.0.1:18080';
  if (!/^https?:\/\/(localhost|127\.0\.0\.1)(:\d+)?(\/|$)/.test(baseUrl)) {
    exec.test.abort(`Refusing to target non-local BASE_URL: ${baseUrl}`);
  }
  return baseUrl.replace(/\/$/, '');
}
