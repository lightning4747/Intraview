import './helpers/tsxLoader.mjs';
import assert from 'node:assert/strict';
import test from 'node:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';

function makeUser(creditBalance) {
  return {
    id: 'user-1',
    email: 'tester@example.com',
    creditBalance,
    createdAt: '2026-12-12T00:00:00Z',
  };
}

function makeResume(overrides = {}) {
  return {
    id: 'res-1',
    title: 'candidate-cv.pdf',
    extractedText: 'Senior software engineer with Go, TypeScript, and React experience.',
    contentSha256: 'abc123',
    createdAt: '2026-12-12T00:00:00Z',
    expiresAt: '2026-12-19T00:00:00Z',
    ...overrides,
  };
}

test('credit pricing constants and helpers enforce backend credit costs', async () => {
  const {
    MIN_UPLOAD_CREDITS,
    CREDIT_COSTS,
    requiredCreditsForAction,
    hasSufficientCredits,
    resolveHistoryAction,
  } = await import('../src/shared/credits.ts');

  assert.equal(MIN_UPLOAD_CREDITS, 1);
  assert.deepEqual(CREDIT_COSTS, { roast: 1, improve: 1, interview: 3 });
  assert.equal(requiredCreditsForAction('roast'), 1);
  assert.equal(requiredCreditsForAction('improve'), 1);
  assert.equal(requiredCreditsForAction('interview'), 3);

  // Fail-closed on null, undefined, NaN, negative, or insufficient balances.
  assert.equal(hasSufficientCredits(null, 1), false);
  assert.equal(hasSufficientCredits(undefined, 1), false);
  assert.equal(hasSufficientCredits(Number.NaN, 1), false);
  assert.equal(hasSufficientCredits(0, 1), false);
  assert.equal(hasSufficientCredits(2, 3), false);
  assert.equal(hasSufficientCredits(1, 1), true);
  assert.equal(hasSufficientCredits(3, 3), true);

  const bareResume = makeResume();
  assert.deepEqual(resolveHistoryAction(bareResume, 'roast', 0), {
    kind: 'blocked',
    mode: 'roast',
    requiredCredits: 1,
  });
  assert.deepEqual(resolveHistoryAction(bareResume, 'interview', 2), {
    kind: 'blocked',
    mode: 'interview',
    requiredCredits: 3,
  });
  assert.deepEqual(resolveHistoryAction(bareResume, 'interview', 3), {
    kind: 'run',
    mode: 'interview',
    requiredCredits: 3,
  });
});

