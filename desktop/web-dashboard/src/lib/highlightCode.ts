import { codeToTokens, isSupportedLanguage, type Theme } from '@pierre/highlights';
import githubLight from '@pierre/highlights/themes/github-light-high-contrast';
import githubDark from '@pierre/highlights/themes/github-dark';
import oneLight from '@pierre/highlights/themes/one-light';
import oneDark from '@pierre/highlights/themes/one-dark-pro';
import catppuccinLight from '@pierre/highlights/themes/catppuccin-latte';
import catppuccinDark from '@pierre/highlights/themes/catppuccin-mocha';
import { DEFAULT_CODE_HIGHLIGHT, type CodeHighlightPreset } from './codeHighlight';

function withSyntaxColors(theme: Theme, colors: Record<string, string>): Theme {
  const syntax = Object.fromEntries(Object.entries(theme.style.syntax ?? {}).map(([scope, style]) => {
    if (typeof style === 'string') return [scope, colors[style.toLowerCase()] ?? style];
    const color = style.color && colors[style.color.toLowerCase()];
    return [scope, color ? { ...style, color } : style];
  }));
  return { ...theme, style: { ...theme.style, syntax } };
}

// Keep the theme hues while giving low-contrast tokens enough contrast on the dashboard code surface.
const themes = {
  github: {
    light: githubLight,
    dark: withSyntaxColors(githubDark, { '#6a737d': '#86929f' }),
  },
  one: {
    light: withSyntaxColors(oneLight, {
      '#0184bc': '#066390',
      '#4078f2': '#285dc7',
      '#50a14f': '#2b7029',
      '#986801': '#815701',
      '#9d9d9f': '#666669',
      '#a0a1a7': '#606269',
      '#c18401': '#8b5706',
      '#e45649': '#b12f27',
    }),
    dark: withSyntaxColors(oneDark, { '#4d5970': '#8b98ab' }),
  },
  catppuccin: {
    light: withSyntaxColors(catppuccinLight, {
      '#04a5e5': '#086a99',
      '#179299': '#07646a',
      '#1e66f5': '#1558cf',
      '#209fb5': '#067084',
      '#40a02b': '#2b7020',
      '#7287fd': '#4b5dc5',
      '#7c7f93': '#5d6076',
      '#8c8fa1': '#5e6274',
      '#9ca0b0': '#606475',
      '#dc8a78': '#944e41',
      '#dd7878': '#a34444',
      '#df8e1d': '#8b550a',
      '#e64553': '#b91d34',
      '#ea76cb': '#a12d84',
      '#fe640b': '#a34208',
    }),
    dark: withSyntaxColors(catppuccinDark, { '#6c7086': '#9599b0' }),
  },
} satisfies Record<CodeHighlightPreset, { light: Theme; dark: Theme }>;

export function highlightCode(text: string, language: string, preset: CodeHighlightPreset = DEFAULT_CODE_HIGHLIGHT.preset) {
  if (!isSupportedLanguage(language) || language === 'ansi') return undefined;
  return codeToTokens(text, {
    lang: language,
    themes: themes[preset],
    defaultColor: false,
    tokenizeMaxLineLength: 64 * 1024,
  }).tokens;
}
