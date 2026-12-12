export function resolveApiProxyTarget(env: Record<string, string | undefined>): string {
  return env.INTRAVIEW_API_URL?.trim() || env.VITE_API_ORIGIN?.trim() || 'http://127.0.0.1:8080';
}
