import React, { useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ArrowRight, Clapperboard, Plus, Search, Sparkles, Archive, CheckCircle2, Play, X } from 'lucide-react';
import { api, ProjectSummary } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

const GENRES: Record<string, string> = {
  'live-action': 'AI 写实真人剧',
  '3d-guoman': '3D 风格化国漫',
  urban: '现代都市短剧',
};

const WORKFLOW_MODES: Record<string, string> = {
  strict: '严格全节点审核',
  streamlined: '精简三节点把关',
  auto: '高效自动流转',
};

export function ProjectsPage() {
  const nav = useNavigate();
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);

  const [statusFilter, setStatusFilter] = useState('in_progress');
  const [search, setSearch] = useState('');
  const [wizardOpen, setWizardOpen] = useState(false);

  const [form, setForm] = useState({
    title: '',
    description: '',
    genre: 'live-action',
    mode: 'short',
    ratio: '9:16',
    targetDurationSec: 60,
    workflowMode: 'streamlined',
    videoResolution: '1080P',
    stylePrompt: '',
    sourceTitle: '第一幕原稿',
    sourceText: '',
    initialVideoLimit: 1000,
    initialImageLimit: 20,
  });

  const projectsQ = useQuery({
    queryKey: ['projects', statusFilter, search],
    queryFn: () => api.listProjects(statusFilter, search),
  });

  const createMut = useMutation({
    mutationFn: () => api.createProject(form),
    onSuccess: (res) => {
      pushToast('success', `作品《${res.title}》立项成功`);
      setWizardOpen(false);
      qc.invalidateQueries({ queryKey: ['projects'] });
      nav(`/projects/${res.id}/script`);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const statusMut = useMutation({
    mutationFn: ({ id, libraryStatus }: { id: string; libraryStatus: string }) =>
      api.updateProject(id, { libraryStatus }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['projects'] });
      pushToast('success', '作品状态已更新');
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const items = projectsQ.data?.items || [];

  return (
    <div className="max-w-7xl w-full mx-auto px-6 py-8 space-y-6">
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="text-xs font-mono uppercase tracking-wider text-indigo-400">CLOUD STUDIO / 作品库</p>
          <h1 className="text-2xl font-bold mt-1">短剧作品空间</h1>
          <p className="text-sm text-zinc-400 mt-1">
            云端多集制作控制台：从小说原文拆解、资产定妆、音色收尾到视频预检出片与成片混音一站闭环。
          </p>
        </div>
        <button
          onClick={() => setWizardOpen(true)}
          className="px-4 py-2.5 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-sm font-medium flex items-center gap-2 shadow-lg shadow-indigo-600/20 transition"
        >
          <Plus className="w-4 h-4" />
          新建短剧作品
        </button>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex rounded-xl bg-zinc-900 border border-zinc-800 p-1 gap-1">
          {[
            ['in_progress', '制作中'],
            ['completed', '已完成'],
            ['archived', '已归档'],
            ['all', '全部'],
          ].map(([k, label]) => (
            <button
              key={k}
              onClick={() => setStatusFilter(k)}
              className={`px-3.5 py-1.5 rounded-lg text-xs font-medium transition ${
                statusFilter === k ? 'bg-indigo-600 text-white' : 'text-zinc-400 hover:text-zinc-100'
              }`}
            >
              {label}
            </button>
          ))}
        </div>

        <label className="relative w-full sm:w-72">
          <Search className="w-4 h-4 text-zinc-500 absolute left-3 top-2.5" />
          <input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="搜索作品名或简介…"
            className="w-full pl-9 pr-3 py-2 rounded-xl bg-zinc-900 border border-zinc-800 text-xs text-zinc-100 placeholder:text-zinc-500 focus:outline-none focus:border-indigo-500"
          />
        </label>
      </div>

      {projectsQ.isLoading ? (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-5">
          {[1, 2, 3].map((i) => (
            <div key={i} className="h-64 rounded-2xl border border-zinc-800 bg-zinc-900/50 animate-pulse" />
          ))}
        </div>
      ) : items.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-zinc-800 bg-zinc-900/30 p-16 text-center">
          <Clapperboard className="w-10 h-10 text-zinc-600 mx-auto mb-3" />
          <h3 className="text-base font-medium text-zinc-200">还没有匹配的短剧作品</h3>
          <p className="text-xs text-zinc-400 mt-1 mb-5">点击「新建短剧作品」粘贴剧本或小说原文，即可启用 AI 拆解与全流程制作。</p>
          <button
            onClick={() => setWizardOpen(true)}
            className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 text-white text-xs font-medium inline-flex items-center gap-1.5"
          >
            <Sparkles className="w-3.5 h-3.5" />
            立即立项
          </button>
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-5">
          {items.map((p: ProjectSummary) => {
            const pct = p.counts.clips ? Math.round((p.counts.clipsApproved / p.counts.clips) * 100) : 0;
            return (
              <div
                key={p.id}
                className="group rounded-2xl border border-zinc-800/90 bg-zinc-900/70 hover:border-indigo-500/50 overflow-hidden flex flex-col transition"
              >
                <Link to={`/projects/${p.id}/script`} className="relative h-44 bg-zinc-950 flex items-center justify-center overflow-hidden">
                  {p.coverUrl ? (
                    <img src={p.coverUrl} alt={p.title} className="w-full h-full object-contain opacity-90 group-hover:scale-105 transition duration-300" />
                  ) : (
                    <div className="w-full h-full flex flex-col items-center justify-center text-zinc-600">
                      <Clapperboard className="w-8 h-8 mb-1.5" />
                      <span className="text-[11px] font-mono">{p.ratio} · {p.videoResolution}</span>
                    </div>
                  )}
                  <div className="absolute top-3 left-3 flex gap-1.5">
                    <span className="px-2 py-0.5 rounded-md text-[10px] font-medium bg-zinc-950/80 border border-zinc-700 text-zinc-200 backdrop-blur">
                      {GENRES[p.genre] || p.genre}
                    </span>
                    <span className="px-2 py-0.5 rounded-md text-[10px] font-mono bg-zinc-950/80 border border-zinc-700 text-indigo-300 backdrop-blur">
                      {p.ratio}
                    </span>
                  </div>
                  {p.counts.activeTasks > 0 && (
                    <span className="absolute top-3 right-3 px-2 py-0.5 rounded-md text-[10px] bg-emerald-500/20 border border-emerald-500/40 text-emerald-300 font-medium">
                      {p.counts.activeTasks} 个任务运行中
                    </span>
                  )}
                </Link>

                <div className="p-4 flex-1 flex flex-col gap-3">
                  <div className="flex items-start justify-between gap-2">
                    <div className="min-w-0">
                      <Link to={`/projects/${p.id}/script`} className="block group/title">
                        <h2 className="text-base font-semibold text-zinc-100 group-hover/title:text-indigo-300 truncate transition">{p.title}</h2>
                      </Link>
                      <p className="text-xs text-zinc-400 truncate mt-0.5">
                        {WORKFLOW_MODES[p.workflowMode]} · {p.mode === 'short' ? '独立短片' : '连载剧集'}
                      </p>
                    </div>
                    <div className="flex gap-1">
                      {p.libraryStatus !== 'completed' && (
                        <button
                          onClick={() => statusMut.mutate({ id: p.id, libraryStatus: 'completed' })}
                          title="标记已完成"
                          className="p-1.5 rounded-lg text-zinc-500 hover:text-emerald-400 hover:bg-zinc-800"
                        >
                          <CheckCircle2 className="w-3.5 h-3.5" />
                        </button>
                      )}
                      {p.libraryStatus !== 'archived' ? (
                        <button
                          onClick={() => statusMut.mutate({ id: p.id, libraryStatus: 'archived' })}
                          title="归档作品"
                          className="p-1.5 rounded-lg text-zinc-500 hover:text-amber-400 hover:bg-zinc-800"
                        >
                          <Archive className="w-3.5 h-3.5" />
                        </button>
                      ) : (
                        <button
                          onClick={() => statusMut.mutate({ id: p.id, libraryStatus: 'in_progress' })}
                          title="恢复制作"
                          className="p-1.5 rounded-lg text-zinc-500 hover:text-indigo-400 hover:bg-zinc-800"
                        >
                          <Play className="w-3.5 h-3.5" />
                        </button>
                      )}
                    </div>
                  </div>

                  <div className="space-y-1.5">
                    <div className="flex justify-between text-[11px] text-zinc-400">
                      <span>资产 {p.counts.assetsApproved}/{p.counts.assets} · 定稿片段 {p.counts.clipsApproved}/{p.counts.clips}</span>
                      <span className="font-mono">{pct}%</span>
                    </div>
                    <div className="h-1.5 rounded-full bg-zinc-800 overflow-hidden">
                      <div className="h-full bg-indigo-500 rounded-full transition-all" style={{ width: `${pct}%` }} />
                    </div>
                  </div>

                  <div className="mt-auto pt-2 border-t border-zinc-800/80 flex items-center justify-between text-xs">
                    <span className="text-zinc-500">
                      {p.counts.pendingReviews > 0 ? `${p.counts.pendingReviews} 项待审` : new Date(p.updatedAt).toLocaleDateString('zh-CN')}
                    </span>
                    <div className="flex items-center gap-3">
                      <Link to={`/projects/${p.id}/canvas`} className="text-zinc-400 hover:text-zinc-100">
                        创作画布
                      </Link>
                      <Link
                        to={`/projects/${p.id}/script`}
                        className="text-indigo-400 hover:text-indigo-300 font-medium inline-flex items-center gap-1"
                      >
                        进入剧本分镜
                        <ArrowRight className="w-3.5 h-3.5" />
                      </Link>
                    </div>
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {/* New Project Wizard Modal */}
      {wizardOpen && (
        <div className="fixed inset-0 z-50 bg-black/70 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="w-full max-w-2xl rounded-2xl border border-zinc-800 bg-zinc-900 shadow-2xl overflow-hidden max-h-[90vh] flex flex-col">
            <div className="px-6 py-4 border-b border-zinc-800 flex items-center justify-between">
              <div>
                <h2 className="text-base font-semibold text-zinc-100">新建 AI 短剧作品</h2>
                <p className="text-xs text-zinc-400">配置规格、工作流把关策略、首批预算与原稿剧本</p>
              </div>
              <button onClick={() => setWizardOpen(false)} className="p-1.5 rounded-lg text-zinc-400 hover:bg-zinc-800">
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="p-6 overflow-y-auto space-y-4 text-xs">
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
                <label className="space-y-1.5 sm:col-span-2">
                  <span className="text-zinc-300 font-medium">作品名称 *</span>
                  <input
                    value={form.title}
                    onChange={(e) => setForm({ ...form, title: e.target.value })}
                    placeholder="例如：九月的麦浪"
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3.5 py-2.5 text-sm text-zinc-100"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-zinc-300 font-medium">题材风格</span>
                  <select
                    value={form.genre}
                    onChange={(e) => setForm({ ...form, genre: e.target.value })}
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                  >
                    <option value="live-action">AI 写实真人剧 (live-action)</option>
                    <option value="3d-guoman">3D 风格化国漫 (3d-guoman)</option>
                    <option value="urban">现代都市短剧 (urban)</option>
                  </select>
                </label>

                <label className="space-y-1.5">
                  <span className="text-zinc-300 font-medium">画幅与默认分辨率</span>
                  <div className="grid grid-cols-2 gap-2">
                    <select
                      value={form.ratio}
                      onChange={(e) => setForm({ ...form, ratio: e.target.value })}
                      className="rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                    >
                      {['9:16', '16:9', '3:4', '4:3', '1:1', '21:9'].map((r) => (
                        <option key={r} value={r}>{r}</option>
                      ))}
                    </select>
                    <select
                      value={form.videoResolution}
                      onChange={(e) => setForm({ ...form, videoResolution: e.target.value })}
                      className="rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                    >
                      <option value="1080P">1080P (全高清)</option>
                      <option value="720P">720P (高清)</option>
                      <option value="480P">480P (标清预览)</option>
                      <option value="2K">2K</option>
                      <option value="4K">4K</option>
                    </select>
                  </div>
                </label>

                <label className="space-y-1.5">
                  <span className="text-zinc-300 font-medium">制作模式与单集目标时长（秒）</span>
                  <div className="grid grid-cols-2 gap-2">
                    <select
                      value={form.mode}
                      onChange={(e) => setForm({ ...form, mode: e.target.value })}
                      className="rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                    >
                      <option value="short">独立短片</option>
                      <option value="series">连载剧集</option>
                    </select>
                    <input
                      type="number"
                      min={15}
                      max={600}
                      value={form.targetDurationSec}
                      onChange={(e) => setForm({ ...form, targetDurationSec: Number(e.target.value) })}
                      className="rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                    />
                  </div>
                </label>

                <label className="space-y-1.5">
                  <span className="text-zinc-300 font-medium">AI 审核把关模式</span>
                  <select
                    value={form.workflowMode}
                    onChange={(e) => setForm({ ...form, workflowMode: e.target.value })}
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                  >
                    <option value="streamlined">精简三节点把关（推荐）</option>
                    <option value="strict">严格全六环节审核</option>
                    <option value="auto">高效自动流转</option>
                  </select>
                </label>

                <label className="space-y-1.5">
                  <span className="text-zinc-300 font-medium">首批视频预算上限（积分）</span>
                  <input
                    type="number"
                    value={form.initialVideoLimit}
                    onChange={(e) => setForm({ ...form, initialVideoLimit: Number(e.target.value) })}
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                  />
                </label>

                <label className="space-y-1.5">
                  <span className="text-zinc-300 font-medium">首批生图额度上限（张）</span>
                  <input
                    type="number"
                    value={form.initialImageLimit}
                    onChange={(e) => setForm({ ...form, initialImageLimit: Number(e.target.value) })}
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                  />
                </label>

                <label className="space-y-1.5 sm:col-span-2">
                  <span className="text-zinc-300 font-medium">原稿剧本 / 小说正文（可选，也可立项后导入）</span>
                  <textarea
                    rows={6}
                    value={form.sourceText}
                    onChange={(e) => setForm({ ...form, sourceText: e.target.value })}
                    placeholder="粘贴你的小说章节或分场剧本，立项后可一键用已配置的 LLM 拆解大纲、角色资产与视频分镜提示词…"
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-700 p-3 text-xs text-zinc-100 leading-relaxed"
                  />
                </label>
              </div>
            </div>

            <div className="px-6 py-4 border-t border-zinc-800 flex justify-end gap-3">
              <button onClick={() => setWizardOpen(false)} className="px-4 py-2 rounded-xl border border-zinc-700 text-xs text-zinc-300 hover:bg-zinc-800">
                取消
              </button>
              <button
                onClick={() => createMut.mutate()}
                disabled={!form.title.trim() || createMut.isPending}
                className="px-5 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-xs font-medium text-white"
              >
                {createMut.isPending ? '正在创建…' : '创建作品并进入工作台'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
