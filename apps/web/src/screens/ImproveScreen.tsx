import { useEffect, useRef, useState } from 'react';
import type { ImproveResult, ResumeDTO } from '../api/types';
import DotGrid from '../components/DotGrid';
import {
  type ResumeTemplateId,
  defaultResumeTemplate,
  resumeTemplates,
} from '../shared/resumeTemplates';
import ResumePreview from './ResumePreview';
import './ImproveScreen.css';

const sections: [string, RegExp][] = [
  ['Summary', /^(summary|profile|objective|professional summary)\b/i],
  ['Experience', /^(experience|work experience|employment|professional experience|internships?)\b/i],
  ['Projects', /^(projects?|personal projects|selected projects)\b/i],
  ['Skills', /^(skills|technical skills|tech stack|technologies)\b/i],
  ['Education', /^(education|academic background|coursework)\b/i],
  ['Certifications', /^(certifications?|licenses|credentials)\b/i],
  ['Formatting', /^formatting\b/i],
];

function sectionLabel(value: string): string {
  const heading = value.trim();
  return sections.find(([, pattern]) => pattern.test(heading))?.[0] ?? 'Other';
}

type ChoiceState = Record<number, 'accepted' | 'skipped' | undefined>;

export interface ImproveScreenProps {
  resume: ResumeDTO;
  result: ImproveResult;
}

