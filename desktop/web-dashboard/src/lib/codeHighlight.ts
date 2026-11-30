export const CODE_HIGHLIGHT_PRESETS = [
  { id: 'github', label: 'GitHub（默认）' },
  { id: 'one', label: 'One' },
  { id: 'catppuccin', label: 'Catppuccin' },
] as const;

export type CodeHighlightPreset = (typeof CODE_HIGHLIGHT_PRESETS)[number]['id'];

export type CodeHighlightPreference = {
  enabled: boolean;
  preset: CodeHighlightPreset;
};

export const DEFAULT_CODE_HIGHLIGHT: CodeHighlightPreference = {
  enabled: true,
  preset: 'github',
};
