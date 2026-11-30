import { useState } from 'react';
import { CodeXml } from 'lucide-react';
import { CODE_HIGHLIGHT_PRESETS, DEFAULT_CODE_HIGHLIGHT, type CodeHighlightPreset } from '../lib/codeHighlight';
import { Panel } from '../ui';
import { useCodeHighlight } from './CodeHighlightProvider';
import { CodeSource } from './CodeSource';

const samples = {
  typescript: {
    label: 'TypeScript',
    text: `// 读取追踪配置
const limit = 10;

export function label(name: string) {
  return \`\${name}: \${limit} 条记录\`;
}`,
  },
  go: {
    label: 'Go',
    text: `// 检查服务状态
package agentdock

func Healthy(status int) bool {
    return status == 200
}`,
  },
  bash: {
    label: 'Bash',
    text: `# 查看工作区状态
set -euo pipefail

if [[ -d .git ]]; then
  git status --short
fi`,
  },
  json: {
    label: 'JSON',
    text: `{
  "service": "agentdock",
  "tracing": true,
  "limit": 10,
  "filters": ["read_file", "file_edit"]
}`,
  },
};

type PreviewLanguage = keyof typeof samples;
const selectClass = 'min-h-11 rounded-lg border border-input bg-popover px-2.5 py-2 text-sm text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring sm:min-h-9';

export default function CodeHighlightSettings() {
  const { preference, setPreference, storageError } = useCodeHighlight();
  const [language, setLanguage] = useState<PreviewLanguage>('typescript');
  const isDefault = preference.enabled && preference.preset === DEFAULT_CODE_HIGHLIGHT.preset;

  return (
    <Panel className="p-4 sm:p-5">
      <section aria-labelledby="code-highlight-title">
        <div className="mb-4 flex items-center gap-2">
          <CodeXml size={16} className="shrink-0 text-muted-foreground" aria-hidden="true" />
          <h2 id="code-highlight-title" className="text-base font-semibold">代码高亮</h2>
        </div>

        <div className="grid gap-4 md:grid-cols-[minmax(0,14rem)_minmax(0,1fr)] md:gap-6">
          <div className="min-w-0 space-y-3">
            <label className="flex min-h-11 cursor-pointer items-center justify-between gap-3 rounded-lg border border-border/60 px-3 text-sm font-medium">
              启用语法高亮
              <input
                type="checkbox"
                role="switch"
                checked={preference.enabled}
                onChange={(event) => setPreference({ ...preference, enabled: event.currentTarget.checked })}
                className="peer sr-only"
              />
              <span aria-hidden="true" className="flex h-6 w-11 shrink-0 items-center rounded-full border border-input bg-muted p-0.5 peer-checked:border-primary peer-checked:bg-primary peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 peer-focus-visible:outline-ring">
                <span className={`size-[18px] rounded-full ${preference.enabled ? 'translate-x-5 bg-primary-foreground' : 'bg-muted-foreground'}`} />
              </span>
            </label>

            <label className="block space-y-1.5 text-sm font-medium">
              <span className="block">高亮主题</span>
              <select
                className={`${selectClass} block w-full disabled:opacity-60`}
                value={preference.preset}
                disabled={!preference.enabled}
                onChange={(event) => setPreference({ ...preference, preset: event.currentTarget.value as CodeHighlightPreset })}
              >
                {CODE_HIGHLIGHT_PRESETS.map(({ id, label }) => <option key={id} value={id}>{label}</option>)}
              </select>
            </label>

            <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
              <button
                type="button"
                disabled={isDefault && !storageError}
                onClick={() => setPreference(DEFAULT_CODE_HIGHLIGHT)}
                className="glass-control min-h-11 rounded-lg px-2.5 text-xs font-medium focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring disabled:opacity-50 sm:min-h-9"
              >恢复默认</button>
              <p role="status" className={`text-xs ${storageError ? 'text-destructive' : 'text-muted-foreground'}`}>
                {storageError ? '浏览器存储不可用，本次设置仅在当前访问生效。' : '自动保存到当前浏览器'}
              </p>
            </div>
          </div>

          <div className="min-w-0 self-start overflow-hidden rounded-xl border border-border/60">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 bg-card/60 px-3 py-2">
              <h3 className="text-sm font-medium">实时预览</h3>
              <select
                aria-label="预览语言"
                className={selectClass}
                value={language}
                onChange={(event) => setLanguage(event.currentTarget.value as PreviewLanguage)}
              >
                {Object.entries(samples).map(([id, { label }]) => <option key={id} value={id}>{label}</option>)}
              </select>
            </div>
            <CodeSource
              text={samples[language].text}
              language={language}
              className="code-surface min-h-40 overflow-x-auto whitespace-pre-wrap break-words px-3 py-3 font-mono text-xs leading-relaxed sm:px-4"
            />
          </div>
        </div>
      </section>
    </Panel>
  );
}
