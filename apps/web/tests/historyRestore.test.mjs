import './helpers/tsxLoader.mjs';
import assert from 'node:assert/strict';
import test from 'node:test';
import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';

const sampleRoast = {
  spiceLevel: 'extra',
  verdict: 'Buzzword soup with zero numbers.',
  burnScore: 8,
  roasts: [
    {
      section: 'Summary',
      quote: 'Passionate self-starter',
      critique: 'Replace adjectives with shipped outcomes.',
    },
  ],
  closingNote: 'Quantify your impact.',
};

const sampleImprove = {
  summary: 'Stronger action verbs and measurable latency gains.',
  suggestions: [
    {
      section: 'Experience',
      reason: 'Show concrete throughput impact',
      before: 'Worked on API performance',
      after: 'Cut API p99 latency by 42% across 12M daily requests',
    },
  ],
};

function makeResume(overrides = {}) {
  return {
    id: 'res-hist-1',
    title: 'history-resume.pdf',
    extractedText: 'Experience\nWorked on API performance\nSummary\nPassionate self-starter',
    contentSha256: 'deadbeef',
    createdAt: '2026-12-12T00:00:00Z',
    expiresAt: '2026-12-19T00:00:00Z',
    ...overrides,
  };
}

test('historyRestore helpers extract, merge, and sync stored roast and improve results', async () => {
  const {
    getStoredResumeResult,
    mergeResumeResult,
    syncResumeInList,
  } = await import('../src/shared/historyRestore.ts');

  const base = makeResume();
  assert.equal(getStoredResumeResult(base, 'roast'), null);
  assert.equal(getStoredResumeResult(base, 'improve'), null);

  const withRoast = mergeResumeResult(base, 'roast', sampleRoast);
  assert.deepEqual(getStoredResumeResult(withRoast, 'roast'), sampleRoast);
  assert.equal(getStoredResumeResult(withRoast, 'improve'), null);

  const withBoth = mergeResumeResult(withRoast, 'improve', sampleImprove);
  assert.deepEqual(getStoredResumeResult(withBoth, 'roast'), sampleRoast);
  assert.deepEqual(getStoredResumeResult(withBoth, 'improve'), sampleImprove);

  // syncResumeInList updates an existing entry and prepends a missing one.
  const other = makeResume({ id: 'res-hist-2', title: 'other.pdf' });
  const updatedList = syncResumeInList([base, other], withBoth);
  assert.equal(updatedList?.length, 2);
  assert.deepEqual(updatedList?.[0]?.latestRoast, sampleRoast);
  assert.deepEqual(updatedList?.[0]?.latestImprove, sampleImprove);

  const prependedList = syncResumeInList([other], withBoth);
  assert.equal(prependedList?.length, 2);
  assert.equal(prependedList?.[0]?.id, withBoth.id);
});

test('History actions with stored results restore at 0 credits while missing results stay gated', async () => {
  const { resolveHistoryAction, gateHistoryAction } = await import('../src/shared/credits.ts');

  const restoredResume = makeResume({
    latestRoast: sampleRoast,
    latestImprove: sampleImprove,
  });

  let blockedCalls = 0;
  const roastRes = gateHistoryAction(restoredResume, 'roast', 0, () => {
    blockedCalls += 1;
  });
  const improveRes = gateHistoryAction(restoredResume, 'improve', 0, () => {
    blockedCalls += 1;
  });

  assert.deepEqual(roastRes, { kind: 'restore', mode: 'roast' });
  assert.deepEqual(improveRes, { kind: 'restore', mode: 'improve' });
  assert.equal(blockedCalls, 0);

  // Without stored results and 0 credits, roast/improve are blocked.
  const emptyResume = makeResume();
  let lastReq = 0;
  assert.deepEqual(
    gateHistoryAction(emptyResume, 'roast', 0, (req) => {
      lastReq = req;
    }),
    { kind: 'blocked', mode: 'roast', requiredCredits: 1 },
  );
  assert.equal(lastReq, 1);

  // Interview always requires 3 credits even when roast/improve are stored.
  assert.deepEqual(resolveHistoryAction(restoredResume, 'interview', 2), {
    kind: 'blocked',
    mode: 'interview',
    requiredCredits: 3,
  });
});

test('RoastScreen and ImproveScreen render directly from restored latestRoast and latestImprove', async () => {
  const { default: RoastScreen } = await import('../src/screens/RoastScreen.tsx');
  const { default: ImproveScreen } = await import('../src/screens/ImproveScreen.tsx');

  const resume = makeResume({
    latestRoast: sampleRoast,
    latestImprove: sampleImprove,
  });

  const roastHtml = renderToStaticMarkup(
    React.createElement(RoastScreen, {
      resume,
      result: resume.latestRoast,
      spiceLevel: 'extra',
      onChangeSpice: () => {},
      creditBalance: 0,
      onInsufficientCredits: () => {},
    }),
  );
  assert.match(roastHtml, /history-resume\.pdf/);
  assert.match(roastHtml, /Buzzword soup with zero numbers\./);
  assert.match(roastHtml, /8\/10/);
  assert.match(roastHtml, /Replace adjectives with shipped outcomes\./);

  const improveHtml = renderToStaticMarkup(
    React.createElement(ImproveScreen, {
      resume,
      result: resume.latestImprove,
    }),
  );
  assert.match(improveHtml, /history-resume\.pdf/);
  assert.match(improveHtml, /Stronger action verbs and measurable latency gains\./);
  assert.match(improveHtml, /Cut API p99 latency by 42% across 12M daily requests/);
});

test('RoastScreen spice change and Improve CTA gates block unpaid runs while permitting stored improve', async () => {
  const { gateRoastSpiceChange, gateImproveCtaClick } = await import('../src/shared/credits.ts');

  let spiceChanged = null;
  let insufficientReq = null;
  const blockedSpice = gateRoastSpiceChange(
    'medium',
    'extra',
    0,
    (next) => {
      spiceChanged = next;
    },
    (req) => {
      insufficientReq = req;
    },
  );
  assert.equal(blockedSpice, false);
  assert.equal(spiceChanged, null);
  assert.equal(insufficientReq, 1);

  // Same spice level is a no-op and does not trigger credit popup.
  let noOpInsufficient = 0;
  assert.equal(
    gateRoastSpiceChange(
      'medium',
      'medium',
      0,
      () => {},
      () => {
        noOpInsufficient += 1;
      },
    ),
    false,
  );
  assert.equal(noOpInsufficient, 0);

  // Clicking "Improve my resume" CTA with 0 credits and no stored latestImprove prevents navigation.
  let ctaPrevented = false;
  let ctaReq = null;
  const emptyResume = makeResume();
  assert.equal(
    gateImproveCtaClick(
      {
        preventDefault: () => {
          ctaPrevented = true;
        },
      },
      emptyResume,
      0,
      (req) => {
        ctaReq = req;
      },
    ),
    false,
  );
  assert.equal(ctaPrevented, true);
  assert.equal(ctaReq, 1);

  // When latestImprove is already stored, navigating to #/improve succeeds even at 0 credits.
  let restoredPrevented = false;
  let restoredReq = 0;
  assert.equal(
    gateImproveCtaClick(
      {
        preventDefault: () => {
          restoredPrevented = true;
        },
      },
      makeResume({ latestImprove: sampleImprove }),
      0,
      () => {
        restoredReq += 1;
      },
    ),
    true,
  );
  assert.equal(restoredPrevented, false);
  assert.equal(restoredReq, 0);
});
