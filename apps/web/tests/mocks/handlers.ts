import { http, HttpResponse } from 'msw';
import { setupServer } from 'msw/node';

export const handlers = [
  http.get('/api/v1/auth/me', () =>
    HttpResponse.json({
      user: {
        id: 'user-1',
        email: 'candidate@example.com',
        creditBalance: 3,
        createdAt: '2026-01-01T00:00:00Z',
      },
    }),
  ),
];

export const server = setupServer(...handlers);
