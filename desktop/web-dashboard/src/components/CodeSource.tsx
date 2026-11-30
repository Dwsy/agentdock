import { Fragment, useEffect, useState, type CSSProperties } from 'react';
import type { ThemedToken } from '@pierre/highlights';
import type { CodeHighlightPreset } from '../lib/codeHighlight';
import { useCodeHighlight } from './CodeHighlightProvider';

export function fileLanguage(path?: string) {
  const name = path?.split(/[\\/]/).pop()?.toLowerCase();
  return name?.match(/[^.]+$/)?.[0];
}

export function useCodeTokens(text: string, language?: string) {
  const { preference: { enabled, preset } } = useCodeHighlight();
  const [highlight, setHighlight] = useState<{ text: string; language: string; preset: CodeHighlightPreset; lines: ThemedToken[][] }>();

  useEffect(() => {
    if (!enabled || !text || !language) return;
    let active = true;
    import('../lib/highlightCode').then(({ highlightCode }) => {
      if (!active) return;
      const lines = highlightCode(text, language, preset);
      if (lines) setHighlight({ text, language, preset, lines });
    }).catch(() => { /* Keep the original plaintext if the highlighter is unavailable. */ });
    return () => { active = false; };
  }, [enabled, text, language, preset]);

  return enabled && highlight?.text === text && highlight.language === language && highlight.preset === preset
    ? highlight.lines
    : undefined;
}

export function CodeTokens({ text, tokens }: { text: string; tokens?: ThemedToken[] }) {
  // The engine omits CR from CRLF. Keep line endings and fall back if tokens ever omit other text.
  const ending = text.endsWith('\r') ? '\r' : '';
  if (!tokens?.length || tokens.map(({ content }) => content).join('') + ending !== text) return text;
  return <>{tokens.map(({ content, offset, htmlStyle }) => (
    <span key={offset} className="code-token" style={{
      '--hls-light': htmlStyle?.['--hls-light'],
      '--hls-dark': htmlStyle?.['--hls-dark'],
    } as CSSProperties}>{content}</span>
  ))}{ending}</>;
}

export function CodeSource({ text, language, className }: { text: string; language?: string; className: string }) {
  const tokens = useCodeTokens(text, language);
  return (
    <pre className={className}><code>{tokens ? text.split('\n').map((line, i) => (
      <Fragment key={i}>{i > 0 && '\n'}<CodeTokens text={line} tokens={tokens[i]} /></Fragment>
    )) : text}</code></pre>
  );
}
