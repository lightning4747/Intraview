# ADR 0008: Client-Side PDF Export vs Server Rendering

## Status
Accepted

## Context
Users want to export their resume roast, improvement suggestions, or interview evaluation report as a PDF.

## Decision
Render a dedicated print stylesheet (`@media print`) in the React frontend and trigger the browser's native print-to-PDF dialog (`window.print()`).

## Alternatives Considered
- **Headless Chromium / Playwright in the worker**: Consumes 300+ MB of RAM on Render Free (512 MB limit), bloats the Docker image, and introduces another timeout/OOM failure mode.
- **Server-side PDF library (ReportLab / WeasyPrint)**: Duplicates layout styling in Python/Go and requires maintaining a separate template whenever the UI changes.

## Consequences
- **Positive**: Zero server memory, zero extra dependencies, instant export, and identical typography/layout to the web UI.
- **Negative**: Output formatting depends slightly on the user's browser print engine.
