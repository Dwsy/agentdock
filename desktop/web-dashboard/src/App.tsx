import { lazy, Suspense, useCallback, useEffect, useRef, useState } from 'react';
import {
  Bot,
  Boxes,
  RefreshCw,
  Radio,
  WifiOff,
  LayoutDashboard,
  ChartNoAxesCombined,
  ScrollText,
  Layers,
  ListChecks,
  Inbox,
  Menu,
  X,
  PanelLeftClose,
  PanelLeftOpen,
  AlertTriangle,
  Settings2,
  Terminal,
  ShieldCheck,
  Share2,
  Globe,
  Image as ImageIcon,
} from 'lucide-react';
import {
  api,
  subscribeEvents,
  type Alerts,
  type Analytics,
  type Artifacts,
  type Catalog,
  type FileChanges,
  type ManualLLMQueue,
  type MCPs,
  type Overview,
  type Plugins,
  type RuntimeEvent,
  type Skills,
  type Status,
  type Tasks,
} from './api';
import OverviewPage from './pages/Overview';
import DashboardBackground from './components/DashboardBackground';
import DashboardTheme from './components/DashboardTheme';
import TaskDetailModal from './components/TaskDetailModal';
import { Panel } from './ui';
import { getDashboardHash, useDashboardHash, useHashRoute, writeDashboardHash } from './lib/useHashRoute';
import { splitDashboardHash, traceFilterParams } from './lib/traceFilterUrl';
import { taskHasUnread } from './lib/taskReadState';
import { useTaskReads } from './lib/useTaskReads';
import { usePersistedState } from './lib/usePersistedState';
import {
  THEME_MODE_KEY,
  THEME_PRESET_KEY,
  readThemePreset,
  type ThemePreset,
  readThemeMode,
  resolveDark,
  type ThemeMode,
} from './lib/theme';

const AnalyticsPage = lazy(() => import('./pages/Analytics'));
const LivePage = lazy(() => import('./pages/Live'));
const TracesPage = lazy(() => import('./pages/Traces'));
const FileChangesPage = lazy(() => import('./pages/FileChanges'));
const TasksPage = lazy(() => import('./pages/Tasks'));
const TaskInbox = lazy(() => import('./components/TaskInbox'));
const PublishedPage = lazy(() => import('./pages/Published'));
const CapabilitiesPage = lazy(() => import('./pages/Capabilities'));
const ConfigPage = lazy(() => import('./pages/Config'));
const ManualLLMPage = lazy(() => import('./pages/ManualLLM'));
const PrivacyPage = lazy(() => import('./pages/Privacy'));
const RemoteAccessPage = lazy(() => import('./pages/RemoteAccess'));


type Snapshot = {
  status: Status;
  overview: Overview;
  analytics: Analytics;
  alerts: Alerts;
  tasks: Tasks;
  recentTasks: Tasks;
  fileChanges: FileChanges;
  artifacts: Artifacts;
  skills: Skills;
  plugins: Plugins;
  mcp: MCPs;
  catalog: Catalog;
  manualLLM: ManualLLMQueue;
};

/** 任务列表一次拉全量（接口硬上限 10000，实际任务量远小于此）。 */
const TASK_LIMIT = 10000;
const OVERVIEW_TASK_LIMIT = 8;

/** 隐私模式下访问 localStorage 本身就可能抛错，取不到就当没有存储。 */
function safeLocalStorage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

const NAV = [
  { id: 'overview', label: '概览', icon: LayoutDashboard, group: '监控' },
  { id: 'analytics', label: '调用分析', icon: ChartNoAxesCombined, group: '监控' },
  { id: 'live', label: '实时事件', icon: Radio, group: '监控' },
  { id: 'traces', label: '调用追踪', icon: ScrollText, group: '监控' },
  { id: 'files', label: '文件变更', icon: Layers, group: '监控' },
  { id: 'inbox', label: '任务收件箱', icon: Inbox, group: '管理' },
  { id: 'tasks', label: '任务与告警', icon: ListChecks, group: '管理' },
  { id: 'published', label: '文件发布', icon: Share2, group: '管理' },
  { id: 'manual_llm', label: '手动推理', icon: Terminal, group: '管理' },
  { id: 'privacy', label: '隐私脱敏', icon: ShieldCheck, group: '管理' },
  { id: 'capabilities', label: '能力目录', icon: Boxes, group: '管理' },
  { id: 'config', label: '配置', icon: Settings2, group: '管理' },
  { id: 'remote', label: '远程访问', icon: Globe, group: '管理' },
] as const;
type PageId = (typeof NAV)[number]['id'];
const PAGE_IDS: readonly PageId[] = NAV.map((n) => n.id);

