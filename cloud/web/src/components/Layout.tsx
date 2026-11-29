import React, { useEffect } from 'react';
import { Link, NavLink, Outlet, useParams } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Activity,
  BookOpen,
  Clapperboard,
  Film,
  FolderKanban,
  Layers,
  LogOut,
  Moon,
  Network,
  Scissors,
  Settings,
  ShieldAlert,
  Sun,
  Users,
  CheckCircle2,
  X,
} from 'lucide-react';
import { api, setCSRFToken } from '../api/client';
import { useUIStore } from '../stores/uiStore';
import { TaskDrawer } from './TaskDrawer';

export function AppShell() {
  const { projectId } = useParams();
  const qc = useQueryClient();
  const { theme, toggleTheme, taskDrawerOpen, setTaskDrawerOpen, toasts, dismissToast } = useUIStore();

  const sessionQ = useQuery({
    queryKey: ['session'],
    queryFn: async () => {
      const s = await api.getSession();
      setCSRFToken(s.csrfToken);
      return s;
    },
    staleTime: 30_000,
    retry: false,
  });

  // Subscribe to per-project SSE events cleanly whenever inside a project workspace
  useEffect(() => {
    if (!projectId || !sessionQ.data?.authenticated) return;
    const es = new EventSource(`/api/v1/projects/${projectId}/events`);
    const invalidate = () => {
      qc.invalidateQueries({ queryKey: ['project', projectId] });
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
      qc.invalidateQueries({ queryKey: ['ledger', projectId] });
    };
    ['task.updated', 'review.updated', 'asset.updated', 'clip.updated', 'render.updated', 'project.updated'].forEach((ev) => {
      es.addEventListener(ev, invalidate);
    });
    return () => es.close();
  }, [projectId, sessionQ.data?.authenticated, qc]);

  const tasksQ = useQuery({
    queryKey: ['tasks', projectId],
    queryFn: () => api.listTasks(projectId!),
    enabled: Boolean(projectId && sessionQ.data?.authenticated),
    refetchInterval: 15_000,
  });

  const activeCount = tasksQ.data?.items.filter((t) => t.active).length ?? 0;

  if (sessionQ.isLoading) {
    return (
      <div className="min-h-screen flex items-center justify-center bg-zinc-950 text-zinc-400">
        正在校验 NexorAI 用户中心管理员会话…
      </div>
    );
  }

  const sess = sessionQ.data;
  if (!sess?.authenticated) {
    const isForbidden = sess?.error === 'ADMIN_REQUIRED';
    return (
      <div className="min-h-screen flex items-center justify-center bg-zinc-950 p-6">
        <div className="w-full max-w-md rounded-2xl border border-zinc-800 bg-zinc-900/90 p-8 shadow-2xl">
          <div className="flex items-center gap-3 mb-4">
            <div className="h-11 w-11 rounded-xl bg-indigo-500/15 border border-indigo-500/30 flex items-center justify-center text-indigo-400">
              {isForbidden ? <ShieldAlert className="w-6 h-6 text-amber-400" /> : <Clapperboard className="w-6 h-6" />}
            </div>
            <div>
              <h1 className="text-lg font-semibold text-zinc-100">Nex Drama · AI 短剧云端工作台</h1>
              <p className="text-xs text-zinc-400">统一接入 NexorAI 用户中心（仅管理员访问）</p>
            </div>
          </div>
          {isForbidden ? (
            <div className="rounded-xl bg-amber-500/10 border border-amber-500/30 p-4 text-sm text-amber-200 mb-6">
              当前账号不是管理员角色（<code>role=admin</code>），无法访问工作台。请使用管理员账号重新登录。
            </div>
          ) : (
            <p className="text-sm text-zinc-400 mb-6 leading-relaxed">
              请通过 <strong>user.nexorai.com.cn</strong> 统一用户中心登录管理员账号后进入云端短剧制作控制台。
            </p>
          )}
          <div className="flex gap-3">
            <a
              href={sess?.loginUrl || '/api/v1/auth/login'}
              className="flex-1 text-center rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white font-medium py-2.5 text-sm transition"
            >
              前往用户中心登录
            </a>
            {isForbidden && (
              <a
                href={sess?.logoutUrl || '/api/v1/auth/logout'}
                className="rounded-xl border border-zinc-700 hover:bg-zinc-800 text-zinc-200 px-4 py-2.5 text-sm transition"
              >
                切换账号
              </a>
            )}
          </div>
        </div>
      </div>
    );
  }

  const navLinks = projectId
    ? [
        { to: `/projects/${projectId}/script`, label: '剧本与分镜', icon: Film },
        { to: `/projects/${projectId}/assets`, label: '资产与音色', icon: Users },
        { to: `/projects/${projectId}/canvas`, label: '创作画布', icon: Network },
        { to: `/projects/${projectId}/reviews`, label: '导演审核', icon: CheckCircle2 },
        { to: `/projects/${projectId}/post`, label: '后期与成片', icon: Scissors },
      ]
    : [];

  return (
    <div className={`min-h-screen flex flex-col ${theme === 'light' ? 'bg-slate-50 text-slate-900' : 'bg-zinc-950 text-zinc-100'}`}>
      <header className={`h-14 border-b px-4 flex items-center justify-between gap-2 sticky top-0 z-30 backdrop-blur ${theme === 'light' ? 'bg-white/90 border-slate-200' : 'bg-zinc-950/90 border-zinc-800/80'}`}>
        <div className="flex items-center gap-2.5 min-w-0">
          <Link to="/projects" className="flex items-center gap-2 font-semibold tracking-tight shrink-0">
            <span className="h-8 w-8 rounded-lg bg-gradient-to-br from-indigo-500 to-violet-600 flex items-center justify-center text-white shadow">
              <Clapperboard className="w-4 h-4" />
            </span>
            <span className="text-sm">Nex Drama</span>
            <span className="text-[10px] px-1.5 py-0.5 rounded bg-indigo-500/15 text-indigo-400 border border-indigo-500/30 font-mono">
              CLOUD
            </span>
          </Link>

          {projectId && (
            <>
              <span className="text-zinc-600">/</span>
              <nav className="flex items-center gap-0.5 overflow-x-auto">
                {navLinks.map(({ to, label, icon: Icon }) => (
                  <NavLink
                    key={to}
                    to={to}
                    className={({ isActive }) =>
                      `flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg text-xs font-medium whitespace-nowrap transition ${
                        isActive
                          ? 'bg-indigo-600 text-white shadow-sm'
                          : theme === 'light'
                          ? 'text-slate-600 hover:bg-slate-100'
                          : 'text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800/70'
                      }`
                    }
                  >
                    <Icon className="w-3.5 h-3.5" />
                    {label}
                  </NavLink>
                ))}
              </nav>
            </>
          )}
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <Link
            to="/projects"
            className={`px-2.5 py-1.5 rounded-lg text-xs flex items-center gap-1.5 transition ${theme === 'light' ? 'text-slate-600 hover:bg-slate-100' : 'text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100'}`}
          >
            <FolderKanban className="w-3.5 h-3.5" />
            作品库
          </Link>
          <Link
            to="/lessons"
            className={`px-2.5 py-1.5 rounded-lg text-xs flex items-center gap-1.5 transition ${theme === 'light' ? 'text-slate-600 hover:bg-slate-100' : 'text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100'}`}
          >
            <BookOpen className="w-3.5 h-3.5" />
            经验库
          </Link>
          <Link
            to="/settings"
            className={`px-2.5 py-1.5 rounded-lg text-xs flex items-center gap-1.5 transition ${theme === 'light' ? 'text-slate-600 hover:bg-slate-100' : 'text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100'}`}
          >
            <Settings className="w-3.5 h-3.5" />
            模型与配置
          </Link>

          {projectId && (
            <button
              onClick={() => setTaskDrawerOpen(true)}
              className="relative px-3 py-1.5 rounded-lg text-xs font-medium bg-zinc-800 hover:bg-zinc-700 text-zinc-100 flex items-center gap-1.5 border border-zinc-700 transition"
            >
              <Activity className={`w-3.5 h-3.5 ${activeCount > 0 ? 'text-emerald-400 animate-pulse' : 'text-zinc-400'}`} />
              任务与预算
              {activeCount > 0 && (
                <span className="ml-1 px-1.5 py-0.2 rounded-full text-[10px] bg-emerald-500/20 text-emerald-300 font-mono">
                  {activeCount}
                </span>
              )}
            </button>
          )}

          <button
            onClick={toggleTheme}
            title="切换深/浅外观"
            className="p-2 rounded-lg text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800/70 transition"
          >
            {theme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
          </button>

          <div className="flex items-center gap-2 pl-2 ml-1 border-l border-zinc-800">
            <span className="text-xs text-zinc-400 hidden sm:inline">
              {sess.user?.displayName}
              {sess.devBypass && <span className="ml-1 text-[10px] text-amber-400">(DEV)</span>}
            </span>
            <a
              href={sess.logoutUrl}
              title="退出登录"
              className="p-1.5 rounded-lg text-zinc-400 hover:text-red-400 hover:bg-zinc-800/70 transition"
            >
              <LogOut className="w-3.5 h-3.5" />
            </a>
          </div>
        </div>
      </header>

      <main className="flex-1 flex flex-col min-h-0">
        <Outlet />
      </main>

      {projectId && taskDrawerOpen && <TaskDrawer projectId={projectId} onClose={() => setTaskDrawerOpen(false)} />}

      {/* Toast stack */}
      <div className="fixed bottom-4 right-4 z-50 flex flex-col gap-2 max-w-sm">
        {toasts.map((t) => (
          <div
            key={t.id}
            className={`flex items-start gap-2.5 px-4 py-3 rounded-xl border shadow-xl text-xs ${
              t.tone === 'error'
                ? 'bg-red-950/95 border-red-700/60 text-red-100'
                : t.tone === 'success'
                ? 'bg-emerald-950/95 border-emerald-700/60 text-emerald-100'
                : 'bg-zinc-900/95 border-zinc-700 text-zinc-100'
            }`}
          >
            <Layers className="w-4 h-4 shrink-0 mt-0.5 opacity-80" />
            <span className="flex-1 leading-relaxed">{t.text}</span>
            <button onClick={() => dismissToast(t.id)} className="opacity-60 hover:opacity-100">
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        ))}
      </div>
    </div>
  );
}
