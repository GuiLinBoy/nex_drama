import React, { useState } from 'react';
import { useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertCircle,
  Check,
  History,
  ImagePlus,
  Layers,
  Mic,
  Plus,
  Scissors,
  Sparkles,
  Upload,
  User,
  Volume2,
  Wand2,
  X,
} from 'lucide-react';
import { api, AssetItem } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

export function AssetsVoicesPage() {
  const { projectId } = useParams();
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);
  const setTaskDrawerOpen = useUIStore((s) => s.setTaskDrawerOpen);

  const [tab, setTab] = useState<'assets' | 'voices'>('assets');
  const [typeFilter, setTypeFilter] = useState<'all' | 'character' | 'scene' | 'prop'>('all');
  const [newAsset, setNewAsset] = useState({ assetType: 'character', name: '', detailText: '', voiceDesc: '', promptText: '' });
  const [editing, setEditing] = useState<AssetItem | null>(null);
  const [zoomImg, setZoomImg] = useState<{ url: string; title: string } | null>(null);

  // Multi-ref image edit modal state (matching tools-magpie/gen_edit.py workflow)
  const [imgEditTarget, setImgEditTarget] = useState<AssetItem | null>(null);
  const [imgEditForm, setImgEditForm] = useState({
    baseMediaId: '',
    refMediaIds: [] as string[],
    label: '',
    size: '',
    prompt: '',
  });

  // Voice cutter state
  const [voiceCut, setVoiceCut] = useState({
    characterCode: '',
    displayName: '',
    sourceClipId: '',
    startSec: 0.5,
    endSec: 4.5,
    sampleText: '',
  });

  const projQ = useQuery({
    queryKey: ['project', projectId],
    queryFn: () => api.getProject(projectId!),
    enabled: Boolean(projectId),
  });

  const createAssetMut = useMutation({
    mutationFn: () => api.createAsset(projectId!, newAsset),
    onSuccess: (res) => {
      pushToast('success', `资产 ${res.code} 创建成功`);
      setNewAsset({ assetType: 'character', name: '', detailText: '', voiceDesc: '', promptText: '' });
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const updateAssetMut = useMutation({
    mutationFn: (a: AssetItem) =>
      api.updateAsset(a.id, {
        name: a.name,
        detailText: a.detailText,
        voiceDesc: a.voiceDesc,
        promptText: a.promptText,
        sheetPromptText: a.sheetPromptText,
      }),
    onSuccess: () => {
      pushToast('success', '资产设定与提示词已保存');
      setEditing(null);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const genImgMut = useMutation({
    mutationFn: ({ assetId, isSheet }: { assetId: string; isSheet?: boolean }) =>
      api.generateAssetImage(assetId, { isSheet: Boolean(isSheet) }),
    onSuccess: () => {
      pushToast('success', '生图任务已入队（自动保留历史版本不覆盖，并核验比例 ≤16% 裁切）');
      setTaskDrawerOpen(true);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const editImgMut = useMutation({
    mutationFn: () =>
      api.editAssetImage(imgEditTarget!.id, {
        prompt: imgEditForm.prompt,
        label: imgEditForm.label,
        size: imgEditForm.size,
        baseMediaId: imgEditForm.baseMediaId || undefined,
        refMediaIds: imgEditForm.refMediaIds,
      }),
    onSuccess: () => {
      pushToast('success', '多图改图 / 锁脸变体任务已入队，完成后作为新版本入库不覆盖旧图');
      setImgEditTarget(null);
      setTaskDrawerOpen(true);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const selectVerMut = useMutation({
    mutationFn: ({ assetId, versionId }: { assetId: string; versionId: string }) =>
      api.selectAssetVersion(assetId, versionId),
    onSuccess: (res) => {
      pushToast('success', `已切换为 v${res.versionNo} 作为当前参考图`);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const aiPromptMut = useMutation({
    mutationFn: (assetId: string) => api.aiPromptAsset(assetId),
    onSuccess: () => {
      pushToast('info', 'AI 正在结合全片视觉圣经与经验库起草资产提示词…');
      setTaskDrawerOpen(true);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const uploadImgMut = useMutation({
    mutationFn: async ({ assetId, file }: { assetId: string; file: File }) => {
      const up = await api.uploadMedia(file, projectId);
      await api.updateAsset(assetId, { imageMediaId: up.id });
      await api.setAssetStatus(assetId, 'generated');
    },
    onSuccess: () => {
      pushToast('success', '参考图已作为新版本上传并绑定（旧版保留在历史条中）');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const approveAssetMut = useMutation({
    mutationFn: (assetId: string) => api.setAssetStatus(assetId, 'approved'),
    onSuccess: () => {
      pushToast('success', '资产已标为通过（approved）');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const cutVoiceMut = useMutation({
    mutationFn: () => api.cutVoice(projectId!, voiceCut),
    onSuccess: () => {
      pushToast('success', '音色截取任务已入队（FFmpeg 16kHz 单声道 WAV）');
      setTaskDrawerOpen(true);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const approveVoiceMut = useMutation({
    mutationFn: (voiceId: string) => api.setVoiceStatus(voiceId, 'approved'),
    onSuccess: () => {
      pushToast('success', '音色模板已通过并绑定，后续同角色对白将自动引用');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const data = projQ.data;
  if (!data) return <div className="p-8 text-sm text-zinc-400">正在加载资产与音色中心…</div>;

  const assets = data.assets.filter((a) => typeFilter === 'all' || a.assetType === typeFilter);
  const assetsWithImages = data.assets.filter((a) => Boolean(a.imageMediaId));
  const voiceAudit = data.voiceAudit;
  const selectedClipForVoice = data.clips.find((c) => c.id === voiceCut.sourceClipId);

  const openEditModal = (a: AssetItem) => {
    setImgEditTarget(a);
    setImgEditForm({
      baseMediaId: a.imageMediaId || '',
      refMediaIds: [],
      label: `v${(a.versions?.length || 0) + 1}-改图`,
      size: '',
      prompt: a.promptText || '',
    });
  };

  return (
    <div className="max-w-7xl w-full mx-auto px-6 py-6 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-bold text-zinc-100">资产多版本与音色收尾中心</h1>
          <p className="text-xs text-zinc-400 mt-0.5">
            每次生图、多图改图（/images/edits 锁脸变体）与手动上传均保留 v1…vN 版本不覆盖，随时对比切换。
          </p>
        </div>
        <div className="inline-flex rounded-xl bg-zinc-900 border border-zinc-800 p-1 gap-1">
          <button
            onClick={() => setTab('assets')}
            className={`px-3.5 py-1.5 rounded-lg text-xs font-medium ${tab === 'assets' ? 'bg-indigo-600 text-white' : 'text-zinc-400'}`}
          >
            视觉资产 ({data.assets.length})
          </button>
          <button
            onClick={() => setTab('voices')}
            className={`px-3.5 py-1.5 rounded-lg text-xs font-medium flex items-center gap-1.5 ${tab === 'voices' ? 'bg-indigo-600 text-white' : 'text-zinc-400'}`}
          >
            <Volume2 className="w-3.5 h-3.5" />
            角色音色 ({data.voices.length})
            {voiceAudit.pending > 0 && (
              <span className="px-1.5 py-0.2 rounded-full text-[10px] bg-amber-500/25 text-amber-300">{voiceAudit.pending} 待收尾</span>
            )}
          </button>
        </div>
      </div>

      {tab === 'assets' ? (
        <>
          {/* Quick create asset bar */}
          <div className="rounded-2xl border border-zinc-800 bg-zinc-900/60 p-4 grid grid-cols-1 md:grid-cols-12 gap-3 text-xs">
            <select
              value={newAsset.assetType}
              onChange={(e) => setNewAsset({ ...newAsset, assetType: e.target.value })}
              className="md:col-span-2 rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            >
              <option value="character">角色 (C)</option>
              <option value="scene">场景 (S)</option>
              <option value="prop">道具 (P)</option>
            </select>
            <input
              value={newAsset.name}
              onChange={(e) => setNewAsset({ ...newAsset, name: e.target.value })}
              placeholder="资产名称（如：农民·贝雷帽 / 阴天麦田平原）"
              className="md:col-span-3 rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            />
            <input
              value={newAsset.promptText}
              onChange={(e) => setNewAsset({ ...newAsset, promptText: e.target.value })}
              placeholder="生图提示词（可留空后点击 AI 生成）"
              className="md:col-span-5 rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            />
            <button
              onClick={() => createAssetMut.mutate()}
              disabled={!newAsset.name.trim() || createAssetMut.isPending}
              className="md:col-span-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium flex items-center justify-center gap-1 py-2"
            >
              <Plus className="w-3.5 h-3.5" />
              添加资产
            </button>
          </div>

          <div className="flex gap-2">
            {(['all', 'character', 'scene', 'prop'] as const).map((k) => (
              <button
                key={k}
                onClick={() => setTypeFilter(k)}
                className={`px-3 py-1 rounded-lg text-xs border ${
                  typeFilter === k ? 'bg-zinc-800 border-indigo-500 text-zinc-100' : 'border-zinc-800 text-zinc-400'
                }`}
              >
                {k === 'all' ? '全部' : k === 'character' ? '角色' : k === 'scene' ? '场景' : '道具'}
              </button>
            ))}
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-5">
            {assets.map((a) => {
              const versions = a.versions || [];
              return (
                <div key={a.id} className="rounded-2xl border border-zinc-800 bg-zinc-900/70 overflow-hidden flex flex-col">
                  <div className="relative h-64 bg-zinc-950 flex items-center justify-center overflow-hidden">
                    {a.imageUrl ? (
                      <img
                        src={a.imageUrl}
                        alt={a.name}
                        onClick={() => setZoomImg({ url: a.imageUrl!, title: `${a.code} · ${a.name}` })}
                        className="w-full h-full object-contain cursor-zoom-in"
                      />
                    ) : (
                      <div className="text-zinc-600 flex flex-col items-center gap-1.5">
                        <User className="w-8 h-8" />
                        <span className="text-xs">尚未生成参考图</span>
                      </div>
                    )}
                    <span className="absolute top-2.5 left-2.5 px-2 py-0.5 rounded-md text-[10px] font-mono bg-zinc-950/85 border border-zinc-700 text-zinc-200">
                      {a.code}
                    </span>
                    <span
                      className={`absolute top-2.5 right-2.5 px-2 py-0.5 rounded-md text-[10px] font-medium ${
                        a.status === 'approved'
                          ? 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/40'
                          : a.status === 'generated'
                          ? 'bg-amber-500/20 text-amber-300 border border-amber-500/40'
                          : 'bg-zinc-800 text-zinc-400'
                      }`}
                    >
                      {a.status}
                    </span>
                  </div>

                  {/* Multi-version history strip (no-clobber v1..vN) */}
                  {versions.length > 0 && (
                    <div className="px-3 py-2 border-t border-zinc-800/80 bg-zinc-950/70 flex items-center gap-1.5 overflow-x-auto">
                      <History className="w-3 h-3 text-zinc-500 shrink-0" />
                      {versions.map((v) => (
                        <button
                          key={v.id}
                          onClick={() => selectVerMut.mutate({ assetId: a.id, versionId: v.id })}
                          title={`${v.label} (${v.operation}) ${v.sizeLabel}`}
                          className={`relative shrink-0 rounded-md overflow-hidden border bg-black transition ${
                            v.status === 'selected' ? 'border-indigo-400 ring-1 ring-indigo-400' : 'border-zinc-700 opacity-75 hover:opacity-100'
                          }`}
                        >
                          <img src={v.imageUrl} alt={v.label} className="w-12 h-12 object-contain" />
                          <span className="absolute bottom-0 inset-x-0 bg-black/75 text-[9px] font-mono text-center text-zinc-100 leading-tight">
                            v{v.versionNo}
                          </span>
                        </button>
                      ))}
                    </div>
                  )}

                  <div className="p-4 flex-1 flex flex-col gap-2.5 text-xs">
                    <div className="flex justify-between items-center">
                      <h3 className="text-sm font-semibold text-zinc-100">{a.name}</h3>
                      {a.width && a.height && <span className="text-[11px] font-mono text-zinc-500">{a.width}×{a.height}</span>}
                    </div>
                    <p className="text-zinc-400 line-clamp-2">{a.promptText || a.detailText || '暂无提示词描述'}</p>
                    {a.voiceDesc && <p className="text-[11px] text-indigo-300/90">音色：{a.voiceDesc}</p>}

                    <div className="mt-auto pt-3 border-t border-zinc-800 flex flex-wrap gap-1.5">
                      <button
                        onClick={() => setEditing(a)}
                        className="px-2.5 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200"
                      >
                        设定
                      </button>
                      <button
                        onClick={() => aiPromptMut.mutate(a.id)}
                        className="px-2.5 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-violet-300 flex items-center gap-1"
                      >
                        <Wand2 className="w-3 h-3" />
                        AI词
                      </button>
                      <button
                        onClick={() => genImgMut.mutate({ assetId: a.id })}
                        className="px-2.5 py-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white flex items-center gap-1"
                      >
                        <ImagePlus className="w-3 h-3" />
                        生图
                      </button>
                      <button
                        onClick={() => openEditModal(a)}
                        className="px-2.5 py-1 rounded-lg bg-sky-600/20 hover:bg-sky-600/30 border border-sky-500/40 text-sky-200 flex items-center gap-1"
                        title="基于底图+多张参考图走 /v1/images/edits（锁脸换装/去帽/改构图）"
                      >
                        <Layers className="w-3 h-3" />
                        多图改图
                      </button>
                      <label className="px-2.5 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200 cursor-pointer flex items-center gap-1">
                        <Upload className="w-3 h-3" />
                        上传
                        <input
                          type="file"
                          accept="image/*"
                          className="hidden"
                          onChange={(e) => {
                            const f = e.target.files?.[0];
                            if (f) uploadImgMut.mutate({ assetId: a.id, file: f });
                          }}
                        />
                      </label>
                      {a.imageUrl && a.status !== 'approved' && (
                        <button
                          onClick={() => approveAssetMut.mutate(a.id)}
                          className="px-2.5 py-1 rounded-lg bg-emerald-600/20 hover:bg-emerald-600/30 border border-emerald-500/40 text-emerald-300 flex items-center gap-1"
                        >
                          <Check className="w-3 h-3" />
                          通过
                        </button>
                      )}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        </>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
          {/* Voice Closeout Audit Panel */}
          <div className="lg:col-span-5 space-y-4">
            <div className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-3">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold text-zinc-100 flex items-center gap-2">
                  <Mic className="w-4 h-4 text-indigo-400" />
                  首次开口音色收尾审计
                </h2>
                <span className="text-xs font-mono text-zinc-400">
                  已完成 {voiceAudit.complete} / {voiceAudit.characters.length}
                </span>
              </div>
              {voiceAudit.characters.length === 0 ? (
                <p className="text-xs text-zinc-500">当前尚无已通过的角色开口视频；首次开口片段通过后将自动触发收尾提醒。</p>
              ) : (
                <div className="space-y-2">
                  {voiceAudit.characters.map((ch) => (
                    <div
                      key={ch.characterCode}
                      className={`rounded-xl border p-3 text-xs space-y-1.5 ${
                        ch.complete ? 'border-emerald-800/50 bg-emerald-950/20' : 'border-amber-700/50 bg-amber-950/20'
                      }`}
                    >
                      <div className="flex justify-between items-center">
                        <span className="font-semibold text-zinc-100">
                          {ch.name} <span className="font-mono text-zinc-400">({ch.characterCode})</span>
                        </span>
                        <span className={ch.complete ? 'text-emerald-400' : 'text-amber-300'}>{ch.state}</span>
                      </div>
                      <p className="text-zinc-400">{ch.action} · 来源 {ch.sourceClip}</p>
                      {!ch.complete && (
                        <button
                          onClick={() =>
                            setVoiceCut((v) => ({
                              ...v,
                              characterCode: ch.characterCode,
                              displayName: ch.name,
                              sourceClipId: ch.sourceClipId,
                            }))
                          }
                          className="text-indigo-400 hover:text-indigo-300 font-medium"
                        >
                          载入右侧截取台 →
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-3">
              <h2 className="text-sm font-semibold text-zinc-100">已登记音色模板</h2>
              {data.voices.length === 0 ? (
                <p className="text-xs text-zinc-500">尚未截取音色模板。</p>
              ) : (
                data.voices.map((v) => (
                  <div key={v.id} className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-3 space-y-2 text-xs">
                    <div className="flex justify-between items-center">
                      <span className="font-semibold text-zinc-100">
                        {v.displayName || v.characterCode} <span className="font-mono text-zinc-400">[{v.characterCode}音色参考]</span>
                      </span>
                      <span className={v.status === 'approved' ? 'text-emerald-400' : 'text-amber-300'}>{v.status}</span>
                    </div>
                    <p className="text-zinc-400">
                      来源 {v.sourceClipCode} · {v.startSec.toFixed(2)}s–{v.endSec.toFixed(2)}s（{(v.endSec - v.startSec).toFixed(2)}s）
                    </p>
                    {v.audioUrl && <audio src={v.audioUrl} controls className="w-full h-9" />}
                    {v.audioUrl && v.status !== 'approved' && (
                      <button
                        onClick={() => approveVoiceMut.mutate(v.id)}
                        className="px-3 py-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white font-medium flex items-center gap-1"
                      >
                        <Check className="w-3.5 h-3.5" />
                        确认采用此音色模板
                      </button>
                    )}
                  </div>
                ))
              )}
            </div>
          </div>

          {/* Interactive Voice Cutter */}
          <div className="lg:col-span-7 rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-4 text-xs">
            <div>
              <h2 className="text-sm font-semibold text-zinc-100 flex items-center gap-2">
                <Scissors className="w-4 h-4 text-indigo-400" />
                音色模板截取台（建议 3–5 秒，16kHz 单声道 WAV）
              </h2>
              <p className="text-zinc-400 mt-0.5">播放首次开口视频，定位纯净单人对白起止秒数（前后各留 0.2s），一键截取并入库。</p>
            </div>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
              <label className="space-y-1">
                <span className="text-zinc-400">角色编号（如 C00001）</span>
                <input
                  value={voiceCut.characterCode}
                  onChange={(e) => setVoiceCut({ ...voiceCut, characterCode: e.target.value })}
                  placeholder="C00001"
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
                />
              </label>
              <label className="space-y-1">
                <span className="text-zinc-400">来源视频片段</span>
                <select
                  value={voiceCut.sourceClipId}
                  onChange={(e) => setVoiceCut({ ...voiceCut, sourceClipId: e.target.value })}
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                >
                  <option value="">选择已有视频的片段…</option>
                  {data.clips
                    .filter((c) => c.finalVideoUrl || c.draftVideoUrl)
                    .map((c) => (
                      <option key={c.id} value={c.id}>{c.code} ({c.durationSec}s)</option>
                    ))}
                </select>
              </label>
              <label className="space-y-1">
                <span className="text-zinc-400">起始秒数</span>
                <input
                  type="number"
                  step="0.1"
                  min={0}
                  value={voiceCut.startSec}
                  onChange={(e) => setVoiceCut({ ...voiceCut, startSec: Number(e.target.value) })}
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
                />
              </label>
              <label className="space-y-1">
                <span className="text-zinc-400">结束秒数（当前时长：{(voiceCut.endSec - voiceCut.startSec).toFixed(2)}s）</span>
                <input
                  type="number"
                  step="0.1"
                  min={0.5}
                  value={voiceCut.endSec}
                  onChange={(e) => setVoiceCut({ ...voiceCut, endSec: Number(e.target.value) })}
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
                />
              </label>
              <label className="space-y-1 sm:col-span-2">
                <span className="text-zinc-400">定音台词原文</span>
                <input
                  value={voiceCut.sampleText}
                  onChange={(e) => setVoiceCut({ ...voiceCut, sampleText: e.target.value })}
                  placeholder="填写该区间内的准确台词"
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                />
              </label>
            </div>
            {voiceCut.endSec - voiceCut.startSec > 5 && (
              <div className="flex items-center gap-2 text-amber-300 bg-amber-500/10 border border-amber-500/30 rounded-lg p-2.5">
                <AlertCircle className="w-4 h-4 shrink-0" />
                <span>参考音频超过 5 秒容易引发开头乱语，建议裁剪在 3–4.5 秒。</span>
              </div>
            )}
            {selectedClipForVoice && (selectedClipForVoice.finalVideoUrl || selectedClipForVoice.draftVideoUrl) && (
              <video
                src={selectedClipForVoice.finalVideoUrl || selectedClipForVoice.draftVideoUrl}
                controls
                className="w-full rounded-xl max-h-72 bg-black"
              />
            )}
            <button
              onClick={() => cutVoiceMut.mutate()}
              disabled={!voiceCut.characterCode || !voiceCut.sourceClipId || cutVoiceMut.isPending}
              className="px-4 py-2 rounded-xl bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium inline-flex items-center gap-1.5"
            >
              <Sparkles className="w-3.5 h-3.5" />
              截取并生成 16kHz 音色模板
            </button>
          </div>
        </div>
      )}

      {/* Multi-Ref Image Edit Modal (/v1/images/edits) */}
      {imgEditTarget && (
        <div className="fixed inset-0 z-50 bg-black/75 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="w-full max-w-2xl rounded-2xl border border-zinc-800 bg-zinc-900 p-6 space-y-4 text-xs max-h-[90vh] overflow-y-auto">
            <div className="flex items-center justify-between">
              <div>
                <h3 className="text-base font-semibold text-zinc-100">多图改图 / 锁脸变体：{imgEditTarget.code} {imgEditTarget.name}</h3>
                <p className="text-zinc-400">基于底图 + 可选附加参考图调用 `/v1/images/edits`，生成结果自动追加为新版本，不覆盖旧图。</p>
              </div>
              <button onClick={() => setImgEditTarget(null)} className="p-1.5 rounded-lg text-zinc-400 hover:bg-zinc-800">
                <X className="w-4 h-4" />
              </button>
            </div>

            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <label className="space-y-1 sm:col-span-2">
                <span className="text-zinc-400">主底图（第 1 张图，锁脸/锁构图基准）</span>
                <select
                  value={imgEditForm.baseMediaId}
                  onChange={(e) => setImgEditForm({ ...imgEditForm, baseMediaId: e.target.value })}
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                >
                  <option value="">不选底图（仅用下方附加参考图）</option>
                  {assetsWithImages.map((item) => (
                    <option key={item.id} value={item.imageMediaId || ''}>
                      {item.code} · {item.name}
                    </option>
                  ))}
                </select>
              </label>
              <label className="space-y-1">
                <span className="text-zinc-400">输出尺寸</span>
                <select
                  value={imgEditForm.size}
                  onChange={(e) => setImgEditForm({ ...imgEditForm, size: e.target.value })}
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100 font-mono"
                >
                  <option value="">按作品画幅自动</option>
                  <option value="1536x1024">1536x1024 (横)</option>
                  <option value="1024x1536">1024x1536 (竖)</option>
                  <option value="1024x1024">1024x1024 (方)</option>
                </select>
              </label>
            </div>

            <div className="space-y-1.5">
              <span className="text-zinc-400">附加参考图（多图合成时勾选，提示词中按顺序称“第 2、3 张图”）</span>
              <div className="flex flex-wrap gap-1.5">
                {assetsWithImages.map((item) => {
                  const mid = item.imageMediaId!;
                  const active = imgEditForm.refMediaIds.includes(mid);
                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() =>
                        setImgEditForm((f) => ({
                          ...f,
                          refMediaIds: f.refMediaIds.includes(mid) ? f.refMediaIds.filter((x) => x !== mid) : [...f.refMediaIds, mid],
                        }))
                      }
                      className={`px-2.5 py-1 rounded-lg border flex items-center gap-1.5 ${
                        active ? 'bg-sky-600/25 border-sky-400 text-sky-200' : 'bg-zinc-950 border-zinc-800 text-zinc-400'
                      }`}
                    >
                      <span className="font-mono">{item.code}</span>
                      <span>{item.name}</span>
                    </button>
                  );
                })}
              </div>
            </div>

            <label className="block space-y-1">
              <span className="text-zinc-400">版本标签</span>
              <input
                value={imgEditForm.label}
                onChange={(e) => setImgEditForm({ ...imgEditForm, label: e.target.value })}
                placeholder="如：v2-无帽锁脸 / v3-阴天宽正面"
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
              />
            </label>

            <label className="block space-y-1">
              <span className="text-zinc-400">改图提示词 *</span>
              <textarea
                rows={4}
                value={imgEditForm.prompt}
                onChange={(e) => setImgEditForm({ ...imgEditForm, prompt: e.target.value })}
                placeholder="以图中这个人为准，保持脸、八字胡、服装和光线完全不变，只把头上的贝雷帽去掉…"
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2.5 text-zinc-100 leading-relaxed"
              />
            </label>

            <div className="flex justify-end gap-2 pt-2">
              <button onClick={() => setImgEditTarget(null)} className="px-4 py-2 rounded-lg border border-zinc-700 text-zinc-300">
                取消
              </button>
              <button
                onClick={() => editImgMut.mutate()}
                disabled={!imgEditForm.prompt.trim() || editImgMut.isPending}
                className="px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium"
              >
                提交改图生成新版本
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Edit Asset Modal */}
      {editing && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="w-full max-w-xl rounded-2xl border border-zinc-800 bg-zinc-900 p-6 space-y-4 text-xs">
            <h3 className="text-base font-semibold text-zinc-100">编辑资产：{editing.code}</h3>
            <label className="block space-y-1">
              <span className="text-zinc-400">名称</span>
              <input
                value={editing.name}
                onChange={(e) => setEditing({ ...editing, name: e.target.value })}
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
              />
            </label>
            <label className="block space-y-1">
              <span className="text-zinc-400">设定详情（修改将自动把已通过资产降级为待重新生成）</span>
              <textarea
                rows={3}
                value={editing.detailText}
                onChange={(e) => setEditing({ ...editing, detailText: e.target.value })}
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2.5 text-zinc-100"
              />
            </label>
            {editing.assetType === 'character' && (
              <label className="block space-y-1">
                <span className="text-zinc-400">角色音色描述句（中文）</span>
                <input
                  value={editing.voiceDesc}
                  onChange={(e) => setEditing({ ...editing, voiceDesc: e.target.value })}
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
                />
              </label>
            )}
            <label className="block space-y-1">
              <span className="text-zinc-400">生图提示词</span>
              <textarea
                rows={4}
                value={editing.promptText}
                onChange={(e) => setEditing({ ...editing, promptText: e.target.value })}
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2.5 text-zinc-100 font-mono"
              />
            </label>
            <div className="flex justify-end gap-2 pt-2">
              <button onClick={() => setEditing(null)} className="px-4 py-2 rounded-lg border border-zinc-700 text-zinc-300">
                取消
              </button>
              <button
                onClick={() => updateAssetMut.mutate(editing)}
                className="px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium"
              >
                保存修改
              </button>
            </div>
          </div>
        </div>
      )}
      {zoomImg && (
        <div
          onClick={() => setZoomImg(null)}
          className="fixed inset-0 z-50 bg-black/90 flex flex-col items-center justify-center p-6 gap-3 cursor-zoom-out"
        >
          <img src={zoomImg.url} alt={zoomImg.title} className="max-w-full max-h-[88vh] object-contain rounded-xl shadow-2xl" />
          <span className="text-xs text-zinc-300">{zoomImg.title}（点击任意处关闭）</span>
        </div>
      )}
    </div>
  );
}