export default function ImproveScreen({ resume, result }: ImproveScreenProps) {
  const storageKey = `intraview-edits-${resume.id}`;
  const workspaceRef = useRef<HTMLDivElement | null>(null);

  const [filter, setFilter] = useState('All');
  const [choice, setChoice] = useState<ChoiceState>(() => {
    try {
      const saved = JSON.parse(sessionStorage.getItem(storageKey) || 'null') as {
        choice?: Record<string, string>;
      } | null;
      if (!saved?.choice) return {};
      const valid: ChoiceState = {};
      for (const [key, val] of Object.entries(saved.choice)) {
        const idx = Number(key);
        if (result.suggestions[idx] && (val === 'accepted' || val === 'skipped')) {
          valid[idx] = val;
        }
      }
      return valid;
    } catch {
      return {};
    }
  });
  const [template, setTemplate] = useState<ResumeTemplateId>(() => {
    try {
      const saved = JSON.parse(sessionStorage.getItem(storageKey) || 'null') as {
        template?: string;
      } | null;
      if (saved?.template && Object.hasOwn(resumeTemplates, saved.template)) {
        return saved.template as ResumeTemplateId;
      }
    } catch {
      /* ignore */
    }
    return defaultResumeTemplate;
  });

  const [draft, setDraft] = useState<number | null>(null);
  const [previewTarget, setPreviewTarget] = useState<{ index: number } | null>(null);
  const [previewMode, setPreviewMode] = useState<'original' | 'revised'>('revised');
  const [mobileView, setMobileView] = useState<'review' | 'preview'>('review');

  useEffect(() => {
    try {
      sessionStorage.setItem(storageKey, JSON.stringify({ choice, template }));
    } catch {
      /* Keep in memory. */
    }
  }, [choice, template, storageKey]);

  const accepted = result.suggestions.flatMap((_, index) =>
    choice[index] === 'accepted' ? [index] : [],
  );

  function decide(index: number, decision: 'accepted' | 'skipped') {
    const next = choice[index] === decision ? undefined : decision;
    setChoice((prev) => ({ ...prev, [index]: next }));
    setDraft(null);
    if (next === 'accepted') {
      setPreviewMode('revised');
      setPreviewTarget({ index });
    }
  }

  function showRewrite(index: number) {
    const mobile = window.matchMedia('(max-width: 860px)').matches;
    setDraft(choice[index] === 'accepted' ? null : index);
    setPreviewMode('revised');
    setPreviewTarget({ index });
    if (mobile) {
      setMobileView('preview');
      requestAnimationFrame(() => {
        workspaceRef.current?.scrollIntoView({ block: 'start' });
      });
    }
  }

  const suggestions = result.suggestions.map((item, index) => ({
    ...item,
    index,
    section: sectionLabel(item.section),
  }));
  const counts = new Map<string, number>([['All', suggestions.length]]);
  for (const { section } of suggestions) {
    counts.set(section, (counts.get(section) ?? 0) + 1);
  }
  const reviewed = suggestions.filter(({ index }) => Boolean(choice[index])).length;
  const acceptedLabel = `${accepted.length} ${accepted.length === 1 ? 'accepted rewrite' : 'accepted rewrites'}`;
  const ext = (resume.title.split('.').pop() || 'PDF').toUpperCase();

  return (
    <main className="improve-workspace">
      <DotGrid
        className="improve-dots"
        dotSize={3.5}
        gap={18}
        baseColor="#C8C8C0"
        activeColor="#FFD23F"
        proximity={130}
        shockRadius={220}
        shockStrength={4}
        swell={1.4}
        opacity={0.7}
        style={{ position: 'absolute', inset: '0', pointerEvents: 'none' }}
      />
      <div className="improve-shell">
        <header className="improve-top">
          <a className="improve-button" href="#/">
            New upload
          </a>
          <div className="improve-file" title={resume.title}>
            <span aria-hidden="true">{ext}</span>
            <bdi>{resume.title}</bdi>
          </div>
          <button
            className="improve-button improve-button--primary"
            type="button"
            onClick={() => window.print()}
          >
            Download PDF
          </button>
        </header>

        <div className="improve-intro">
          <span className="improve-eyebrow">IMPROVE MY RESUME</span>
          <h1>Improve your resume</h1>
          <p>
            {result.summary || 'Review each rewrite in context, then print or save the PDF version you want.'}
          </p>
        </div>

        <div ref={workspaceRef}>
          <div className="improve-mobile-views" role="group" aria-label="Workspace view">
            <button
              type="button"
              aria-pressed={mobileView === 'review'}
              onClick={() => setMobileView('review')}
            >
              Review
            </button>
            <button
              type="button"
              aria-pressed={mobileView === 'preview'}
              onClick={() => setMobileView('preview')}
            >
              Resume preview
            </button>
          </div>

          <div className="improve-review" data-mobile-view={mobileView}>
            <section className="improve-editor" aria-labelledby="improve-suggestions-heading">
              <header className="improve-editor__header">
                <h2 id="improve-suggestions-heading">Suggested rewrites</h2>
                <div role="status">
                  {reviewed} of {suggestions.length} reviewed · {acceptedLabel}
                </div>
                {suggestions.length > 0 && (
                  <div className="improve-progress" aria-hidden="true">
                    <div style={{ width: `${(reviewed / suggestions.length) * 100}%` }} />
                  </div>
                )}
              </header>

              {counts.size > 1 && (
                <div className="improve-filters" role="group" aria-label="Filter suggestions">
                  {Array.from(counts, ([label, count]) => (
                    <button
                      className="improve-filter"
                      key={label}
                      type="button"
                      aria-pressed={filter === label}
                      onClick={() => setFilter(label)}
                    >
                      {label}
                      <span>{count}</span>
                    </button>
                  ))}
                </div>
              )}

              <div className="improve-suggestions">
                {suggestions.length === 0 && (
                  <p>No specific rewrites were suggested for this resume.</p>
                )}
                {suggestions
                  .filter((item) => filter === 'All' || item.section === filter)
                  .map((item) => {
                    const status = choice[item.index];
                    const active = previewMode === 'revised' && draft === item.index;
                    return (
                      <article
                        key={item.index}
                        className="improve-suggestion"
                        data-accepted={status === 'accepted'}
                      >
                        <header>
                          <h3>{item.section}</h3>
                          {status && <span>{status === 'accepted' ? 'Accepted' : 'Skipped'}</span>}
                        </header>
                        <div className="improve-comparison">
                          <div>
                            <strong>Before</strong>
                            <p>{item.before}</p>
                          </div>
                          <div>
                            <strong>Suggested</strong>
                            <p>{item.after}</p>
                          </div>
                        </div>
                        <p className="improve-why">{item.reason}</p>
                        <div className="improve-suggestion__actions">
                          <button
                            type="button"
                            className="improve-button"
                            aria-controls="resume-preview"
                            onClick={() => showRewrite(item.index)}
                          >
                            {active || status === 'accepted' ? 'Show in preview' : 'Preview edit'}
                          </button>
                          <div>
                            <button
                              type="button"
                              className="improve-button"
                              onClick={() => decide(item.index, 'skipped')}
                            >
                              {status === 'skipped' ? 'Undo skip' : 'Skip'}
                            </button>
                            <button
                              type="button"
                              className={`improve-button${status === 'accepted' ? '' : ' improve-button--primary'}`}
                              onClick={() => decide(item.index, 'accepted')}
                            >
                              {status === 'accepted' ? 'Undo accept' : 'Accept'}
                            </button>
                          </div>
                        </div>
                      </article>
                    );
                  })}
              </div>
            </section>

            <ResumePreview
              text={resume.extractedText}
              suggestions={result.suggestions}
              accepted={accepted}
              draft={draft}
              mode={previewMode}
              target={previewTarget}
              templateId={template}
              onTemplate={setTemplate}
              acceptDraft={(index) => decide(index, 'accepted')}
              clearDraft={() => {
                setDraft(null);
                setPreviewTarget(null);
              }}
              onMode={(nextMode) => {
                setPreviewMode(nextMode);
                setDraft(null);
                setPreviewTarget(null);
              }}
            />
          </div>
        </div>
      </div>
    </main>
  );
}