test('OutOfCreditsModal matches Reference/image.png layout, copy, meter, and actions', async () => {
  const { default: OutOfCreditsModal } = await import('../src/components/OutOfCreditsModal.tsx');

  // When closed, renders empty markup.
  const closedHtml = renderToStaticMarkup(
    React.createElement(OutOfCreditsModal, {
      open: false,
      creditBalance: 0,
      requiredCredits: 1,
      onDismiss: () => {},
      onTopUp: () => {},
    }),
  );
  assert.equal(closedHtml, '');

  // When open with 0 credits, matches Reference/image.png copy and 10-segment meter.
  const zeroHtml = renderToStaticMarkup(
    React.createElement(OutOfCreditsModal, {
      open: true,
      creditBalance: 0,
      requiredCredits: 1,
      onDismiss: () => {},
      onTopUp: () => {},
    }),
  );
  assert.match(zeroHtml, /role="dialog"/);
  assert.match(zeroHtml, /aria-modal="true"/);
  assert.match(zeroHtml, /ACCOUNT STATUS/);
  assert.match(zeroHtml, /SYSTEM ALERT/);
  assert.match(zeroHtml, /0 \/ 0 CREDITS/);
  assert.match(zeroHtml, /you&#x27;re out of credits\.|you're out of credits\./);
  assert.match(zeroHtml, /The AI interviewer needs juice to continue/);
  assert.match(zeroHtml, /0% CREDITS/);
  assert.match(zeroHtml, /CURRENT BALANCE: 0 CREDITS/);
  assert.match(zeroHtml, />Dismiss</);
  assert.match(zeroHtml, />Top up \/ Pricing</);
  const segmentMatches = zeroHtml.match(/class="[^"]*ooc-meter__segment[^"]*"/g) ?? [];
  assert.equal(segmentMatches.length, 10);

  // When balance is positive but insufficient for interview (2 < 3).
  const partialHtml = renderToStaticMarkup(
    React.createElement(OutOfCreditsModal, {
      open: true,
      creditBalance: 2,
      requiredCredits: 3,
      onDismiss: () => {},
      onTopUp: () => {},
    }),
  );
  assert.match(partialHtml, /2 \/ 3 CREDITS/);
  assert.match(partialHtml, /CURRENT BALANCE: 2 CREDITS/);
  assert.match(partialHtml, /not enough credits\./);
});

test('LandingScreen displays 3 CREDITS for AI interview and PricingScreen renders credit costs', async () => {
  const { default: LandingScreen } = await import('../src/screens/LandingScreen.tsx');
  const { default: PricingScreen } = await import('../src/screens/PricingScreen.tsx');

  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  const landingHtml = renderToStaticMarkup(
    React.createElement(
      QueryClientProvider,
      { client: queryClient },
      React.createElement(LandingScreen, {
        user: makeUser(5),
        recent: null,
        lastInterviewId: null,
        openResume: () => {},
        onLogout: async () => {},
        onDeleteAccount: async () => {},
        onInsufficientCredits: () => {},
      }),
    ),
  );
  assert.match(landingHtml, /5 CREDITS/);
  assert.match(landingHtml, /History/);
  assert.match(landingHtml, /id="resume-input"/);

  // Also verify LandingScreen source has updated the interview badge to 3 CREDITS (not 1 CREDIT).
  const fs = await import('node:fs');
  const landingSource = fs.readFileSync(
    new URL('../src/screens/LandingScreen.tsx', import.meta.url),
    'utf8',
  );
  assert.doesNotMatch(landingSource, />\s*1 CREDIT\s*</);
  assert.match(landingSource, /3 CREDITS/);

  const pricingHtml = renderToStaticMarkup(
    React.createElement(PricingScreen, {
      user: makeUser(2),
    }),
  );
  assert.match(pricingHtml, /href="#\/"/);
  assert.match(pricingHtml, /2 CREDITS/);
  assert.match(pricingHtml, /1 credit/i);
  assert.match(pricingHtml, /3 credits/i);
  assert.match(pricingHtml, /Brutally honest line-by-line critique and burn score across your resume\./);

  const authSource = fs.readFileSync(
    new URL('../src/screens/AuthScreen.tsx', import.meta.url),
    'utf8',
  );
  assert.match(
    authSource,
    /Resume text is processed by[\s\S]*OpenRouter[\s\S]*for feedback and rewrites\./,
  );
  assert.match(
    authSource,
    /Live voice interviews use[\s\S]*LiveKit[\s\S]*OpenRouter[\s\S]*Groq/,
  );

  const { default: InterviewSetupScreen } = await import('../src/screens/InterviewSetupScreen.tsx');
  const setupHtml = renderToStaticMarkup(
    React.createElement(InterviewSetupScreen, {
      user: makeUser(2),
      resume: makeResume(),
      onRefreshUser: () => {},
      start: () => {},
      onInsufficientCredits: () => {},
    }),
  );
  assert.match(setupHtml, /Starting an interview reserves 3 credits\./);
  assert.doesNotMatch(setupHtml, /An interview credit is required/);
});

test('Pure upfront credit gate handlers block insufficient balances and allow sufficient balances', async () => {
  const {
    gateUploadInteraction,
    gateUploadDrop,
    gateLandingSubmit,
    gateHistoryAction,
    gateInterviewStart,
    handleCreditModalKeyDown,
  } = await import('../src/shared/credits.ts');

  // 1. Upload click/key & drop with 0 credits blocks file selection and triggers popup.
  let prevented = false;
  let stopped = false;
  let requestedCredits = null;
  const uploadOk = gateUploadInteraction(
    {
      preventDefault: () => {
        prevented = true;
      },
      stopPropagation: () => {
        stopped = true;
      },
    },
    0,
    (req) => {
      requestedCredits = req;
    },
  );
  assert.equal(uploadOk, false);
  assert.equal(prevented, true);
  assert.equal(stopped, true);
  assert.equal(requestedCredits, 1);

  let dropPrevented = false;
  let dragReset = false;
  let dropReq = null;
  const dropOk = gateUploadDrop(
    {
      preventDefault: () => {
        dropPrevented = true;
      },
    },
    0,
    (req) => {
      dropReq = req;
    },
    () => {
      dragReset = true;
    },
  );
  assert.equal(dropOk, false);
  assert.equal(dropPrevented, true);
  assert.equal(dragReset, true);
  assert.equal(dropReq, 1);

  // 2. Landing submit for interview with 2 credits (< 3) is blocked.
  let submitReq = null;
  assert.equal(
    gateLandingSubmit('interview', 2, (req) => {
      submitReq = req;
    }),
    false,
  );
  assert.equal(submitReq, 3);

  // 3. History roast action with 0 credits and no stored latestRoast is blocked.
  let historyReq = null;
  const histRes = gateHistoryAction(makeResume(), 'roast', 0, (req) => {
    historyReq = req;
  });
  assert.deepEqual(histRes, { kind: 'blocked', mode: 'roast', requiredCredits: 1 });
  assert.equal(historyReq, 1);

  // 4. Interview start with 2 credits (< 3) is blocked.
  let ivReq = null;
  assert.equal(
    gateInterviewStart(2, (req) => {
      ivReq = req;
    }),
    false,
  );
  assert.equal(ivReq, 3);

  // 5. Escape key dismisses open OutOfCreditsModal.
  let escPrevented = false;
  let dismissed = false;
  assert.equal(
    handleCreditModalKeyDown(
      {
        key: 'Escape',
        preventDefault: () => {
          escPrevented = true;
        },
      },
      true,
      () => {
        dismissed = true;
      },
    ),
    true,
  );
  assert.equal(escPrevented, true);
  assert.equal(dismissed, true);
  assert.equal(handleCreditModalKeyDown({ key: 'Escape' }, false, () => {}), false);

  // 6. Sufficient balance (5 credits) allows upload, roast, improve, and interview.
  let called = 0;
  const neverCalled = () => {
    called += 1;
  };
  assert.equal(gateUploadInteraction({}, 5, neverCalled), true);
  assert.equal(gateUploadDrop({}, 5, neverCalled), true);
  assert.equal(gateLandingSubmit('roast', 5, neverCalled), true);
  assert.equal(gateLandingSubmit('improve', 5, neverCalled), true);
  assert.equal(gateLandingSubmit('interview', 5, neverCalled), true);
  assert.equal(gateInterviewStart(5, neverCalled), true);
  assert.equal(called, 0);
});

test('Boundary credit balances (-1, NaN, Infinity, 1, 2, 3) fail closed and render OutOfCreditsModal safely', async () => {
  const { hasSufficientCredits } = await import('../src/shared/credits.ts');
  const { default: OutOfCreditsModal } = await import('../src/components/OutOfCreditsModal.tsx');

  assert.equal(hasSufficientCredits(-1, 1), false);
  assert.equal(hasSufficientCredits(Number.POSITIVE_INFINITY, 1), false);
  assert.equal(hasSufficientCredits(Number.NEGATIVE_INFINITY, 1), false);
  assert.equal(hasSufficientCredits(1, 1), true);
  assert.equal(hasSufficientCredits(1, 3), false);
  assert.equal(hasSufficientCredits(2, 1), true);
  assert.equal(hasSufficientCredits(2, 3), false);
  assert.equal(hasSufficientCredits(3, 3), true);

  for (const badBalance of [-1, Number.NaN, Number.POSITIVE_INFINITY]) {
    const html = renderToStaticMarkup(
      React.createElement(OutOfCreditsModal, {
        open: true,
        creditBalance: badBalance,
        requiredCredits: 3,
        onDismiss: () => {},
        onTopUp: () => {},
      }),
    );
    assert.match(html, /0 \/ 0 CREDITS/);
    assert.match(html, /CURRENT BALANCE: 0 CREDITS/);
  }

  const oneOfThreeHtml = renderToStaticMarkup(
    React.createElement(OutOfCreditsModal, {
      open: true,
      creditBalance: 1,
      requiredCredits: 3,
      onDismiss: () => {},
      onTopUp: () => {},
    }),
  );
  assert.match(oneOfThreeHtml, /1 \/ 3 CREDITS/);
  assert.match(oneOfThreeHtml, /CURRENT BALANCE: 1 CREDIT(?!S)/);
});

function createMinimalDomEnv(initialHash, initialResume) {
  const saved = {
    IS_REACT_ACT_ENVIRONMENT: globalThis.IS_REACT_ACT_ENVIRONMENT,
    document: globalThis.document,
    window: globalThis.window,
    Element: globalThis.Element,
    HTMLElement: globalThis.HTMLElement,
    SVGElement: globalThis.SVGElement,
    HTMLIFrameElement: globalThis.HTMLIFrameElement,
    Node: globalThis.Node,
    ResizeObserver: globalThis.ResizeObserver,
    requestAnimationFrame: globalThis.requestAnimationFrame,
    cancelAnimationFrame: globalThis.cancelAnimationFrame,
    sessionStorage: globalThis.sessionStorage,
    fetch: globalThis.fetch,
  };

  class DomNode {
    constructor(tag) {
      this.nodeType = tag === '#text' ? 3 : 1;
      this.tagName = tag?.toUpperCase?.() || '';
      this.nodeName = this.tagName;
      this.childNodes = [];
      this.children = [];
      this.attributes = {};
      this.props = {};
      this.style = {};
      this.parentNode = null;
      this.ownerDocument = doc;
      this.textContent = '';
      this.dataset = {};
      this.clientWidth = 800;
      this.clientHeight = 600;
      this._listeners = {};
    }
    appendChild(child) {
      child.parentNode = this;
      this.childNodes.push(child);
      if (child.nodeType === 1) this.children.push(child);
      return child;
    }
    insertBefore(child, ref) {
      child.parentNode = this;
      const idx = ref ? this.childNodes.indexOf(ref) : -1;
      if (idx >= 0) this.childNodes.splice(idx, 0, child);
      else this.childNodes.push(child);
      this.children = this.childNodes.filter((x) => x.nodeType === 1);
      return child;
    }
    removeChild(child) {
      this.childNodes = this.childNodes.filter((x) => x !== child);
      this.children = this.childNodes.filter((x) => x.nodeType === 1);
      child.parentNode = null;
      return child;
    }
    setAttribute(k, v) {
      this.attributes[k] = String(v);
    }
    getAttribute(k) {
      return this.attributes[k] ?? null;
    }
    removeAttribute(k) {
      delete this.attributes[k];
    }
    addEventListener(type, fn) {
      (this._listeners[type] ??= []).push(fn);
    }
    removeEventListener(type, fn) {
      this._listeners[type] = (this._listeners[type] || []).filter((f) => f !== fn);
    }
    dispatchEvent(evt) {
      let cur = this;
      let stopped = false;
      const synthetic = {
        ...evt,
        target: this,
        currentTarget: this,
        stopPropagation: () => {
          stopped = true;
        },
        preventDefault: () => {
          evt.defaultPrevented = true;
        },
      };
      while (cur && !stopped) {
        synthetic.currentTarget = cur;
        const list = cur._listeners[evt.type] || [];
        for (const fn of [...list]) fn(synthetic);
        cur = cur.parentNode;
      }
      return !evt.defaultPrevented;
    }
    contains(node) {
      if (node === this) return true;
      return this.childNodes.some((c) => c.contains?.(node));
    }
    getBoundingClientRect() {
      return { top: 0, left: 0, right: 800, bottom: 600, width: 800, height: 600 };
    }
    getContext() {
      return null;
    }
    focus() {}
  }

  const winListeners = {};
  const sessionStore = new Map();
  if (initialResume) {
    sessionStore.set('intraview-resume', JSON.stringify(initialResume));
  }

  const win = {
    location: { hash: initialHash, href: `http://localhost/${initialHash}` },
    addEventListener: (k, fn) => {
      (winListeners[k] ??= []).push(fn);
    },
    removeEventListener: (k, fn) => {
      winListeners[k] = (winListeners[k] || []).filter((f) => f !== fn);
    },
    matchMedia: () => ({
      matches: false,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
    }),
    scrollTo: () => {},
    getComputedStyle: () => ({}),
    requestAnimationFrame: (fn) => setTimeout(fn, 0),
    cancelAnimationFrame: (id) => clearTimeout(id),
    HTMLIFrameElement: DomNode,
    HTMLElement: DomNode,
    Element: DomNode,
    SVGElement: DomNode,
    Node: DomNode,
    devicePixelRatio: 1,
  };

  const doc = {
    createElement: (t) => new DomNode(t),
    createElementNS: (_ns, t) => new DomNode(t),
    createTextNode: (t) => {
      const n = new DomNode('#text');
      n.nodeValue = t;
      n.textContent = t;
      return n;
    },
    createComment: () => new DomNode('#comment'),
    addEventListener: () => {},
    removeEventListener: () => {},
    documentElement: null,
    defaultView: win,
    activeElement: null,
  };
  doc.documentElement = new DomNode('html');
  doc.body = new DomNode('body');
  doc.activeElement = doc.body;
  win.document = doc;

  globalThis.IS_REACT_ACT_ENVIRONMENT = true;
  globalThis.document = doc;
  globalThis.window = win;
  globalThis.Element = DomNode;
  globalThis.HTMLElement = DomNode;
  globalThis.SVGElement = DomNode;
  globalThis.HTMLIFrameElement = DomNode;
  globalThis.Node = DomNode;
  globalThis.ResizeObserver = class {
    observe() {}
    disconnect() {}
  };
  globalThis.requestAnimationFrame = win.requestAnimationFrame;
  globalThis.cancelAnimationFrame = win.cancelAnimationFrame;
  globalThis.sessionStorage = {
    getItem: (k) => sessionStore.get(k) ?? null,
    setItem: (k, v) => sessionStore.set(k, String(v)),
    removeItem: (k) => sessionStore.delete(k),
  };

  function dumpText(node) {
    if (!node) return '';
    if (node.nodeType === 3) return node.nodeValue || '';
    if (node.childNodes.length === 0 && node.textContent) return node.textContent;
    return (node.childNodes || []).map(dumpText).join(' ');
  }

  function findButtonsByText(node, label) {
    const matches = [];
    function walk(cur) {
      if (!cur) return;
      if (cur.tagName === 'BUTTON' && dumpText(cur).trim() === label) {
        matches.push(cur);
      }
      for (const c of cur.childNodes || []) walk(c);
    }
    walk(node);
    return matches;
  }

  return {
    doc,
    win,
    dumpText,
    findButtonsByText,
    restore() {
      for (const [key, val] of Object.entries(saved)) {
        if (val === undefined) {
          delete globalThis[key];
        } else {
          globalThis[key] = val;
        }
      }
    },
  };
}

test('App keeps in-flight roast on ResumePendingScreen when spending last credit (1 -> 0) and gates 0-credit direct #/roast', async () => {
  const { act } = React;
  const { createRoot } = await import('react-dom/client');
  const { default: App } = await import('../src/App.tsx');

  // Case A: Direct #/roast navigation with 0 credits and no stored roast redirects to #/ and shows OutOfCreditsModal.
  {
    const env = createMinimalDomEnv('#/roast', makeResume());
    try {
      globalThis.fetch = async (url) => {
        if (String(url) === '/api/v1/me') {
          return new Response(JSON.stringify({ user: makeUser(0) }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        return new Response('{}', { status: 404 });
      };
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const container = env.doc.createElement('div');
      const root = createRoot(container);
      await act(async () => {
        root.render(React.createElement(QueryClientProvider, { client: qc }, React.createElement(App)));
      });
      await act(async () => {
        await new Promise((r) => setTimeout(r, 40));
      });
      const text = env.dumpText(container);
      assert.equal(env.win.location.hash, '#/');
      assert.match(text, /you're out of credits\./);
      assert.doesNotMatch(text, /Your roast is cooking\./);
      await act(async () => {
        root.unmount();
      });
    } finally {
      env.restore();
    }
  }

  // Case B: User starts with 1 credit on #/roast; enqueueRoast debits balance to 0 while job-1 is PENDING.
  // App must stay on #/roast showing ResumePendingScreen (not kick user to #/ with OutOfCreditsModal).
  {
    const env = createMinimalDomEnv('#/roast', makeResume());
    try {
      let serverCredits = 1;
      let jobStatus = 'PENDING';
      let roastRequestBody = null;
      globalThis.fetch = async (url, init) => {
        const u = String(url);
        if (u === '/api/v1/me') {
          return new Response(JSON.stringify({ user: makeUser(serverCredits) }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        if (u === '/api/v1/resumes/res-1/roast') {
          roastRequestBody = init?.body ? JSON.parse(String(init.body)) : null;
          serverCredits = 0;
          return new Response(JSON.stringify({ jobId: 'job-1' }), {
            status: 202,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        if (u === '/api/v1/jobs/job-1') {
          return new Response(
            JSON.stringify({
              job: {
                id: 'job-1',
                resumeId: 'res-1',
                actionType: 'roast',
                status: jobStatus,
                createdAt: '2026-12-12T00:00:00Z',
              },
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          );
        }
        return new Response('{}', { status: 404 });
      };
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const container = env.doc.createElement('div');
      const root = createRoot(container);
      await act(async () => {
        root.render(React.createElement(QueryClientProvider, { client: qc }, React.createElement(App)));
      });
      await act(async () => {
        await new Promise((r) => setTimeout(r, 80));
      });
      const text = env.dumpText(container);
      assert.equal(env.win.location.hash, '#/roast');
      assert.deepEqual(roastRequestBody, {});
      assert.match(text, /Your roast is cooking\./);
      assert.doesNotMatch(text, /you're out of credits\./);
      await act(async () => {
        root.unmount();
      });
    } finally {
      env.restore();
    }
  }

  // Case C: User with stored roast renders RoastScreen directly without calling /roast or rendering heat-level buttons.
  {
    const storedRoast = {
      verdict: 'Needs more metrics.',
      burnScore: 4,
      roasts: [{ section: 'Summary', quote: 'Builder', critique: 'Be concrete' }],
      closingNote: 'Add numbers.',
    };
    const env = createMinimalDomEnv('#/roast', makeResume({ latestRoast: storedRoast }));
    try {
      let roastCalls = 0;
      globalThis.fetch = async (url) => {
        const u = String(url);
        if (u === '/api/v1/me') {
          return new Response(JSON.stringify({ user: makeUser(0) }), {
            status: 200,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        if (u === '/api/v1/resumes/res-1/roast') {
          roastCalls += 1;
          return new Response(JSON.stringify({ jobId: 'job-2' }), {
            status: 202,
            headers: { 'Content-Type': 'application/json' },
          });
        }
        return new Response('{}', { status: 404 });
      };
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const container = env.doc.createElement('div');
      const root = createRoot(container);
      await act(async () => {
        root.render(React.createElement(QueryClientProvider, { client: qc }, React.createElement(App)));
      });
      await act(async () => {
        await new Promise((r) => setTimeout(r, 40));
      });
      assert.equal(roastCalls, 0);
      assert.equal(env.findButtonsByText(container, 'Mild').length, 0);
      assert.equal(env.findButtonsByText(container, 'Medium').length, 0);
      assert.equal(env.findButtonsByText(container, 'Extra').length, 0);
      const text = env.dumpText(container);
      assert.match(text, /Needs more metrics\./);
      assert.doesNotMatch(text, /you're out of credits\./);
      await act(async () => {
        root.unmount();
      });
    } finally {
      env.restore();
    }
  }
});

test('apiClient.enqueueRoast and enqueueImprove omit undefined signal, attach valid AbortSignal, and validate RequestInit via new Request', async () => {
  const { apiClient } = await import('../src/api/client.ts');
  const savedFetch = globalThis.fetch;

  try {
    const calls = [];
    globalThis.fetch = async (url, init) => {
      calls.push({ url: String(url), init });
      // Verify WebIDL RequestInit validation (throws TypeError if signal is invalid).
      new Request('http://localhost/api/v1/test', init);
      return new Response(JSON.stringify({ jobId: 'job-ok' }), {
        status: 202,
        headers: { 'Content-Type': 'application/json' },
      });
    };

    // 1. Omitted (undefined) signal omits the `signal` property from RequestInit.
    await apiClient.enqueueRoast('res-1', 'idem-roast-1');
    await apiClient.enqueueImprove('res-1', 'idem-improve-1');
    assert.equal(calls.length, 2);
    assert.equal(calls[0].url, '/api/v1/resumes/res-1/roast');
    assert.equal('signal' in calls[0].init, false);
    assert.equal(calls[1].url, '/api/v1/resumes/res-1/improve');
    assert.equal('signal' in calls[1].init, false);

    // 2. Real AbortSignal is attached as an AbortSignal instance and passes Request WebIDL validation.
    const controller = new AbortController();
    await apiClient.enqueueRoast('res-1', 'idem-roast-2', controller.signal);
    await apiClient.enqueueImprove('res-1', 'idem-improve-2', controller.signal);
    assert.equal(calls.length, 4);
    assert.equal('signal' in calls[2].init, true);
    assert.ok(calls[2].init.signal instanceof AbortSignal);
    assert.equal(calls[2].init.signal, controller.signal);
    assert.equal('signal' in calls[3].init, true);
    assert.ok(calls[3].init.signal instanceof AbortSignal);
    assert.equal(calls[3].init.signal, controller.signal);
  } finally {
    globalThis.fetch = savedFetch;
  }
});

test('apiClient.enqueueRoast and enqueueImprove reject non-AbortSignal defined signal with TypeError before calling fetch', async () => {
  const { apiClient } = await import('../src/api/client.ts');
  const savedFetch = globalThis.fetch;

  try {
    let fetchCalls = 0;
    globalThis.fetch = async () => {
      fetchCalls += 1;
      return new Response(JSON.stringify({ jobId: 'should-not-happen' }), {
        status: 202,
        headers: { 'Content-Type': 'application/json' },
      });
    };

    // Simulate stale 4-arg caller passing idempotencyKey string into 3rd (signal) parameter.
    await assert.rejects(
      () => apiClient.enqueueRoast('res-1', 'mild', 'stale-idempotency-key'),
      TypeError,
    );
    await assert.rejects(
      () => apiClient.enqueueImprove('res-1', 'idem-1', 'not-a-signal'),
      TypeError,
    );

    // Explicitly passing null as signal must also throw TypeError before calling fetch.
    await assert.rejects(
      () => apiClient.enqueueRoast('res-1', 'idem-2', null),
      TypeError,
    );
    await assert.rejects(
      () => apiClient.enqueueImprove('res-1', 'idem-3', null),
      TypeError,
    );

    assert.equal(fetchCalls, 0);
  } finally {
    globalThis.fetch = savedFetch;
  }
});