type SnapshotKey = keyof Snapshot;
const SHELL_KEYS: readonly SnapshotKey[] = ['status', 'alerts', 'manualLLM'];
const PAGE_KEYS: Record<PageId, readonly SnapshotKey[]> = {
  overview: ['overview', 'analytics', 'recentTasks'],
  analytics: [],
  live: [],
  traces: ['tasks'],
  files: ['fileChanges', 'tasks'],
  inbox: ['tasks'],
  tasks: ['tasks'],
  published: ['artifacts'],
  manual_llm: [],
  privacy: [],
  capabilities: ['catalog', 'skills', 'plugins', 'mcp'],
  config: [],
  remote: [],
};

const FETCHERS: { [K in SnapshotKey]: () => Promise<Snapshot[K]> } = {
  status: () => api.status(),
  overview: () => api.overview(),
  analytics: () => api.analytics(),
  alerts: () => api.alerts(),
  tasks: () => api.tasks(TASK_LIMIT),
  recentTasks: () => api.tasks(OVERVIEW_TASK_LIMIT),
  fileChanges: () => api.fileChanges(),
  artifacts: () => api.artifacts(),
  skills: () => api.skills(),
  plugins: () => api.plugins(),
  mcp: () => api.mcp(),
  catalog: () => api.catalog(),
  manualLLM: () => api.manualLLM(),
};

export default function App() {
  const dialogRef = useRef<HTMLDialogElement>(null);
  return (
    <>
      <DashboardBackground dialogRef={dialogRef} />
      <Dashboard onOpenBackground={() => dialogRef.current?.showModal()} />
    </>
  );
}

function BackgroundButton({ onClick }: { onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      aria-label="背景设置"
      aria-haspopup="dialog"
      title="背景设置"
      className="background-trigger u-press glass-control inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] text-muted-foreground hover:text-foreground"
    >
      <ImageIcon size={13} aria-hidden="true" />
    </button>
  );
}

