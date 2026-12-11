import { type CSSProperties, type ReactNode, useEffect, useRef } from 'react';
import type { ImproveSuggestion } from '../api/types';
import {
  type ComposedResume,
  type ResumeBlock,
  type ResumeChange,
  composeResume,
  resumeBlocks,
} from '../shared/resumeDocument';
import {
  type ResumeTemplate,
  type ResumeTemplateId,
  resumePage,
  resumeTemplates,
} from '../shared/resumeTemplates';

function paperStyles(template: ResumeTemplate): CSSProperties {
  const scale = (points: number) => `${(points / resumePage.width) * 100}cqw`;
  const styles: Record<string, string | number> = {
    '--paper-family': template.family,
    '--paper-margin': scale(template.margin),
    '--paper-gap': scale(template.gap),
    '--paper-name-align': template.nameAlign || 'left',
    '--paper-top-rule': template.topRule || 'transparent',
    '--paper-section-rule': template.sectionRule || 'transparent',
  };
  for (const [name, rule] of Object.entries(template.styles)) {
    styles[`--paper-${name}-size`] = scale(rule.size);
    styles[`--paper-${name}-line`] = rule.height / rule.size;
    styles[`--paper-${name}-color`] = rule.color;
    styles[`--paper-${name}-before`] = scale(rule.before);
    styles[`--paper-${name}-after`] = scale(rule.after);
  }
  return styles as CSSProperties;
}

function highlightedText(
  block: ResumeBlock,
  changes: readonly ResumeChange[],
  draft: number | null,
): ReactNode[] {
  const end = block.start + block.text.length;
  const parts: ReactNode[] = [];
  let cursor = block.start;
  for (const change of changes) {
    if (change.start >= end) break;
    if (change.end <= block.start) continue;
    const start = Math.max(change.start, block.start);
    const stop = Math.min(change.end, end);
    parts.push(block.text.slice(cursor - block.start, start - block.start));
    parts.push(
      <mark key={change.index} data-rewrite={change.index} data-draft={draft === change.index}>
        {block.text.slice(start - block.start, stop - block.start)}
      </mark>,
    );
    cursor = stop;
  }
  parts.push(block.text.slice(cursor - block.start));
  return parts;
}

export interface ResumePreviewProps {
  text: string;
  suggestions: readonly ImproveSuggestion[];
  accepted: readonly number[];
  draft: number | null;
  mode: 'original' | 'revised';
  onMode: (mode: 'original' | 'revised') => void;
  templateId: ResumeTemplateId;
  onTemplate: (templateId: ResumeTemplateId) => void;
  acceptDraft: (index: number) => void;
  clearDraft: () => void;
  target: { index: number } | null;
}

export default function ResumePreview({
  text,
  suggestions,
  accepted,
  draft,
  mode,
  onMode,
  templateId,
  onTemplate,
  acceptDraft,
  clearDraft,
  target,
}: ResumePreviewProps) {
  const viewport = useRef<HTMLDivElement | null>(null);
  const original = mode === 'original';
  const indexes = original ? [] : draft === null ? accepted : [...accepted, draft];

  let composed: ComposedResume;
  try {
    composed = composeResume(text, suggestions, indexes);
  } catch {
    composed = { text, changes: [] };
  }
  const blocks = resumeBlocks(composed.text);

  useEffect(() => {
    if (original || !target) return;
    const area = viewport.current;
    const highlight = area?.querySelector<HTMLElement>(`[data-rewrite="${target.index}"]`);
    if (highlight && area && area.clientHeight) {
      area.scrollTop += highlight.getBoundingClientRect().top - area.getBoundingClientRect().top - 40;
    }
  }, [original, target, templateId]);

  return (
    <aside className="resume-preview" id="resume-preview" aria-labelledby="resume-preview-title">
      <div className="resume-preview__toolbar">
        <h2 id="resume-preview-title">Resume preview</h2>
        <div className="resume-preview__modes" role="group" aria-label="Resume version">
          <button type="button" aria-pressed={original} onClick={() => onMode('original')}>
            Original text
          </button>
          <button type="button" aria-pressed={!original} onClick={() => onMode('revised')}>
            Revised
          </button>
        </div>
      </div>

      <div className="resume-preview__layouts" role="group" aria-label="Resume layout">
        {(Object.entries(resumeTemplates) as [ResumeTemplateId, ResumeTemplate][]).map(
          ([id, template]) => (
            <button
              key={id}
              type="button"
              aria-pressed={id === templateId}
              onClick={() => onTemplate(id)}
            >
              {template.label}
            </button>
          ),
        )}
      </div>

      <div className="resume-preview__status">
        <span role="status">
          {original
            ? 'Showing the uploaded resume text'
            : draft !== null
              ? 'Accept this previewed rewrite to include it in your PDF.'
              : accepted.length
                ? 'Highlighted text will appear in your PDF.'
                : 'Accept a rewrite to see it here.'}
        </span>
        {!original && draft !== null && (
          <div>
            <button type="button" onClick={clearDraft}>
              Clear preview
            </button>
            <button type="button" onClick={() => acceptDraft(draft)}>
              Accept rewrite
            </button>
          </div>
        )}
      </div>

      <div
        className="resume-preview__viewport"
        ref={viewport}
        tabIndex={0}
        aria-label="Resume document"
      >
        <div
          className="resume-preview__paper"
          data-template={templateId}
          style={paperStyles(resumeTemplates[templateId])}
        >
          {blocks.map((block) => {
            if (block.type === 'space') {
              return <div className="resume-paper__space" key={block.start} aria-hidden="true" />;
            }
            const Element = block.type === 'text' ? 'p' : 'h3';
            return (
              <Element key={block.start} className={`resume-paper__${block.type}`}>
                {highlightedText(block, composed.changes, draft)}
              </Element>
            );
          })}
        </div>
      </div>
    </aside>
  );
}
