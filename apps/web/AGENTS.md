# apps/web — Frontend & Pages Proxy Agent Instructions

- **Boundaries**: `functions/` is isolated from `src/`. `src/shared/` must not import `src/components/`, `src/screens/`, or `src/api/client`. `src/components/` must not import `src/screens/` or `src/api/client`. Enforced by `dependency-cruiser` (`.dependency-cruiser.cjs`).
- **Security**: Render all model output, resume text, and transcripts strictly as React text nodes. `dangerouslySetInnerHTML` is banned (`react/no-danger: error` in `eslint.config.js` and Semgrep).
- **Proxy**: `functions/api/[[path]].ts` must strip spoofed `X-Proxy-Secret` and forward `Set-Cookie` headers intact.
- **Testing**: Run `npm run typecheck`, `npm run lint`, and `npm test` (`vitest` + RTL + MSW). Use fake timers (`vi.useFakeTimers()`) for polling/retry tests. Never add Playwright or Cypress.
