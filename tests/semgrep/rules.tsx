import React from 'react';

export function UnsafeRender({ html }: { html: string }) {
  // ruleid: intraview-no-dangerously-set-inner-html
  return <div dangerouslySetInnerHTML={{ __html: html }} />;
}

export function SafeRender({ text }: { text: string }) {
  // ok: intraview-no-dangerously-set-inner-html
  return <div>{text}</div>;
}
