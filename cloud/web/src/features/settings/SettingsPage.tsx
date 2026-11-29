import React, { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, KeyRound, Plus, PlugZap, Save, Shield, Trash2 } from 'lucide-react';
import { api, ProviderProfile } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

const CATEGORIES = [
  { id: 'llm', label: 'LLM 导演编排', drivers: ['openai-compat'], defaultBase: 'https://api.openai.com/v1', defaultModel: 'gpt-4.1' },
  { id: 'image', label: '图像生成与多图改图', drivers: ['openai-compat', 'nexorai'], defaultBase: 'http://127.0.0.1:3425/v1', defaultModel: 'gpt-image-2.6' },
  { id: 'video', label: '视频生成 (ComfyUI / 云API)', drivers: ['comfyui', 'minimax_h3', 'generic_http'], defaultBase: 'http://127.0.0.1:8188', defaultModel: 'MiniMax-H3' },
  { id: 'tts', label: '旁白与配音', drivers: ['compshare-indextts', 'openai-tts'], defaultBase: 'https://cp.compshare.cn', defaultModel: 'IndexTTS-2.5' },
  { id: 'asr', label: 'ASR 识别（可选）', drivers: ['http-asr'], defaultBase: '', defaultModel: 'paraformer-zh' },
] as const;

export function SettingsPage() {
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);

  const providersQ = useQuery({ queryKey: ['providers'], queryFn: () => api.listProviders() });
  const runtimeQ = useQuery({ queryKey: ['runtime-settings'], queryFn: () => api.getRuntimeSettings() });

  const [form, setForm] = useState({
    category: 'llm',
    driver: 'openai-compat',
    name: '',
    baseUrl: 'https://api.openai.com/v1',
    apiKey: '',
    defaultModel: 'gpt-4.1',
    configText: '',
    isDefault: true,
  });

  const [limits, setLimits] = useState({
    h3MaxRunning: 3,
    imageMaxRunning: 2,
    imageDailyCap: 50,
    activeProjectsMax: 5,
    defaultWorkflowMode: 'streamlined',
  });

  useEffect(() => {
    const d = runtimeQ.data;
    if (!d) return;
    setLimits({
      h3MaxRunning: Number(d.h3MaxRunning || 3),
      imageMaxRunning: Number(d.imageMaxRunning || 2),
      imageDailyCap: Number(d.imageDailyCap || 50),
      activeProjectsMax: Number(d.activeProjectsMax || 5),
      defaultWorkflowMode: String(d.defaultWorkflowMode || 'streamlined'),
    });
  }, [runtimeQ.data]);

  const createMut = useMutation({
    mutationFn: () => {
      let config: Record<string, unknown> = {};
      if (form.configText.trim()) {
        config = JSON.parse(form.configText);
      }
      return api.createProvider({
        category: form.category,
        driver: form.driver,
        name: form.name,
        baseUrl: form.baseUrl,
        apiKey: form.apiKey,
        defaultModel: form.defaultModel,
        isDefault: form.isDefault,
        config,
      });
    },
    onSuccess: () => {
      pushToast('success', '渠道已保存（API Key 已使用 AES-256-GCM 加密入库）');
      setForm((f) => ({ ...f, name: '', apiKey: '', configText: '' }));
      qc.invalidateQueries({ queryKey: ['providers'] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const deleteMut = useMutation({
    mutationFn: (id: string) => api.deleteProvider(id),
    onSuccess: () => {
      pushToast('info', '已删除渠道配置');
      qc.invalidateQueries({ queryKey: ['providers'] });
    },
  });

  const testMut = useMutation({
    mutationFn: (id: string) => api.testProvider(id),
    onSuccess: (res) => {
      if (res.ok) pushToast('success', `连通性测试通过：${JSON.stringify(res).slice(0, 180)}`);
      else pushToast('error', `测试失败：${String(res.error || '未知错误')}`);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const saveLimitsMut = useMutation({
    mutationFn: () => api.updateRuntimeSettings(limits),
    onSuccess: () => {
      pushToast('success', '全局并发与默认工作流策略已保存');
      qc.invalidateQueries({ queryKey: ['runtime-settings'] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const items: ProviderProfile[] = providersQ.data?.items || [];

  const handleCatChange = (catId: string) => {
    const meta = CATEGORIES.find((c) => c.id === catId)!;
    setForm((f) => ({
      ...f,
      category: catId,
      driver: meta.drivers[0],
      baseUrl: meta.defaultBase,
      defaultModel: meta.defaultModel,
    }));
  };

  return (
    <div className="max-w-6xl w-full mx-auto px-6 py-8 space-y-8">
      <div>
        <p className="text-xs font-mono uppercase tracking-wider text-indigo-400">PROVIDERS & RUNTIME / 平台配置</p>
        <h1 className="text-2xl font-bold mt-1">可配置 AI 驱动与安全密钥保险库</h1>
        <p className="text-sm text-zinc-400 mt-1">
          所有 API 密钥在服务端以 AES-256-GCM 绑定记录 AAD 加密存储，前端永不回传明文。支持随时切换模型、查询 H3 实时积分余额与调整全局并发上限。
        </p>
      </div>

      {/* Add Provider Form */}
      <div className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-6 space-y-4 text-xs">
        <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
          <KeyRound className="w-4 h-4 text-indigo-400" />
          新增模型 / 媒体服务渠道
        </div>
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <label className="space-y-1.5">
            <span className="text-zinc-400">能力分类</span>
            <select
              value={form.category}
              onChange={(e) => handleCatChange(e.target.value)}
              className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            >
              {CATEGORIES.map((c) => (
                <option key={c.id} value={c.id}>{c.label} ({c.id})</option>
              ))}
            </select>
          </label>

          <label className="space-y-1.5">
            <span className="text-zinc-400">驱动适配器</span>
            <select
              value={form.driver}
              onChange={(e) => setForm({ ...form, driver: e.target.value })}
              className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            >
              {(CATEGORIES.find((c) => c.id === form.category)?.drivers || []).map((d) => (
                <option key={d} value={d}>{d}</option>
              ))}
            </select>
          </label>

          <label className="space-y-1.5">
            <span className="text-zinc-400">显示名称 *</span>
            <input
              value={form.name}
              onChange={(e) => setForm({ ...form, name: e.target.value })}
              placeholder="如：NexorAI 生产主账号"
              className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            />
          </label>

          <label className="space-y-1.5">
            <span className="text-zinc-400">Base URL</span>
            <input
              value={form.baseUrl}
              onChange={(e) => setForm({ ...form, baseUrl: e.target.value })}
              placeholder="https://..."
              className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>

          <label className="space-y-1.5">
            <span className="text-zinc-400">默认模型名</span>
            <input
              value={form.defaultModel}
              onChange={(e) => setForm({ ...form, defaultModel: e.target.value })}
              className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>

          <label className="space-y-1.5">
            <span className="text-zinc-400">API Key / Bearer Token（本机 ComfyUI/Magpie 可留空）</span>
            <input
              type="password"
              value={form.apiKey}
              onChange={(e) => setForm({ ...form, apiKey: e.target.value })}
              placeholder="sk-...（无认证端点可不填）"
              className="w-full rounded-xl bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>
          {form.driver === 'comfyui' && (
            <label className="space-y-1.5 md:col-span-3">
              <span className="text-zinc-400">ComfyUI 高级配置 JSON（可选：自定义 textEncoder / ref2vaUnet / fl2vaUnet / defaultSteps / workflowTemplates）</span>
              <textarea
                rows={3}
                value={form.configText}
                onChange={(e) => setForm({ ...form, configText: e.target.value })}
                placeholder='{"defaultSteps": 4, "textEncoder": "qwen3vl_32b_minimax_h3_nvfp4_awq.safetensors"}'
                className="w-full rounded-xl bg-zinc-950 border border-zinc-700 p-2.5 text-zinc-100 font-mono text-[11px]"
              />
            </label>
          )}
        </div>

        <div className="flex items-center justify-between pt-2">
          <label className="flex items-center gap-2 text-zinc-300">
            <input
              type="checkbox"
              checked={form.isDefault}
              onChange={(e) => setForm({ ...form, isDefault: e.target.checked })}
              className="accent-indigo-500"
            />
            设为该分类默认渠道
          </label>
          <button
            onClick={() => createMut.mutate()}
            disabled={!form.name.trim() || createMut.isPending}
            className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium flex items-center gap-1.5"
          >
            <Plus className="w-3.5 h-3.5" />
            保存加密渠道
          </button>
        </div>
      </div>

      {/* Existing Providers List */}
      <div className="space-y-3">
        <h2 className="text-sm font-semibold text-zinc-200">已配置渠道 ({items.length})</h2>
        {items.length === 0 ? (
          <div className="rounded-2xl border border-dashed border-zinc-800 p-10 text-center text-xs text-zinc-500">
            暂无渠道配置。请先在上方添加至少一个 LLM、生图（NexorAI）和生视频（MiniMax H3）渠道。
          </div>
        ) : (
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            {items.map((p) => (
              <div key={p.id} className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-4 space-y-2.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="px-2 py-0.5 rounded bg-indigo-500/15 border border-indigo-500/30 text-indigo-300 font-mono uppercase text-[10px]">
                      {p.category}
                    </span>
                    <span className="font-semibold text-sm text-zinc-100">{p.name}</span>
                    {p.isDefault && (
                      <span className="text-[10px] text-emerald-400 flex items-center gap-0.5">
                        <CheckCircle2 className="w-3 h-3" /> 默认
                      </span>
                    )}
                  </div>
                  <div className="flex gap-1.5">
                    <button
                      onClick={() => testMut.mutate(p.id)}
                      disabled={testMut.isPending}
                      className="px-2.5 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200 flex items-center gap-1"
                    >
                      <PlugZap className="w-3 h-3 text-amber-400" />
                      测试 / 查余额
                    </button>
                    <button
                      onClick={() => deleteMut.mutate(p.id)}
                      className="p-1.5 rounded-lg text-zinc-500 hover:text-red-400 hover:bg-zinc-800"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
                <div className="font-mono text-[11px] text-zinc-400 space-y-0.5">
                  <div>驱动：{p.driver} · 默认模型：{p.defaultModel || '—'}</div>
                  <div className="truncate">地址：{p.baseUrl || '默认官方地址'}</div>
                  <div>密钥：{p.hasApiKey ? p.apiKeyMask : '未配置密钥'}</div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Global Concurrency & Workflow Limits */}
      <div className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-6 space-y-4 text-xs">
        <div className="flex items-center gap-2 text-sm font-semibold text-zinc-100">
          <Shield className="w-4 h-4 text-emerald-400" />
          全局并发名额池与默认工作流护栏
        </div>
        <div className="grid grid-cols-2 md:grid-cols-5 gap-4">
          <label className="space-y-1">
            <span className="text-zinc-400">H3/TTS 最大并发</span>
            <input
              type="number"
              min={1}
              value={limits.h3MaxRunning}
              onChange={(e) => setLimits({ ...limits, h3MaxRunning: Number(e.target.value) })}
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>
          <label className="space-y-1">
            <span className="text-zinc-400">生图最大并发</span>
            <input
              type="number"
              min={1}
              value={limits.imageMaxRunning}
              onChange={(e) => setLimits({ ...limits, imageMaxRunning: Number(e.target.value) })}
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>
          <label className="space-y-1">
            <span className="text-zinc-400">每日生图总量上限</span>
            <input
              type="number"
              min={1}
              value={limits.imageDailyCap}
              onChange={(e) => setLimits({ ...limits, imageDailyCap: Number(e.target.value) })}
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>
          <label className="space-y-1">
            <span className="text-zinc-400">并行作品上限</span>
            <input
              type="number"
              min={1}
              value={limits.activeProjectsMax}
              onChange={(e) => setLimits({ ...limits, activeProjectsMax: Number(e.target.value) })}
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
            />
          </label>
          <label className="space-y-1">
            <span className="text-zinc-400">默认审核流</span>
            <select
              value={limits.defaultWorkflowMode}
              onChange={(e) => setLimits({ ...limits, defaultWorkflowMode: e.target.value })}
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            >
              <option value="streamlined">精简三节点</option>
              <option value="strict">严格全环节</option>
              <option value="auto">自动流转</option>
            </select>
          </label>
        </div>
        <div className="flex justify-end">
          <button
            onClick={() => saveLimitsMut.mutate()}
            disabled={saveLimitsMut.isPending}
            className="px-4 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white font-medium flex items-center gap-1.5"
          >
            <Save className="w-3.5 h-3.5" />
            保存全局策略
          </button>
        </div>
      </div>
    </div>
  );
}
