import type { ActionType, ResumeDTO } from '../api/types';
import { resumeBlocks } from '../shared/resumeDocument';
import pendingRoastGif from '../assets/Gemini_Generated_Gif_sqmqhysqmqhysqmq.gif';
import pendingImproveGif from '../assets/pending-improve.gif';
import roastAccentImg from '../assets/landing-roast-accent.png';
import resumeThumbImg from '../assets/landing-hero-accent.jpg';
import './ResumePendingScreen.css';

const copy: Record<
  ActionType,
  { heading: string; detail: string; status: string; error: string }
> = {
  roast: {
    heading: 'Your roast is cooking.',
    detail:
      'Intraview is finding the weak spots and writing a fix for each one. This process will take about 20 to 40 seconds.',
    status: 'Preparing your roast',
    error: 'The roast couldn’t finish.',
  },
  improve: {
    heading: 'Time for a sharper resume.',
    detail:
      'Intraview is drafting rewrites you can review one by one. This process will take about 20 to 40 seconds.',
    status: 'Preparing your rewrites',
    error: 'The rewrites couldn’t finish.',
  },
};

const commonWords = new Set([
  'about',
  'across',
  'after',
  'also',
  'among',
  'another',
  'been',
  'before',
  'both',
  'during',
  'each',
  'from',
  'have',
  'into',
  'more',
  'other',
  'over',
  'such',
  'than',
  'that',
  'their',
  'them',
  'these',
  'they',
  'this',
  'those',
  'through',
  'using',
  'were',
  'which',
  'while',
  'will',
  'with',
  'within',
  'would',
  'years',
  'email',
  'mobile',
  'present',
  'resume',
  'phone',
  'contact',
  'linkedin',
  'github',
]);
const contactTokens =
  /\S+@\S+|(?:https?:\/\/|www\.)\S+|\b[\w.-]+\.(?:com|org|net|io|dev|in|me|edu)\/\S*/gi;
const wordPattern = /\p{L}[\p{L}\p{M}\p{N}+#]*(?:[./-][\p{L}\p{M}\p{N}+#]+)*/gu;

function resumeWords(text: string): string[] {
  const found = new Map<string, { word: string; rank: number }>();
  let skills = false;
  for (const block of resumeBlocks(text)) {
    if (block.type === 'section') skills = /skills/i.test(block.text);
    if (block.type !== 'text') continue;
    const line = block.text.replace(contactTokens, '');
    for (const match of line.matchAll(wordPattern)) {
      const word = match[0];
      if (!word) continue;
      const key = word.toLowerCase();
      if (
        word.length < 2 ||
        word.length > 17 ||
        (word.length < 4 && !/^[A-Z]{2,3}$|[+#]/.test(word)) ||
        commonWords.has(key) ||
        /\.(?:com|org|net|io|dev|edu)$/i.test(word)
      ) {
        continue;
      }
      const previous = found.get(key);
      found.set(key, {
        word: previous?.word ?? word,
        rank: (previous?.rank ?? 0) + (skills ? 3 : 1),
      });
    }
  }
  return [...found.values()]
    .sort((a, b) => b.rank - a.rank)
    .slice(0, 6)
    .map((entry) => entry.word);
}

export interface ResumePendingScreenProps {
  resume: ResumeDTO;
  kind: ActionType;
  error: string;
  retry: () => void;
}

export default function ResumePendingScreen({
  resume,
  kind,
  error,
  retry,
}: ResumePendingScreenProps) {
  const content = copy[kind];
  const isRoast = kind === 'roast';
  const words = error ? [] : resumeWords(resume.extractedText);
  const ext = (resume.title.split('.').pop() || 'PDF').toUpperCase();

  return (
    <main className="resume-pending" data-kind={kind}>
      <div className="resume-pending__shell">
        <header className="resume-pending__header">
          <a href="#/" className="resume-pending__brand" aria-label="Intraview home">
            intraview<span>.</span>
          </a>
          <a href="#/" className="resume-pending__back">
            Back to upload
          </a>
        </header>

        <section className="resume-pending__card" aria-labelledby="resume-pending-heading">
          {isRoast && (
            <div className="resume-pending__ticket-bar" aria-hidden="true">
              <div className="resume-pending__ticket-tag">
                <img src={roastAccentImg} alt="" className="resume-pending__ticket-emblem" />
                <span>ROAST MODE // LIVE</span>
              </div>
              <div className="resume-pending__rivets">
                <span />
                <span />
                <span />
              </div>
            </div>
          )}

          <div className="resume-pending__content">
            <h1 id="resume-pending-heading">{error ? content.error : content.heading}</h1>
            {error ? <p role="alert">{error}</p> : <p>{content.detail}</p>}

            <div className="resume-pending__status">
              <div className="resume-pending__file">
                <span aria-hidden="true">{ext}</span>
                <bdi>{resume.title}</bdi>
              </div>
              {error ? (
                <button type="button" onClick={retry}>
                  Try again
                </button>
              ) : (
                <div role="status" className="resume-pending__progress">
                  <div className="resume-pending__track" aria-hidden="true" />
                  <span>{content.status}…</span>
                </div>
              )}
            </div>
          </div>

          <div
            className="resume-pending__art"
            aria-hidden="true"
            data-resume-words={words.length > 0}
          >
            {isRoast && (
              <>
                <span className="resume-pending__notch resume-pending__notch--top" />
                <span className="resume-pending__notch resume-pending__notch--bottom" />
              </>
            )}
            <div className="resume-pending__art-grid" />
            <div className="resume-pending__spark resume-pending__spark--top" />
            <div className="resume-pending__spark resume-pending__spark--bottom" />
            {isRoast && (
              <div className="resume-pending__resume-sticker">
                <img src={resumeThumbImg} alt="" />
                <span>TARGET.{ext}</span>
              </div>
            )}
            <div className="resume-pending__illustration">
              <img
                src={isRoast ? pendingRoastGif : pendingImproveGif}
                alt=""
                className="resume-pending__gif"
              />
            </div>
            {words.length > 0 && (
              <div className="resume-pending__words">
                {words.map((word) => (
                  <span className="resume-pending__word" key={word}>
                    {word}
                  </span>
                ))}
              </div>
            )}
          </div>
        </section>
      </div>
    </main>
  );
}
