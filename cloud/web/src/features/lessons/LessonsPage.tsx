import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { BookOpen, CheckCircle2, Plus, Power, Trash2 } from 'lucide-react';
import { api, LessonItem } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

const CAT_LABELS: Record<string, string> = {
  video: '视频生成',
  image: '资产与改图',
  continuity: '连续性',
  storyboard: '分镜编排',
  post: '后期剪辑',
};

const STATUS_META: Record<string, { label: string; cls: string }> = {
  rule: { label: '硬规则', cls: 'bg-red-500/20 text-red-300 border-red-500/40' },
  confirmed: { label: '已证实', cls: 'bg-emerald-500/20 text-emerald-300 border-emerald-500/40' },
  observed: { label: '观察中', cls: 'bg-amber-500/20 text-amber-300 border-amber-500/40' },
  pending_verify: { label: '待验证', cls: 'bg-sky-500/20 text-sky-300 border-sky-500/40' },
  invalid: { label: '已证伪', cls: 'bg-zinc-800 text-zinc-500 border-zinc-700' },
};

export function LessonsPage() {
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);

  const [catFilter, setCatFilter] = useState('all');
  const [statusFilter, setStatusFilter] = useState('all');
  const [form, setForm] = useState({
    category: 'video',
    status: 'observed',
    symptom: '',
    cause: '',
    remedy: '',
    evidence: '',
  });

  const lessonsQ = useQuery({
    queryKey: ['lessons', catFilter, statusFilter],
    queryFn: () => api.listLessons(catFilter, statusFilter),
  });

  const createMut = useMutation({
    mutationFn: () => api.createLesson(form),
    onSuccess: (res) => {
      pushToast('success', `经验 ${res.code} 已入库，将自动注入后续 AI 写词与复盘`);
      setForm({ category: 'video', status: 'observed', symptom: '', cause: '', remedy: '', evidence: '' });
      qc.invalidateQueries({ queryKey: ['lessons'] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const updateMut = useMutation({
    mutationFn: ({ id, body }: { id: string; body: Record<string, unknown> }) => api.updateLesson(id, body),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['lessons'] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const deleteMut = useMutation({
    mutationFn: (id: string) => api.deleteLesson(id),
    onSuccess: () => {
      pushToast('info', '已删除经验条目');
      qc.invalidateQueries({ queryKey: ['lessons'] });
    },
  });

  const items: LessonItem[] = lessonsQ.data?.items || [];

  return (
    <div className="max-w-6xl w-full mx-auto px-6 py-8 space-y-6">
      <div>
        <p className="text-xs font-mono uppercase tracking-wider text-indigo-400">KNOWLEDGE BASE / 实战经验库</p>
        <h1 className="text-2xl font-bold mt-1 flex items-center gap-2">
          <BookOpen className="w-6 h-6 text-indigo-400" />
          跨作品避坑规律与经验库
        </h1>
        <p className="text-sm text-zinc-400 mt-1">
          每次跑片复盘沉淀的真实规律（待验证 → 观察 → 已证实 → 硬规则）。启用中的条目会自动注入 LLM 分镜拆解与提示词精修上下文。
        </p>
      </div>

      {/* Add new lesson */}
      <div className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-3 text-xs">
        <div className="font-semibold text-sm text-zinc-100">登记新实战经验 / 踩坑记录</div>
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <select
            value={form.category}
            onChange={(e) => setForm({ ...form, category: e.target.value })}
            className="rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
          >
            {Object.entries(CAT_LABELS).map(([k, v]) => (
              <option key={k} value={k}>{v}</option>
            ))}
          </select>
          <select
            value={form.status}
            onChange={(e) => setForm({ ...form, status: e.target.value })}
            className="rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
          >
            <option value="pending_verify">待验证</option>
            <option value="observed">观察中</option>
            <option value="confirmed">已证实</option>
            <option value="rule">硬规则</option>
          </select>
          <input
            value={form.evidence}
            onChange={(e) => setForm({ ...form, evidence: e.target.value })}
            placeholder="来源证据（如：作品名 Clip00004 a1）"
            className="md:col-span-2 rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
          />
          <input
            value={form.symptom}
            onChange={(e) => setForm({ ...form, symptom: e.target.value })}
            placeholder="问题现象 *（如：大远景小人物滑行 / 否定词反画）"
            className="md:col-span-2 rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
          />
          <input
            value={form.cause}
            onChange={(e) => setForm({ ...form, cause: e.target.value })}
            placeholder="成因推测（可选）"
            className="md:col-span-2 rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
          />
          <textarea
            rows={2}
            value={form.remedy}
            onChange={(e) => setForm({ ...form, remedy: e.target.value })}
            placeholder="可执行规避方案 / 推荐做法 *"
            className="md:col-span-3 rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
          />
          <button
            onClick={() => createMut.mutate()}
            disabled={!form.symptom.trim() || !form.remedy.trim() || createMut.isPending}
            className="rounded-xl bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium flex items-center justify-center gap-1.5"
          >
            <Plus className="w-4 h-4" />
            写入经验库
          </button>
        </div>
      </div>

      {/* Filters */}
      <div className="flex flex-wrap items-center justify-between gap-3 text-xs">
        <div className="flex flex-wrap gap-1.5">
          {(['all', 'video', 'image', 'continuity', 'storyboard', 'post'] as const).map((k) => (
            <button
              key={k}
              onClick={() => setCatFilter(k)}
              className={`px-3 py-1 rounded-lg border ${catFilter === k ? 'bg-indigo-600 border-indigo-500 text-white' : 'border-zinc-800 text-zinc-400'}`}
            >
              {k === 'all' ? '全部分类' : CAT_LABELS[k]}
            </button>
          ))}
        </div>
        <div className="flex flex-wrap gap-1.5">
          {(['all', 'rule', 'confirmed', 'observed', 'pending_verify'] as const).map((s) => (
            <button
              key={s}
              onClick={() => setStatusFilter(s)}
              className={`px-2.5 py-1 rounded-lg border ${statusFilter === s ? 'bg-zinc-800 border-zinc-600 text-zinc-100' : 'border-zinc-800 text-zinc-500'}`}
            >
              {s === 'all' ? '全部等级' : STATUS_META[s].label}
            </button>
          ))}
        </div>
      </div>

      {/* List */}
      <div className="space-y-3">
        {items.map((l) => {
          const sm = STATUS_META[l.status] || STATUS_META.observed;
          return (
            <div
              key={l.id}
              className={`rounded-2xl border p-4 space-y-2 text-xs transition ${
                l.enabled ? 'border-zinc-800 bg-zinc-900/70' : 'border-zinc-800/50 bg-zinc-950/50 opacity-60'
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 flex-wrap">
                  <span className="font-mono font-bold text-indigo-400">{l.code}</span>
                  <span className="px-2 py-0.5 rounded bg-zinc-800 text-zinc-300">{CAT_LABELS[l.category] || l.category}</span>
                  <span className={`px-2 py-0.5 rounded border ${sm.cls}`}>{sm.label}</span>
                  <span className="text-zinc-500 font-mono">复现 {l.hitCount} 次</span>
                </div>
                <div className="flex items-center gap-1.5">
                  <select
                    value={l.status}
                    onChange={(e) => updateMut.mutate({ id: l.id, body: { status: e.target.value } })}
                    className="rounded-lg bg-zinc-950 border border-zinc-700 px-2 py-1 text-[11px] text-zinc-200"
                  >
                    <option value="pending_verify">待验证</option>
                    <option value="observed">观察中</option>
                    <option value="confirmed">已证实</option>
                    <option value="rule">硬规则</option>
                    <option value="invalid">已证伪</option>
                  </select>
                  <button
                    onClick={() => updateMut.mutate({ id: l.id, body: { hitCount: l.hitCount + 1 } })}
                    className="px-2 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200"
                    title="记录再次命中"
                  >
                    +1 复现
                  </button>
                  <button
                    onClick={() => updateMut.mutate({ id: l.id, body: { enabled: !l.enabled } })}
                    className={`p-1.5 rounded-lg border ${l.enabled ? 'border-emerald-700/50 text-emerald-400' : 'border-zinc-700 text-zinc-500'}`}
                    title={l.enabled ? '已注入 AI 提示词（点击停用）' : '已停用（点击启用）'}
                  >
                    <Power className="w-3.5 h-3.5" />
                  </button>
                  <button
                    onClick={() => deleteMut.mutate(l.id)}
                    className="p-1.5 rounded-lg text-zinc-500 hover:text-red-400 hover:bg-zinc-800"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              </div>
              <div className="text-sm font-medium text-zinc-100">{l.symptom}</div>
              {l.cause && <div className="text-zinc-400">成因：{l.cause}</div>}
              <div className="rounded-xl bg-emerald-950/25 border border-emerald-800/40 px-3 py-2 text-emerald-200 flex items-start gap-2">
                <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0 mt-0.5" />
                <span>规避做法：{l.remedy}</span>
              </div>
              {l.evidence && <div className="text-[11px] text-zinc-500">证据来源：{l.evidence}</div>}
            </div>
          );
        })}
      </div>
    </div>
  );
}
