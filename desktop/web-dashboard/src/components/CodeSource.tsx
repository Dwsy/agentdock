import { Fragment, memo, useEffect, useState, type CSSProperties } from 'react';
import type { ThemedToken } from '@pierre/highlights';
import type { CodeHighlightPreset } from '../lib/codeHighlight';
import { useCodeHighlight } from './CodeHighlightProvider';

const MAX_HIGHLIGHT_CHARS = 80_000;
const MAX_HIGHLIGHT_LINES = 1500;

export function fileLanguage(path?: string) {
  const name = path?.split(/[\\/]/).pop()?.toLowerCase();
  return name?.match(/[^.]+$/)?.[0];
}

export function useCodeTokens(text: string, language?: string) {
  const { preference: { enabled, preset } } = useCodeHighlight();
  const [highlight, setHighlight] = useState<{ text: string; language: string; preset: CodeHighlightPreset; lines: ThemedToken[][] }>();
  const tooLarge = text.length > MAX_HIGHLIGHT_CHARS || text.split('\n', MAX_HIGHLIGHT_LINES + 1).length > MAX_HIGHLIGHT_LINES;

  useEffect(() => {
    if (!enabled || !text || !language || tooLarge) return;
    let active = true;
    import('../lib/highlightCode').then(({ highlightCode }) => {
      if (!active) return;
      const lines = highlightCode(text, language, preset);
      if (lines) setHighlight({ text, language, preset, lines });
    }).catch(() => { /* Keep the original plaintext if the highlighter is unavailable. */ });
    return () => { active = false; };
  }, [enabled, text, language, preset, tooLarge]);

  return enabled && !tooLarge && highlight?.text === text && highlight.language === language && highlight.preset === preset
    ? highlight.lines
    : undefined;
}

export const CodeTokens = memo(function CodeTokens({ text, tokens }: { text: string; tokens?: ThemedToken[] }) {
  // The engine omits CR from CRLF. Keep line endings and fall back if tokens ever omit other text.
  const ending = text.endsWith('\r') ? '\r' : '';
  if (!tokens?.length || tokens.map(({ content }) => content).join('') + ending !== text) return text;
  return <>{tokens.map(({ content, offset, htmlStyle }) => (
    <span key={offset} className="code-token" style={{
      '--hls-light': htmlStyle?.['--hls-light'],
      '--hls-dark': htmlStyle?.['--hls-dark'],
    } as CSSProperties}>{content}</span>
  ))}{ending}</>;
});

export const CodeSource = memo(function CodeSource({ text, language, className }: { text: string; language?: string; className: string }) {
  const tokens = useCodeTokens(text, language);
  return (
    <pre className={className}><code>{tokens ? text.split('\n').map((line, i) => (
      <Fragment key={i}>{i > 0 && '\n'}<CodeTokens text={line} tokens={tokens[i]} /></Fragment>
    )) : text}</code></pre>
  );
});
