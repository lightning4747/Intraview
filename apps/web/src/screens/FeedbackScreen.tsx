import { useEffect, useRef } from 'react';
import { useInterviewQuery } from '../api/queries';
import type { InterviewDTO } from '../api/types';

export interface FeedbackScreenProps {
  interview: InterviewDTO;
}

export default function FeedbackScreen({ interview: initialInterview }: FeedbackScreenProps) {
  const transcriptRef = useRef<HTMLElement | null>(null);
  const shouldPoll =
    initialInterview.status !== 'COMPLETED' && initialInterview.status !== 'REFUNDED';
  const liveQuery = useInterviewQuery(initialInterview.id, shouldPoll);
  const interview = liveQuery.data ?? initialInterview;

  useEffect(() => {
    let closed: HTMLDetailsElement[] = [];
    const expand = () => {
      closed = [
        ...(transcriptRef.current?.querySelectorAll<HTMLDetailsElement>(
          'details:not([open])',
        ) ?? []),
      ];
      closed.forEach((item) => {
        item.open = true;
      });
    };
    const restore = () => {
      closed.forEach((item) => {
        item.open = false;
      });
    };
    window.addEventListener('beforeprint', expand);
    window.addEventListener('afterprint', restore);
    return () => {
      window.removeEventListener('beforeprint', expand);
      window.removeEventListener('afterprint', restore);
    };
  }, []);

  const evaluation = interview.evaluationScores;
  const turns = interview.transcript ?? [];
  const isRefunded =
    interview.status === 'REFUNDED' ||
    interview.status === 'FAILED_NO_WORKER' ||
    interview.status === 'ABANDONED_DISCONNECT';

  return (
    <main className="intraview-panel intraview-feedback">
      <p className="intraview-kicker">AI INTERVIEW · FEEDBACK</p>
      <h1>Interview feedback</h1>
      <p>
        {interview.answerCount} {interview.answerCount === 1 ? 'answer' : 'answers'} saved ·{' '}
        Status: {interview.status}
      </p>

      {isRefunded ? (
        <p role="status">
          {interview.status === 'FAILED_NO_WORKER'
            ? 'No voice worker was available to start this interview. Your credit is being refunded.'
            : interview.status === 'ABANDONED_DISCONNECT'
              ? 'The interview disconnected before any answer was saved. Your credit is being refunded.'
              : 'You ended before saving an answer or the session was refunded. No interview credit was used.'}
        </p>
      ) : evaluation ? (
        <>
          <p className="intraview-score">
            {evaluation.overallScore}
            <span>/10</span>
          </p>
          <p>{evaluation.summary}</p>

          {evaluation.strengths.length > 0 && (
            <section>
              <h2>What worked</h2>
              <ul>
                {evaluation.strengths.map((item, i) => (
                  <li key={i}>{item}</li>
                ))}
              </ul>
            </section>
          )}

          {evaluation.improvements.length > 0 && (
            <section>
              <h2>What to improve</h2>
              <ul>
                {evaluation.improvements.map((item, i) => (
                  <li key={i}>{item}</li>
                ))}
              </ul>
            </section>
          )}

          {evaluation.questionNotes.length > 0 && (
            <section>
              <h2>Question notes</h2>
              <ul>
                {evaluation.questionNotes.map((note, i) => (
                  <li key={i}>
                    <strong>
                      Q{note.questionIndex + 1} ({note.score}/10):
                    </strong>{' '}
                    {note.feedback}
                  </li>
                ))}
              </ul>
            </section>
          )}
        </>
      ) : (
        <p role="status">Preparing your evaluation feedback…</p>
      )}

      {turns.length > 0 && (
        <section className="feedback-transcript" ref={transcriptRef}>
          <h2>Your interview transcript</h2>
          {turns.map((turn, i) => (
            <details key={i}>
              <summary>
                {turn.questionIndex + 1}. {turn.question}
              </summary>
              <p>{turn.answer}</p>
            </details>
          ))}
        </section>
      )}

      <div className="intraview-actions">
        {interview.answerCount > 0 && (
          <button type="button" onClick={() => window.print()}>
            Print or save PDF
          </button>
        )}
        <a href="#/setup">Practice again</a>
        <a href="#/">Back to upload</a>
      </div>
    </main>
  );
}
