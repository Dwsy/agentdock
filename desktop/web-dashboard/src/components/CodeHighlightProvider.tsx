import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from 'react';
import {
  CODE_HIGHLIGHT_PRESETS,
  DEFAULT_CODE_HIGHLIGHT,
  type CodeHighlightPreference,
} from '../lib/codeHighlight';

const STORAGE_KEY = 'agentdock:view:code-highlight';

type CodeHighlightContextValue = {
  preference: CodeHighlightPreference;
  setPreference: (next: CodeHighlightPreference) => void;
  storageError: boolean;
};

const CodeHighlightContext = createContext<CodeHighlightContextValue | null>(null);

function readPreference(): CodeHighlightPreference {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw !== null) {
      const saved: Partial<Record<keyof CodeHighlightPreference, unknown>> | null = JSON.parse(raw);
      return {
        enabled: typeof saved?.enabled === 'boolean' ? saved.enabled : DEFAULT_CODE_HIGHLIGHT.enabled,
        preset: CODE_HIGHLIGHT_PRESETS.find(({ id }) => id === saved?.preset)?.id ?? DEFAULT_CODE_HIGHLIGHT.preset,
      };
    }
  } catch {
    // A malformed entry or unavailable storage should still allow in-memory preferences.
  }
  return DEFAULT_CODE_HIGHLIGHT;
}

export function CodeHighlightProvider({ children }: { children: ReactNode }) {
  const [preference, updatePreference] = useState(readPreference);
  const [storageError, setStorageError] = useState(false);
  const setPreference = useCallback((next: CodeHighlightPreference) => {
    updatePreference(next);
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
      setStorageError(false);
    } catch {
      setStorageError(true);
    }
  }, []);
  const value = useMemo(() => ({ preference, setPreference, storageError }), [preference, setPreference, storageError]);

  return <CodeHighlightContext.Provider value={value}>{children}</CodeHighlightContext.Provider>;
}

export function useCodeHighlight() {
  const value = useContext(CodeHighlightContext);
  if (!value) throw new Error('useCodeHighlight requires a CodeHighlightProvider');
  return value;
}
