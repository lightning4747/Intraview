import assert from 'node:assert/strict';
import test from 'node:test';
import { resolveApiProxyTarget } from '../src/api/proxyTarget.ts';

test('resolveApiProxyTarget prefers INTRAVIEW_API_URL, then VITE_API_ORIGIN, then localhost', () => {
  assert.equal(
    resolveApiProxyTarget({
      INTRAVIEW_API_URL: 'http://api:8080',
      VITE_API_ORIGIN: 'http://ignored:8080',
    }),
    'http://api:8080',
  );
  assert.equal(
    resolveApiProxyTarget({ VITE_API_ORIGIN: 'http://api:8080' }),
    'http://api:8080',
  );
  assert.equal(resolveApiProxyTarget({}), 'http://127.0.0.1:8080');
});
