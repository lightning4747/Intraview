import '@testing-library/jest-dom/vitest';
import { afterAll, afterEach, beforeAll, vi } from 'vitest';
import { cleanup } from '@testing-library/react';
import { server } from './mocks/handlers';

if (typeof HTMLCanvasElement !== 'undefined') {
  HTMLCanvasElement.prototype.getContext = vi.fn((contextId: string) => {
    if (contextId === '2d') {
      return {
        clearRect: vi.fn(),
        beginPath: vi.fn(),
        arc: vi.fn(),
        fill: vi.fn(),
        save: vi.fn(),
        restore: vi.fn(),
        scale: vi.fn(),
      };
    }
    return null;
  }) as unknown as typeof HTMLCanvasElement.prototype.getContext;
}

if (typeof ResizeObserver === 'undefined') {
  globalThis.ResizeObserver = class ResizeObserver {
    observe() {}
    unobserve() {}
    disconnect() {}
  };
}

let restoreFetch: (() => void) | undefined;

beforeAll(() => {
  server.listen({ onUnhandledRequest: 'error' });

  if (typeof window !== 'undefined' && typeof globalThis.fetch === 'function') {
    const mswFetch = globalThis.fetch.bind(globalThis);
    globalThis.fetch = ((input: RequestInfo | URL, init?: RequestInit) => {
      if (init && 'signal' in init && init.signal !== undefined) {
        try {
          new Request('http://localhost', { signal: init.signal });
        } catch {
          const rest = { ...init };
          delete rest.signal;
          return mswFetch(input, rest);
        }
      }
      return mswFetch(input, init);
    }) as typeof fetch;
    restoreFetch = () => {
      globalThis.fetch = mswFetch;
    };
  }
});

afterEach(() => {
  cleanup();
  server.resetHandlers();
});

afterAll(() => {
  restoreFetch?.();
  server.close();
});
