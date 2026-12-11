export interface ResumeSuggestionInput {
  section: string;
  reason: string;
  before: string;
  after: string;
}

export interface ResumeChange {
  index: number;
  start: number;
  end: number;
}

export interface ComposedResume {
  text: string;
  changes: ResumeChange[];
}

export interface ResumeBlock {
  type: 'space' | 'section' | 'name' | 'text';
  text: string;
  start: number;
}

const sectionHeading =
  /^(professional summary|summary|professional profile|profile|career objective|objective|professional experience|work experience|relevant experience|employment history|work history|experience|education|technical skills|skills|selected projects|personal projects|projects|certifications|professional development|publications|awards|achievements|volunteer experience|volunteering|languages|interests)(:|(?=\s|$))/i;

export function composeResume(
  source: string,
  suggestions: readonly ResumeSuggestionInput[],
  indexes: readonly number[],
): ComposedResume {
  const edits = indexes
    .map((index) => {
      const suggestion = suggestions[index];
      if (!suggestion) {
        throw new RangeError(`Missing suggestion at index ${index}.`);
      }
      return {
        index,
        before: suggestion.before,
        after: suggestion.after,
        offset: source.indexOf(suggestion.before),
      };
    })
    .sort((left, right) => left.offset - right.offset);

  let cursor = 0;
  let text = '';
  const changes: ResumeChange[] = [];

  for (const { index, before, after, offset } of edits) {
    if (offset < cursor || source.lastIndexOf(before) !== offset) {
      throw new RangeError('The selected rewrite no longer has a unique position in the resume.');
    }
    text += source.slice(cursor, offset);
    const start = text.length;
    text += after;
    changes.push({ index, start, end: text.length });
    cursor = offset + before.length;
  }

  return { text: text + source.slice(cursor), changes };
}

export function resumeBlocks(text: string): ResumeBlock[] {
  const blocks: ResumeBlock[] = [];
  let position = 0;

  for (const [index, line] of text.split('\n').entries()) {
    const trimmed = line.trim();
    const start = position + line.length - line.trimStart().length;
    position += line.length + 1;

    if (!trimmed) {
      const last = blocks.at(-1);
      if (last && last.type !== 'space') {
        blocks.push({ type: 'space', text: '', start });
      }
      continue;
    }

    const heading = sectionHeading.exec(trimmed);
    if (heading) {
      const headingText = heading[0];
      blocks.push({ type: 'section', text: headingText, start });
      const remainder = trimmed.slice(headingText.length);
      const rest = remainder.trimStart();
      if (rest) {
        blocks.push({
          type: 'text',
          text: rest,
          start: start + trimmed.length - rest.length,
        });
      }
      continue;
    }

    const looksLikeName =
      index === 0 &&
      /^[\p{L}\p{M}.’' -]{1,64}$/u.test(trimmed) &&
      trimmed.split(/\s+/).length <= 7 &&
      !trimmed.endsWith('.');
    blocks.push({ type: looksLikeName ? 'name' : 'text', text: trimmed, start });
  }

  return blocks;
}
