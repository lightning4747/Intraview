interface Env {
  API_ORIGIN?: string;
  PROXY_SHARED_SECRET?: string;
}

interface PagesContext {
  request: Request;
  env: Env;
}

function problemResponse(status: number, title: string, detail: string): Response {
  return new Response(JSON.stringify({ status, title, detail }), {
    status,
    headers: {
      'Content-Type': 'application/problem+json',
      'Cache-Control': 'no-store',
    },
  });
}

export const onRequest = async (context: PagesContext): Promise<Response> => {
  const { request, env } = context;
  const apiOrigin = env.API_ORIGIN?.trim();
  if (!apiOrigin) {
    return problemResponse(502, 'Bad Gateway', 'Upstream API origin is not configured.');
  }

  const incomingUrl = new URL(request.url);
  let targetUrl: URL;
  try {
    targetUrl = new URL(incomingUrl.pathname + incomingUrl.search, apiOrigin);
  } catch {
    return problemResponse(502, 'Bad Gateway', 'Invalid upstream API origin.');
  }

  const headers = new Headers(request.headers);
  headers.delete('host');
  headers.delete('x-proxy-secret');
  headers.delete('x-forwarded-for');

  if (env.PROXY_SHARED_SECRET) {
    headers.set('X-Proxy-Secret', env.PROXY_SHARED_SECRET);
  }

  const cfConnectingIp = request.headers.get('cf-connecting-ip');
  if (cfConnectingIp) {
    headers.set('CF-Connecting-IP', cfConnectingIp);
  }

  const method = request.method.toUpperCase();
  const hasBody = method !== 'GET' && method !== 'HEAD';

  try {
    const upstream = await fetch(targetUrl.toString(), {
      method,
      headers,
      body: hasBody ? request.body : undefined,
      redirect: 'manual',
    });

    return new Response(upstream.body, {
      status: upstream.status,
      statusText: upstream.statusText,
      headers: upstream.headers,
    });
  } catch {
    return problemResponse(502, 'Bad Gateway', 'Upstream API is unreachable.');
  }
};