function Dashboard({ onOpenBackground }: { onOpenBackground: () => void }) {
  const [data, setData] = useState<Snapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  // 外观模式：跟随系统 / 浅色 / 深色。存的是用户意图，不是当前渲染结果，
  // 否则系统在日落后切深色会把「跟随系统」写成「深色」。
  const [themeMode, setThemeMode] = useState<ThemeMode>(() => readThemeMode(safeLocalStorage()));
  const [themePreset, setThemePreset] = useState<ThemePreset>(() => readThemePreset(safeLocalStorage()));
  const [systemDark, setSystemDark] = useState(
    () => window.matchMedia?.('(prefers-color-scheme: dark)').matches ?? false,
  );
  const dark = resolveDark(themeMode, systemDark);
  // 当前页写进 URL hash，刷新/前进后退都保持。
  const [page, setHashPage] = useHashRoute<PageId>(PAGE_IDS, 'overview');
  const hash = useDashboardHash();
  const taskReads = useTaskReads();
  const pageRef = useRef<PageId>(page);
  pageRef.current = page;
  const inFlightRef = useRef(false);
  const pendingForceRef = useRef(false);
  const [tracesRefresh, setTracesRefresh] = useState(0);
  const [analyticsRefresh, setAnalyticsRefresh] = useState(0);
  const [pendingTraceId, setPendingTraceId] = useState<number>();
  const [sidebarOpen, setSidebarOpen] = useState(false);
  // 桌面端（≥1024px）侧栏折叠成图标 rail；移动端仍走抽屉逻辑，与此互不干扰。
  const [sidebarCollapsed, setSidebarCollapsed] = usePersistedState('sidebar-collapsed', false);
  const eventsRef = useRef<RuntimeEvent[]>([]);
  const [liveEvents, setLiveEvents] = useState<RuntimeEvent[]>([]);
  const [connected, setConnected] = useState(false);
  const [paused, setPaused] = useState(false);
  const pausedRef = useRef(paused);
  pausedRef.current = paused;
  const menuButtonRef = useRef<HTMLButtonElement>(null);
  const closeButtonRef = useRef<HTMLButtonElement>(null);

  const load = useCallback(async (force = false) => {
    if (!force && document.visibilityState === 'hidden') return;
    if (inFlightRef.current) {
      if (force) pendingForceRef.current = true;
      return;
    }
    inFlightRef.current = true;
    if (pageRef.current === 'analytics') setAnalyticsRefresh((tick) => tick + 1);
    if (pageRef.current === 'traces') setTracesRefresh((tick) => tick + 1);
    try {
      // 上游忙时个别接口会超时；按可见页按需拉取并用 allSettled 隔离单项超时。
      const keys = Array.from(new Set<SnapshotKey>([...SHELL_KEYS, ...PAGE_KEYS[pageRef.current]]));
      const results = await Promise.allSettled(keys.map((key) => FETCHERS[key]()));
      const got: Partial<Snapshot> = {};
      const failed: string[] = [];
      results.forEach((r, i) => {
        if (r.status === 'fulfilled') (got as Record<string, unknown>)[keys[i]] = r.value;
        else failed.push(keys[i]);
      });

      setData((prev) => {
        if (prev) return { ...prev, ...got } as Snapshot; // 保留上次成功的数据
        // 首次加载：缺失的用空壳补上，保证页面能渲染（status 失败也用兜底）
        return {
          status: got.status ?? { ok: false, service: 'agentdock', version: '-', agentdock_home: '-', agentdock_default_dir: '-', path_model: '-', auth_enabled: false, browser_enabled: false, memory_enabled: false, nexus_enabled: false, tool_count: 0, tools: [] },
          overview: got.overview ?? { ok: false, source: '', tasks: { active: 0, completed: 0, blocked: 0, active_recent_24h: 0 }, skills: { count: 0 }, plugins: { count: 0, available: false }, mcp: { count: 0 } },
          analytics: got.analytics ?? { ok: false, source: '', started_at: '', total_calls: 0, total_errors: 0, window_calls: 0, active_calls: 0, total_input_tokens: 0, total_output_tokens: 0, process: { goroutines: 0, heap_alloc_bytes: 0, heap_inuse_bytes: 0, heap_sys_bytes: 0, gc_cycles: 0, uptime_ms: 0 }, tool_stats: [], recent_calls: [], daily_tokens: [] },
          alerts: got.alerts ?? { ok: false, source: '', alerts: [], resolved_count: 0, rules: [] },
          tasks: got.tasks ?? { ok: false, source: '', action: '', count: 0, tasks: [] },
          recentTasks: got.recentTasks ?? { ok: false, source: '', action: '', count: 0, tasks: [] },
          fileChanges: got.fileChanges ?? { ok: false, source: '', count: 0, status: '', changes: [] },
          artifacts: got.artifacts ?? { ok: false, source: '', public_base_url: '', configured: false, artifacts: [], count: 0 },
          skills: got.skills ?? { ok: false, source: '', action: '', count: 0, skills: [] },
          plugins: got.plugins ?? { ok: false, source: '', count: 0, plugins: [] },
          mcp: got.mcp ?? { ok: false, source: '', action: '', count: 0, servers: [] },
          catalog: got.catalog ?? { ok: false, source: '', tool_count: 0, workdir: '', workspace_root: '', tools: [], rules: [], common_skills: { root: '', total: 0, truncated: false, items: [] } },
          manualLLM: got.manualLLM ?? { ok: false, enabled: false, responses_path: '/v1/responses', mcp_endpoint: '/mcp/manual', idle_prompt: '', stats: { queued_count: 0, active_count: 0, completed_count: 0, sessions_count: 0 }, requests: [] },
        } as Snapshot;
      });
      setError(failed.length ? `部分接口暂时无响应：${failed.join('、')}（显示的是可用数据）` : null);
      if (got.status) setLastUpdated(new Date());
      setLoading(false);
    } finally {
      inFlightRef.current = false;
      if (pendingForceRef.current) {
        pendingForceRef.current = false;
        void load(true);
      }
    }
  }, []);

  useEffect(() => {
    void load(true);
    const id = setInterval(() => {
      void load(false);
    }, 10_000);
    const onVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        void load(false);
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      clearInterval(id);
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [load]);

  useEffect(() => {
    const unsub = subscribeEvents(
      (e) => {
        if (e.kind === 'artifact' && pageRef.current === 'published') {
          void load(true);
        }
        if (pausedRef.current) return;
        const next = [e, ...eventsRef.current].slice(0, 200);
        eventsRef.current = next;
        if (pageRef.current === 'live') {
          setLiveEvents(next);
        }
      },
      setConnected,
    );
    return unsub;
  }, [load]);

  // 系统偏好变化时只在「跟随系统」下才影响渲染，显式选的浅/深色不动。
  useEffect(() => {
    const query = window.matchMedia?.('(prefers-color-scheme: dark)');
    if (!query) return;
    const onChange = (event: MediaQueryListEvent) => setSystemDark(event.matches);
    setSystemDark(query.matches);
    query.addEventListener('change', onChange);
    return () => query.removeEventListener('change', onChange);
  }, []);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark);
    document.documentElement.dataset.themePreset = themePreset;
    document.querySelector('meta[name=color-scheme]')?.setAttribute('content', dark ? 'dark' : 'light');
    try {
      localStorage.setItem(THEME_MODE_KEY, themeMode);
      localStorage.setItem(THEME_PRESET_KEY, themePreset);
    } catch {
      // 隐私模式下 localStorage 可能不可写，忽略即可
    }
  }, [dark, themeMode, themePreset]);

  // 移动端抽屉：Esc 关闭、移焦到关闭按钮、关闭后把焦点还给触发按钮。
  useEffect(() => {
    if (!sidebarOpen) return;
    closeButtonRef.current?.focus();
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !document.querySelector('dialog:modal')) {
        event.preventDefault();
        setSidebarOpen(false);
      }
    };
    document.addEventListener('keydown', onKeyDown);
    const previousOverflow = document.body.style.overflow;
    document.body.style.overflow = 'hidden';
    return () => {
      document.removeEventListener('keydown', onKeyDown);
      document.body.style.overflow = previousOverflow;
      menuButtonRef.current?.focus();
    };
  }, [sidebarOpen]);

  const navigate = (id: PageId) => {
    pageRef.current = id;
    if (id === 'live') setLiveEvents(eventsRef.current);
    setHashPage(id);
    setSidebarOpen(false);
    void load(true);
  };

  const consumedTraceNav = useCallback(() => setPendingTraceId(undefined), []);

  // A task can be opened from any page without discarding that page's filters.
  const detailTaskId = splitDashboardHash(hash).params.get('task_detail') || undefined;
  const openTask = useCallback((taskId: string) => {
    const { page: routePage, params } = splitDashboardHash(getDashboardHash());
    params.set('task_detail', taskId);
    writeDashboardHash(routePage || 'tasks', params);
  }, []);
  const closeTask = useCallback(() => {
    const { page: routePage, params } = splitDashboardHash(getDashboardHash());
    params.delete('task_detail');
    writeDashboardHash(routePage || 'tasks', params, true);
  }, []);

  const openTracesForTask = useCallback((taskId: string, traceId?: number) => {
    setPendingTraceId(traceId);
    pageRef.current = 'traces';
    setHashPage('traces', traceFilterParams({ task: taskId }));
    setSidebarOpen(false);
    void load(true);
  }, [load, setHashPage]);

  // 浏览器前进/后退改了 page（非点击导航）时，补拉目标页数据。
  const prevPageRef = useRef(page);
  useEffect(() => {
    if (prevPageRef.current !== page) {
      prevPageRef.current = page;
      if (page === 'live') setLiveEvents(eventsRef.current);
      setSidebarOpen(false);
      void load(true);
    }
  }, [page, load]);

  /* ---------- render states ---------- */

  if (loading && !data) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <div className="flex items-center gap-3 text-muted-foreground">
          <RefreshCw size={18} className="animate-spin" />
          <span className="text-sm">正在连接 AgentDock…</span>
        </div>
      </div>
    );
  }

  if (!data) {
    return (
      <div className="flex min-h-screen items-center justify-center p-6">
        <Panel className="max-w-md p-8 text-center">
          <WifiOff size={32} className="mx-auto text-red-500" />
          <h1 className="mt-4 text-lg font-semibold">连接失败</h1>
          <p className="mt-2 text-sm text-muted-foreground">{error}</p>
          <div className="mt-6 flex flex-wrap items-center justify-center gap-3">
            <button onClick={() => void load(true)} className="glass-primary rounded-lg px-4 py-2 text-sm font-medium text-primary-foreground">重试</button>
            <BackgroundButton onClick={onOpenBackground} />
          </div>
        </Panel>
      </div>
    );
  }

  const { status, overview, analytics, alerts, tasks, recentTasks, fileChanges, artifacts, skills, plugins, mcp, catalog, manualLLM } = data;
  const activeAlerts = alerts.alerts.filter((a) => a.active).length;
  const activeManualCount = (manualLLM.stats?.queued_count ?? 0) + (manualLLM.stats?.active_count ?? 0);
  // 列表里能查到就用它当兜底标题，查不到就让弹窗自己拉一次详情。
  const detailTask = detailTaskId ? tasks.tasks.find((t) => t.id === detailTaskId) : undefined;

  const content = (() => {
    switch (page) {
      case 'overview':
        return <OverviewPage status={status} overview={overview} analytics={analytics} alerts={alerts} tasks={recentTasks} onOpenAnalytics={() => navigate('analytics')} />;
      case 'analytics':
        return <AnalyticsPage refreshKey={analyticsRefresh} onOpenTraces={() => navigate('traces')} />;
      case 'live':
        return (
          <LivePage
            events={liveEvents}
            connected={connected}
            paused={paused}
            onTogglePause={() => setPaused((v) => !v)}
            onClear={() => {
              eventsRef.current = [];
              setLiveEvents([]);
            }}
          />
        );
      case 'traces':
        return (
          <TracesPage
            refreshKey={tracesRefresh}
            tasks={tasks.tasks}
            initialTraceId={pendingTraceId}
            onConsumedInitial={consumedTraceNav}
            onOpenTask={openTask}
          />
        );
      case 'files':
        return <FileChangesPage data={fileChanges} tasks={tasks} onOpenTask={openTask} />;
      case 'inbox':
        return tasks.ok ? (
          <TaskInbox tasks={tasks.tasks} unreadTaskIds={new Set(tasks.tasks.filter((task) => taskHasUnread(task, taskReads)).map((task) => task.id))} onOpenTask={openTask} />
        ) : (
          <Panel className="p-5 text-sm text-muted-foreground" role="status">
            {error ? '暂时无法读取任务。' : '正在加载任务收件箱…'}
          </Panel>
        );
      case 'tasks':
        return (
          <TasksPage
            data={tasks}
            alerts={alerts}
            onOpenTraces={openTracesForTask}
            onOpenTaskDetail={openTask}
            onRefresh={() => void load(true)}
          />
        );
      case 'published':
        return <PublishedPage data={artifacts} onRefresh={() => load(true)} />;
      case 'manual_llm':
        return <ManualLLMPage data={manualLLM} onRefresh={() => void load(true)} onOpenConfig={() => navigate('config')} />;
      case 'privacy':
        return <PrivacyPage />;
      case 'capabilities':
        return <CapabilitiesPage catalog={catalog} skills={skills} plugins={plugins} mcp={mcp} status={status} />;
      case 'config':
        return <ConfigPage />;
      case 'remote':
        return <RemoteAccessPage />;
    }
  })();

  const groups = ['监控', '管理'];

  return (
    <div className={`app-shell min-h-dvh${sidebarCollapsed ? ' is-collapsed' : ''}`}>
      {/* 移动端遮罩：抽屉浮在页面之上，点击空白处关闭 */}
      {sidebarOpen && (
        <div
          className="app-overlay fixed inset-0 z-30 bg-black/35 backdrop-blur-[2px] lg:hidden"
          onClick={() => setSidebarOpen(false)}
          aria-hidden="true"
        />
      )}

      {/* 悬浮侧栏：216–224px 宽、留外距、24px 圆角 */}
      <aside
        id="app-sidebar"
        aria-label="主导航"
        className={`app-sidebar glass-panel fixed z-40 flex flex-col overflow-hidden rounded-[24px] p-3 ${sidebarOpen ? 'is-open' : ''} ${sidebarCollapsed ? 'is-collapsed' : ''}`}
      >
        <div className="mb-2.5 flex items-center gap-2.5 px-1">
          <div className="sidebar-logo flex h-8 w-8 shrink-0 items-center justify-center rounded-[10px] border border-sky-500/25 bg-sky-500/15 text-sky-600 dark:text-sky-400">
            <Bot size={16} />
          </div>
          <div className="sidebar-label min-w-0 flex-1">
            <div className="truncate text-sm font-semibold leading-tight">AgentDock</div>
            <div className="text-[11px] text-muted-foreground">远程控制台</div>
          </div>
          <button
            ref={closeButtonRef}
            onClick={() => setSidebarOpen(false)}
            aria-label="关闭导航"
            className="u-press glass-control flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 lg:hidden"
          >
            <X size={15} />
          </button>
          <button
            onClick={() => setSidebarCollapsed((v) => !v)}
            aria-label={sidebarCollapsed ? '展开侧栏' : '折叠侧栏'}
            title={sidebarCollapsed ? '展开侧栏' : '折叠侧栏'}
            className="sidebar-collapse-btn u-press glass-control hidden h-7 w-7 shrink-0 items-center justify-center rounded-[8px] text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 lg:flex"
          >
            {sidebarCollapsed ? <PanelLeftOpen size={15} /> : <PanelLeftClose size={15} />}
          </button>
        </div>

        {/* 原顶栏控件集成到侧栏顶部 */}
        <div className="sidebar-section mb-3 space-y-1.5 border-b border-border/50 px-1 pb-2.5">
          <div className="flex items-center justify-between gap-2 text-[11px] text-muted-foreground/85">
            <span className="flex items-center gap-1.5">
              {error ? <><WifiOff size={11} className="text-red-500" /> 刷新失败</> : <><Radio size={11} className="text-emerald-500" /> 10s</>}
            </span>
            {lastUpdated && (
              <span
                className="tabular truncate font-mono text-[10px] text-muted-foreground/75"
                title="页面刷新时间（不是服务端统计生成时间）"
              >
                {lastUpdated.toLocaleTimeString('zh-CN')}
              </span>
            )}
          </div>
          <div className="flex items-center gap-1.5">
            <button
              onClick={() => void load(true)}
              aria-label="立即刷新"
              title="立即刷新"
              className="u-press glass-control flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2"
            >
              <RefreshCw size={13} className={loading ? 'animate-spin' : ''} />
            </button>
            <BackgroundButton onClick={onOpenBackground} />
            <DashboardTheme
              mode={themeMode}
              preset={themePreset}
              onModeChange={setThemeMode}
              onPresetChange={setThemePreset}
            />
          </div>
        </div>

        <nav className="flex-1 space-y-4 overflow-y-auto scrollbar-thin">
          {groups.map((group) => (
            <div key={group}>
              <div className="sidebar-group-label mb-1.5 px-2 text-[11px] font-semibold uppercase tracking-widest text-muted-foreground/70">{group}</div>
              <div className="space-y-0.5">
                {NAV.filter((item) => item.group === group).map((item) => {
                  const Icon = item.icon;
                  const active = page === item.id;
                  return (
                    <button
                      key={item.id}
                      onClick={() => navigate(item.id)}
                      aria-current={active ? 'page' : undefined}
                      title={sidebarCollapsed ? item.label : undefined}
                      className={`sidebar-nav-item u-press flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 ${
                        active ? 'glass-chosen text-foreground' : 'text-muted-foreground hover:bg-card/50 hover:text-foreground'
                      }`}
                    >
                      <Icon size={16} className="shrink-0" />
                      <span className="sidebar-label whitespace-nowrap">{item.label}</span>
                      {item.id === 'live' && <span className={`sidebar-badge ml-auto h-1.5 w-1.5 rounded-full ${connected ? 'bg-emerald-500' : 'bg-muted-foreground/40'}`} />}
                      {item.id === 'tasks' && activeAlerts > 0 && <span className="sidebar-badge ml-auto rounded bg-amber-500/15 px-1.5 text-[11px] text-amber-500">{activeAlerts}</span>}
                      {item.id === 'manual_llm' && activeManualCount > 0 && <span className="sidebar-badge ml-auto rounded bg-sky-500/15 px-1.5 text-[11px] text-sky-500">{activeManualCount}</span>}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </nav>

        <div className="sidebar-footer mt-auto space-y-1.5 border-t border-border/50 pt-3 text-[11px] text-muted-foreground">
          <div className="flex items-center justify-between"><span>服务</span><span className={status.ok ? 'text-emerald-500' : 'text-muted-foreground'}>{status.ok ? '在线' : '未知'}</span></div>
          <div className="flex min-w-0 items-center justify-between gap-2"><span className="shrink-0">版本</span><span className="truncate font-mono" title={`v${status.version}`}>v{status.version}</span></div>
          <div className="flex items-center justify-between"><span>工具</span><span className="tabular">{status.tool_count}</span></div>
        </div>
      </aside>

      {/* 主内容：与悬浮侧栏留出同一外距 */}
      <div className={`app-main min-w-0${page === 'traces' ? ' app-main-traces' : ''}`}>
        <div className="flex items-center gap-2 pt-3 lg:hidden">
          <button
            ref={menuButtonRef}
            onClick={() => setSidebarOpen(true)}
            aria-label="打开导航"
            aria-expanded={sidebarOpen}
            aria-controls="app-sidebar"
            className="u-press glass-control flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2"
          >
            <Menu size={18} />
          </button>
          <h1 className="truncate text-sm font-semibold">{NAV.find((n) => n.id === page)?.label}</h1>
        </div>

        <main className={page === 'traces' ? 'trace-main pt-3 lg:pt-3.5' : 'pb-10 pt-3 lg:pt-3.5'}>
          {status.ok && !status.nexus_enabled && (
            <div className="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1.5 rounded-xl border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 text-sm text-amber-600 dark:text-amber-400">
              <span className="flex min-w-0 flex-1 items-center gap-2">
                <AlertTriangle size={15} className="shrink-0" />
                <span className="min-w-0">未连接 Nexus：记忆搜索/读写、私有笔记与工作流模板等能力不可用，其余本地能力正常。请先连接 Nexus。</span>
              </span>
              <button type="button" onClick={() => navigate('remote')} className="glass-control shrink-0 rounded-md px-2.5 py-1 text-xs font-medium text-foreground">
                去连接 Nexus
              </button>
            </div>
          )}
          {error && (
            <div className="mb-4 flex items-center gap-2 rounded-xl border border-red-500/30 bg-red-500/10 px-4 py-2.5 text-sm text-red-500">
              <AlertTriangle size={15} /> 最近一次刷新失败：{error}（展示的是上次成功的数据）
            </div>
          )}
          <Suspense fallback={<div role="status" className="p-6 text-sm text-muted-foreground">正在加载页面…</div>}>
            {content}
          </Suspense>
        </main>
      </div>

      {/* 任务详情弹窗挂在应用层：任何页面都能就地打开，不用跳去任务页 */}
      {detailTaskId && (
      <TaskDetailModal
        taskId={detailTaskId}
        fallback={detailTask}
        tasks={tasks.ok ? tasks.tasks : undefined}
        onOpenTask={openTask}
        onClose={closeTask}
        onOpenTraces={openTracesForTask}
      />
      )}
    </div>
  );
}
