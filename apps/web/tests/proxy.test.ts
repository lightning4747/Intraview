// @vitest-environment node
import { afterEach, describe, expect, it, vi } from 'vitest';
import { onRequest } from '../functions/api/[[path]]';

describe('Cloudflare Pages /api proxy function', () => {
  const originalFetch = globalThis.fetch;

  afterEach(() => {
    globalThis.fetch = originalFetch;
    vi.restoreAllMocks();
  });

  it('fails closed with 502 application/problem+json when API_ORIGIN is missing', async () => {
    const req = new Request('https://intraview.pages.dev/api/v1/auth/me');
    const res = await onRequest({ request: req, env: {} });
    expect(res.status).toBe(502);
    expect(res.headers.get('content-type')).toContain('application/problem+json');
    const body = await res.json();
    expect(body.title).toBe('Bad Gateway');
  });

  it('forwards method, query params, body, strips spoofed x-proxy-secret, and preserves Set-Cookie', async () => {
    let capturedUrl = '';
    let capturedInit: RequestInit | undefined;

    globalThis.fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      capturedUrl = String(input);
      capturedInit = init;
      const respHeaders = new Headers();
      respHeaders.append('set-cookie', 'intraview_session=tok; HttpOnly; Path=/');
      respHeaders.set('content-type', 'application/json');
      return new Response(JSON.stringify({ ok: true }), {
        status: 201,
        headers: respHeaders,
      });
    }) as typeof fetch;

    const req = new Request('https://intraview.pages.dev/api/v1/resumes/123/roast?mode=fast', {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        'x-proxy-secret': 'attacker-spoof',
        'x-forwarded-for': '198.51.100.77',
        'cf-connecting-ip': '203.0.113.9',
      },
      body: JSON.stringify({ note: 'test' }),
    });

    const res = await onRequest({
      request: req,
      env: {
        API_ORIGIN: 'https://api.internal.example',
        PROXY_SHARED_SECRET: 'real-shared-secret',
      },
    });

    expect(res.status).toBe(201);
    expect(capturedUrl).toBe('https://api.internal.example/api/v1/resumes/123/roast?mode=fast');
    expect(capturedInit?.method).toBe('POST');

    const sentHeaders = new Headers(capturedInit?.headers);
    expect(sentHeaders.get('x-proxy-secret')).toBe('real-shared-secret');
    expect(sentHeaders.get('x-forwarded-for')).toBeNull();
    expect(sentHeaders.get('cf-connecting-ip')).toBe('203.0.113.9');
    expect(res.headers.get('set-cookie')).toContain('intraview_session=tok');
  });

  it('returns 502 problem+json when upstream fetch rejects', async () => {
    globalThis.fetch = vi.fn(async () => {
      throw new Error('ECONNREFUSED');
    }) as typeof fetch;

    const req = new Request('https://intraview.pages.dev/api/v1/healthz');
    const res = await onRequest({
      request: req,
      env: { API_ORIGIN: 'https://api.internal.example' },
    });

    expect(res.status).toBe(502);
    expect(res.headers.get('content-type')).toContain('application/problem+json');
  });
});
