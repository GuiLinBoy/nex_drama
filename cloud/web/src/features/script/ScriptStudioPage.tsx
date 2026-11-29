import React, { useEffect, useState } from 'react';
import { useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  AlertTriangle,
  BookMarked,
  BookOpen,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  Eye,
  Film,
  GitBranch,
  Image as ImageIcon,
  Maximize2,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Save,
  ShieldCheck,
  Sparkles,
  Square,
  Trash2,
  Upload,
  Wand2,
  X,
} from 'lucide-react';
import { api, ClipItem, ClipTake, PreflightReport } from '../../api/client';
import { MarkdownView, stripMarkdownPreview } from '../../components/MarkdownView';
import { useUIStore } from '../../stores/uiStore';

const MODE_LABELS: Record<string, string> = {
  r2v: '全参考 (R2V)',
  i2v: '严格首帧 (I2V)',
  flf: '首尾帧 (FLF)',
};

export function ScriptStudioPage() {
  const { projectId } = useParams();
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);
  const setTaskDrawerOpen = useUIStore((s) => s.setTaskDrawerOpen);

  const projQ = useQuery({
    queryKey: ['project', projectId],
    queryFn: () => api.getProject(projectId!),
    enabled: Boolean(projectId),
  });

  const data = projQ.data;
  const sortedDocs = React.useMemo(() => {
    const docs = data?.documents ? [...data.documents] : [];
    const orderRank = (t: string) => (t === 'source' ? 0 : t === 'outline' ? 1 : 2);
    return docs.sort((a, b) => orderRank(a.docType) - orderRank(b.docType));
  }, [data?.documents]);
  const sourceDoc = sortedDocs.find((d) => d.docType === 'source');
  const [activeDocId, setActiveDocId] = useState<string>('');
  const activeDoc = sortedDocs.find((d) => d.id === activeDocId) || sourceDoc || sortedDocs[0];
  const [docViewMode, setDocViewMode] = useState<'preview' | 'edit'>('preview');
  const [storyViewMode, setStoryViewMode] = useState<'preview' | 'edit'>('preview');
  const [sourceText, setSourceText] = useState('');
  const [selectedClipId, setSelectedClipId] = useState<string>('');

  // Project-level Continuity & Visual Bible drawer
  const [bibleOpen, setBibleOpen] = useState(false);
  const [visualBible, setVisualBible] = useState('');
  const [contBible, setContBible] = useState('');
  const [compRules, setCompRules] = useState('');

  // Clip editor state
  const [editPrompt, setEditPrompt] = useState('');
  const [editDuration, setEditDuration] = useState(6);
  const [editStory, setEditStory] = useState('');
  const [editContinueFrom, setEditContinueFrom] = useState('');
  const [editContinuityReason, setEditContinuityReason] = useState('');
  const [editGenMode, setEditGenMode] = useState<'r2v' | 'i2v' | 'flf'>('r2v');
  const [editSteps, setEditSteps] = useState(4);
  const [editUseLora, setEditUseLora] = useState(true);
  const [editRunTag, setEditRunTag] = useState('');
  const [selectedAssetIds, setSelectedAssetIds] = useState<string[]>([]);
  const [preflight, setPreflight] = useState<PreflightReport | null>(null);

  // Lightbox for 4x2 review contact sheet
  const [zoomImg, setZoomImg] = useState<string | null>(null);

  // Quick frame-generation modal (first_frame / last_frame)
  const [frameModal, setFrameModal] = useState<{ slot: 'first_frame' | 'last_frame'; prompt: string; baseMediaId: string; refMediaIds: string[] } | null>(null);

  // Quick log lesson modal from any take
  const [lessonModal, setLessonModal] = useState<{ symptom: string; remedy: string; evidence: string } | null>(null);

  useEffect(() => {
    if (activeDoc) {
      setSourceText(activeDoc.contentText);
      if (activeDocId !== activeDoc.id) setActiveDocId(activeDoc.id);
    }
  }, [activeDoc?.id, activeDoc?.sha256]);

  useEffect(() => {
    if (!data) return;
    setVisualBible(data.project.visualStyleBible || '');
    setContBible(data.project.continuityBible || '');
    setCompRules(data.project.complianceRules || '');
  }, [data?.project.id, data?.project.continuityBible, data?.project.visualStyleBible, data?.project.complianceRules]);

  const clips = data?.clips || [];
  const selectedClip: ClipItem | undefined = clips.find((c) => c.id === selectedClipId) || clips[0];

  useEffect(() => {
    if (!selectedClip) return;
    if (selectedClipId !== selectedClip.id) setSelectedClipId(selectedClip.id);
    setEditPrompt(selectedClip.promptText || '');
    setEditDuration(selectedClip.durationSec || 6);
    setEditStory(selectedClip.sourceStory || '');
    setEditContinueFrom(selectedClip.continueFromClipId || '');
    setEditContinuityReason(selectedClip.continuityReason || '');
    setEditGenMode(selectedClip.genMode || 'r2v');
    setEditSteps(selectedClip.samplingSteps || 4);
    setEditUseLora(selectedClip.useLora ?? true);
    setSelectedAssetIds(selectedClip.assets.map((a) => a.assetId));
    setPreflight(null);
  }, [selectedClip?.id, selectedClip?.updatedAt]);

  const saveBibleMut = useMutation({
    mutationFn: () =>
      api.updateProject(projectId!, {
        visualStyleBible: visualBible,
        continuityBible: contBible,
        complianceRules: compRules,
      }),
    onSuccess: () => {
      pushToast('success', '全片视觉与连续性圣经已保存，后续 AI 写词将自动注入');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const saveDocMut = useMutation({
    mutationFn: () =>
      api.upsertDocument(projectId!, {
        id: activeDoc?.id,
        docType: activeDoc?.docType || 'source',
        title: activeDoc?.title || '原稿剧本',
        contentText: sourceText,
      }),
    onSuccess: () => {
      pushToast('success', `${activeDoc?.title || '原稿'} 已保存到云端`);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const breakdownMut = useMutation({
    mutationFn: async () => {
      if (!activeDoc || activeDoc.docType === 'source') {
        await api.upsertDocument(projectId!, {
          id: sourceDoc?.id,
          docType: 'source',
          title: sourceDoc?.title || '原稿剧本',
          contentText: sourceText,
        });
      }
      return api.aiBreakdown(projectId!);
    },
    onSuccess: () => {
      pushToast('success', 'AI 全本拆解任务已入队（自动注入圣经与经验库）');
      setTaskDrawerOpen(true);
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const addClipMut = useMutation({
    mutationFn: () =>
      api.createClip(projectId!, {
        durationSec: 6,
        sourceStory: '新分镜桥段',
      }),
    onSuccess: (res) => {
      setSelectedClipId(res.id);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
      pushToast('success', `已添加片段 ${res.code}`);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const subshotMut = useMutation({
    mutationFn: () =>
      api.createSubshot(selectedClip!.id, {
        suffix: 'W',
        genMode: 'flf',
        durationSec: 5,
      }),
    onSuccess: (res) => {
      setSelectedClipId(res.id);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
      pushToast('success', `已拆出首尾帧子镜头 ${res.code}`);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const buildClipPatch = () => ({
    durationSec: editDuration,
    sourceStory: editStory,
    promptText: editPrompt,
    genMode: editGenMode,
    samplingSteps: editSteps,
    useLora: editUseLora,
    continueFromClipId: editContinueFrom || undefined,
    clearContinueFrom: !editContinueFrom,
    continuityReason: editContinuityReason,
    replaceAssets: true,
    assetBindings: selectedAssetIds.map((assetId) => ({ assetId, role: 'reference' })),
  });

  const saveClipMut = useMutation({
    mutationFn: () => api.updateClip(selectedClip!.id, buildClipPatch()),
    onSuccess: () => {
      pushToast('success', '分镜模式、参数与提示词已保存');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const uploadFrameMut = useMutation({
    mutationFn: async ({ slot, file }: { slot: 'first_frame' | 'last_frame'; file: File }) => {
      const up = await api.uploadMedia(file, projectId);
      await api.updateClip(selectedClip!.id, slot === 'first_frame' ? { firstFrameMediaId: up.id } : { lastFrameMediaId: up.id });
    },
    onSuccess: () => {
      pushToast('success', '锚点帧图片已上传并绑定');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const bindFrameAssetMut = useMutation({
    mutationFn: ({ slot, mediaId }: { slot: 'first_frame' | 'last_frame'; mediaId: string }) =>
      api.updateClip(
        selectedClip!.id,
        slot === 'first_frame'
          ? mediaId
            ? { firstFrameMediaId: mediaId }
            : { clearFirstFrame: true }
          : mediaId
          ? { lastFrameMediaId: mediaId }
          : { clearLastFrame: true }
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['project', projectId] }),
  });

  const genFrameMut = useMutation({
    mutationFn: () =>
      api.generateClipFrame(selectedClip!.id, {
        slot: frameModal!.slot,
        prompt: frameModal!.prompt,
        baseMediaId: frameModal!.baseMediaId || undefined,
        refMediaIds: frameModal!.refMediaIds,
      }),
    onSuccess: () => {
      pushToast('success', '锚点帧生图/改图任务已入队，完成后自动绑定到该片段');
      setFrameModal(null);
      setTaskDrawerOpen(true);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const preflightMut = useMutation({
    mutationFn: async () => {
      await api.updateClip(selectedClip!.id, buildClipPatch());
      return api.clipPreflight(selectedClip!.id, editPrompt);
    },
    onSuccess: (rep) => setPreflight(rep),
    onError: (e: Error) => pushToast('error', e.message),
  });

  const aiPromptMut = useMutation({
    mutationFn: () => api.aiPromptClip(selectedClip!.id),
    onSuccess: () => {
      pushToast('success', 'AI 正在结合连续性圣经与经验库起草提示词…');
      setTaskDrawerOpen(true);
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const genVideoMut = useMutation({
    mutationFn: async (opts?: { isRetake?: boolean }) => {
      await api.updateClip(selectedClip!.id, buildClipPatch());
      return api.generateClipVideo(selectedClip!.id, {
        pass: 'final',
        genMode: editGenMode,
        steps: editSteps,
        useLora: editUseLora,
        runTag: editRunTag || undefined,
        note: opts?.isRetake ? 'Retake 新抽卡' : '',
      });
    },
    onSuccess: (res) => {
      pushToast('success', `已提交 Take a${res.attemptNo} (seed=${res.seed})，出片后将自动跑技术自检与 4×2 抽帧大拼板`);
      setTaskDrawerOpen(true);
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const selectTakeMut = useMutation({
    mutationFn: (takeId: string) => api.selectClipTake(selectedClip!.id, takeId),
    onSuccess: (res) => {
      pushToast('success', `已选定 Take a${res.attemptNo} 为当前采用版（同步更新尾帧与剪辑导出包）`);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const cancelTakeMut = useMutation({
    mutationFn: (takeId: string) => api.cancelClipTake(selectedClip!.id, takeId),
    onSuccess: (res) => {
      pushToast('info', `已撤单（远端动作：${res.remoteAction}）`);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const recheckTakeMut = useMutation({
    mutationFn: (takeId: string) => api.recheckClipTake(selectedClip!.id, takeId),
    onSuccess: () => {
      pushToast('success', '已重新生成 4×2 抽帧大拼板并更新自动自检报告');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const saveLessonMut = useMutation({
    mutationFn: () =>
      api.createLesson({
        category: 'video',
        status: 'observed',
        symptom: lessonModal!.symptom,
        remedy: lessonModal!.remedy,
        evidence: lessonModal!.evidence,
        sourceProjectId: projectId,
      }),
    onSuccess: (res) => {
      pushToast('success', `已写入经验库 ${res.code}`);
      setLessonModal(null);
      qc.invalidateQueries({ queryKey: ['lessons'] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const delClipMut = useMutation({
    mutationFn: (id: string) => api.deleteClip(id),
    onSuccess: () => {
      setSelectedClipId('');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
      pushToast('info', '片段已删除');
    },
  });

  if (projQ.isLoading || !data) {
    return <div className="p-8 text-sm text-zinc-400">正在加载剧本与分镜工作台…</div>;
  }

  const assetsWithImages = data.assets.filter((a) => Boolean(a.imageMediaId));
  const takes: ClipTake[] = selectedClip?.takes || [];

  return (
    <div className="flex-1 grid grid-cols-1 lg:grid-cols-12 lg:h-[calc(100vh-3.5rem)] min-h-[calc(100vh-3.5rem)] divide-y lg:divide-y-0 lg:divide-x divide-zinc-800 lg:overflow-hidden">
      {/* Left: Novel / Source script + Docs Markdown Preview & Edit + AI Breakdown */}
      <section className="lg:col-span-4 flex flex-col bg-zinc-950/60 min-h-0">
        <div className="p-3.5 border-b border-zinc-800 flex flex-wrap items-center justify-between gap-2 shrink-0">
          <div className="min-w-0">
            <h2 className="text-sm font-semibold text-zinc-100 truncate">
              {activeDoc?.docType === 'source' ? '原稿剧本' : activeDoc?.title || '原稿剧本'}
            </h2>
            <p className="text-[11px] text-zinc-400">
              {data.project.title} · {data.project.ratio}
            </p>
          </div>
          <div className="flex items-center gap-1.5">
            <div className="flex rounded-lg bg-zinc-900 border border-zinc-800 p-0.5">
              <button
                type="button"
                onClick={() => setDocViewMode('preview')}
                className={`px-2 py-1 rounded-md text-[11px] flex items-center gap-1 transition ${
                  docViewMode === 'preview' ? 'bg-zinc-700 text-white font-medium' : 'text-zinc-400 hover:text-zinc-200'
                }`}
              >
                <Eye className="w-3 h-3" />
                预览
              </button>
              <button
                type="button"
                onClick={() => setDocViewMode('edit')}
                className={`px-2 py-1 rounded-md text-[11px] flex items-center gap-1 transition ${
                  docViewMode === 'edit' ? 'bg-zinc-700 text-white font-medium' : 'text-zinc-400 hover:text-zinc-200'
                }`}
              >
                <Pencil className="w-3 h-3" />
                编辑
              </button>
            </div>
            {docViewMode === 'edit' && (
              <button
                onClick={() => saveDocMut.mutate()}
                disabled={saveDocMut.isPending}
                className="px-2.5 py-1.5 rounded-lg border border-zinc-700 hover:bg-zinc-800 text-xs text-zinc-200 flex items-center gap-1"
              >
                <Save className="w-3.5 h-3.5" />
                保存
              </button>
            )}
            <button
              onClick={() => breakdownMut.mutate()}
              disabled={!(sourceDoc?.contentText || sourceText).trim() || breakdownMut.isPending}
              className="px-2.5 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-xs text-white font-medium flex items-center gap-1"
            >
              <Sparkles className="w-3.5 h-3.5" />
              AI 拆解
            </button>
          </div>
        </div>
        {sortedDocs.length > 1 && (
          <div className="px-3 py-2 border-b border-zinc-800/80 bg-zinc-900/40 flex items-center gap-1.5 overflow-x-auto shrink-0">
            {sortedDocs.map((doc) => {
              const selected = doc.id === activeDoc?.id;
              const shortLabel =
                doc.docType === 'source'
                  ? '主剧本'
                  : doc.title.length > 12
                  ? doc.title.slice(0, 12) + '…'
                  : doc.title;
              return (
                <button
                  key={doc.id}
                  type="button"
                  title={doc.title}
                  onClick={() => {
                    setActiveDocId(doc.id);
                    setSourceText(doc.contentText);
                  }}
                  className={`px-2 py-1 rounded-md text-[11px] whitespace-nowrap transition border ${
                    selected
                      ? 'bg-indigo-600/20 border-indigo-500/70 text-indigo-200 font-medium'
                      : 'bg-zinc-900/70 border-zinc-800 text-zinc-400 hover:text-zinc-200 hover:border-zinc-700'
                  }`}
                >
                  {shortLabel}
                </button>
              );
            })}
          </div>
        )}
        {docViewMode === 'preview' ? (
          <div className="flex-1 overflow-y-auto p-4 min-h-[300px]">
            {sourceText.trim() ? (
              <MarkdownView content={sourceText} />
            ) : (
              <div className="h-full flex flex-col items-center justify-center text-center py-12 space-y-2">
                <p className="text-xs text-zinc-500">尚无剧本内容</p>
                <button
                  type="button"
                  onClick={() => setDocViewMode('edit')}
                  className="px-3 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-xs text-zinc-200"
                >
                  切换到编辑模式粘贴剧本
                </button>
              </div>
            )}
          </div>
        ) : (
          <textarea
            value={sourceText}
            onChange={(e) => setSourceText(e.target.value)}
            placeholder="粘贴小说原文或分场剧本（支持 Markdown），点击「保存」或「AI 拆解」…"
            className="flex-1 w-full bg-transparent p-4 text-xs font-mono text-zinc-200 leading-relaxed resize-none focus:outline-none min-h-[300px] overflow-y-auto"
          />
        )}
      </section>

      {/* Middle: Storyboard clip list */}
      <section className="lg:col-span-3 flex flex-col bg-zinc-900/30 min-h-0">
        <div className="p-4 border-b border-zinc-800 flex items-center justify-between">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">分镜片段 ({clips.length})</h2>
            <p className="text-[11px] text-zinc-400">
              总计 {clips.reduce((s, c) => s + c.durationSec, 0)} 秒 · {clips.filter((c) => c.finalStatus === 'approved').length} 段已定稿
            </p>
          </div>
          <button
            onClick={() => addClipMut.mutate()}
            className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-xs text-zinc-100 flex items-center gap-1"
          >
            <Plus className="w-3.5 h-3.5" />
            加片段
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-3 space-y-2">
          {clips.length === 0 ? (
            <div className="text-center py-12 text-xs text-zinc-500">
              尚无分镜片段。可在左侧粘贴原文后点击「AI 拆解」，或手动「加片段」。
            </div>
          ) : (
            clips.map((c) => {
              const active = c.id === selectedClip?.id;
              const takeCount = c.takes?.length || 0;
              return (
                <button
                  key={c.id}
                  onClick={() => setSelectedClipId(c.id)}
                  className={`w-full text-left rounded-xl border p-3 transition space-y-1.5 ${
                    active ? 'border-indigo-500 bg-indigo-500/10' : 'border-zinc-800 bg-zinc-900/60 hover:border-zinc-700'
                  }`}
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="text-xs font-mono font-semibold text-zinc-100 flex items-center gap-1.5">
                      {c.parentClipId && <GitBranch className="w-3 h-3 text-sky-400" />}
                      {c.code}
                    </span>
                    <div className="flex items-center gap-1">
                      <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-zinc-800 text-sky-300 uppercase">
                        {c.genMode || 'r2v'}
                      </span>
                      <span className="text-[10px] font-mono text-zinc-400">{c.durationSec}s</span>
                      {takeCount > 0 && (
                        <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-indigo-500/20 text-indigo-300">
                          {takeCount}卡
                        </span>
                      )}
                    </div>
                  </div>
                  <p className="text-[11px] text-zinc-400 line-clamp-2">
                    {stripMarkdownPreview(c.sourceStory || c.promptText || '等待编写提示词')}
                  </p>
                  <div className="flex flex-wrap gap-1">
                    {c.assets.map((a) => (
                      <span key={a.assetId} className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-zinc-800 text-zinc-300">
                        {a.code}
                      </span>
                    ))}
                  </div>
                </button>
              );
            })
          )}
        </div>
      </section>

      {/* Right: Continuity Bible + Clip Editor + Takes Gallery */}
      <section className="lg:col-span-5 flex flex-col overflow-y-auto p-5 space-y-4 min-h-0">
        {/* Project Continuity & Visual Bible (Collapsible) */}
        <div className="rounded-xl border border-zinc-800 bg-zinc-900/60 overflow-hidden text-xs">
          <button
            onClick={() => setBibleOpen(!bibleOpen)}
            className="w-full px-4 py-2.5 flex items-center justify-between hover:bg-zinc-800/50 transition"
          >
            <div className="flex items-center gap-2 font-medium text-zinc-200">
              <BookMarked className="w-4 h-4 text-amber-400" />
              全片视觉与连续性圣经（运动方向 / 地形 / 道具状态 / 合规红线）
              {(contBible || visualBible || compRules) && (
                <span className="text-[10px] px-1.5 py-0.5 rounded bg-emerald-500/20 text-emerald-300">已配置 · 自动注入 AI</span>
              )}
            </div>
            {bibleOpen ? <ChevronUp className="w-4 h-4 text-zinc-400" /> : <ChevronDown className="w-4 h-4 text-zinc-400" />}
          </button>
          {bibleOpen && (
            <div className="p-4 pt-2 border-t border-zinc-800 space-y-3">
              <label className="block space-y-1">
                <span className="text-zinc-400">全片视觉基调（光线 / 色调 / 镜头焦段）</span>
                <textarea
                  rows={2}
                  value={visualBible}
                  onChange={(e) => setVisualBible(e.target.value)}
                  placeholder="例：阴天正午漫射自然光，低对比低饱和写实电影质感，长焦纪实镜头，生成阶段不写胶片颗粒…"
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2 text-zinc-100"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-zinc-400">连续性圣经（方向、同一地形、服装/道具随集内进度变化）</span>
                <textarea
                  rows={3}
                  value={contBible}
                  onChange={(e) => setContBible(e.target.value)}
                  placeholder="例：威胁一律从画面右侧向左侧推进；Clip02-07 戴贝雷帽，Clip07 镜2 吹落，Clip08-09 无帽；Clip04 丢下镰刀…"
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2 text-zinc-100"
                />
              </label>
              <label className="block space-y-1">
                <span className="text-zinc-400">合规红线</span>
                <input
                  value={compRules}
                  onChange={(e) => setCompRules(e.target.value)}
                  placeholder="例：全片载具/军服素净涂装，无任何徽记编号文字；出现即废弃重出"
                  className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-1.5 text-zinc-100"
                />
              </label>
              <div className="flex justify-end">
                <button
                  onClick={() => saveBibleMut.mutate()}
                  disabled={saveBibleMut.isPending}
                  className="px-3.5 py-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 text-white font-medium flex items-center gap-1"
                >
                  <Save className="w-3.5 h-3.5" />
                  保存圣经
                </button>
              </div>
            </div>
          )}
        </div>

        {!selectedClip ? (
          <div className="flex-1 flex items-center justify-center text-sm text-zinc-500">选择或创建一个片段以编辑分镜与抽卡</div>
        ) : (
          <>
            <div className="flex flex-wrap items-center justify-between gap-3 pb-3 border-b border-zinc-800">
              <div>
                <div className="flex items-center gap-2">
                  <Film className="w-4 h-4 text-indigo-400" />
                  <h2 className="text-base font-bold font-mono text-zinc-100">{selectedClip.code}</h2>
                  <span className="text-xs px-2 py-0.5 rounded-md bg-zinc-800 text-zinc-300">{selectedClip.finalStatus}</span>
                </div>
                <p className="text-xs text-zinc-400 mt-0.5">
                  支持 R2V 全参考 / I2V 严格首帧 / FLF 首尾帧自由切换与多轮 Take 抽卡对比
                </p>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <button
                  onClick={() => subshotMut.mutate()}
                  disabled={subshotMut.isPending}
                  className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-xs text-sky-300 flex items-center gap-1"
                  title="拆出子镜头（如 Clip00004W 单独走 FLF 首尾帧）"
                >
                  <GitBranch className="w-3.5 h-3.5" />
                  拆子镜头
                </button>
                <button
                  onClick={() => aiPromptMut.mutate()}
                  disabled={aiPromptMut.isPending}
                  className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-xs text-violet-300 flex items-center gap-1"
                >
                  <Wand2 className="w-3.5 h-3.5" />
                  AI写词
                </button>
                <button
                  onClick={() => preflightMut.mutate()}
                  disabled={preflightMut.isPending}
                  className="px-2.5 py-1.5 rounded-lg bg-sky-600/20 hover:bg-sky-600/30 border border-sky-500/40 text-xs text-sky-200 flex items-center gap-1"
                >
                  <ShieldCheck className="w-3.5 h-3.5" />
                  预检
                </button>
                <button
                  onClick={() => saveClipMut.mutate()}
                  disabled={saveClipMut.isPending}
                  className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-xs text-zinc-100 flex items-center gap-1"
                >
                  <Save className="w-3.5 h-3.5" />
                  保存
                </button>
                <button
                  onClick={() => genVideoMut.mutate({})}
                  disabled={genVideoMut.isPending}
                  className="px-3.5 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs text-white font-medium flex items-center gap-1"
                >
                  <Play className="w-3.5 h-3.5" />
                  提交新抽卡
                </button>
                <button
                  onClick={() => delClipMut.mutate(selectedClip.id)}
                  className="p-1.5 rounded-lg text-zinc-500 hover:text-red-400 hover:bg-zinc-800"
                  title="删除片段"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>

            {/* Mode, duration, steps, LoRA & run tag */}
            <div className="grid grid-cols-2 sm:grid-cols-6 gap-2.5 text-xs">
              <div className="col-span-2 sm:col-span-3 space-y-1">
                <span className="text-zinc-400">生成模式</span>
                <div className="grid grid-cols-3 gap-1 rounded-lg bg-zinc-950 border border-zinc-800 p-1">
                  {(['r2v', 'i2v', 'flf'] as const).map((m) => (
                    <button
                      key={m}
                      type="button"
                      onClick={() => setEditGenMode(m)}
                      className={`py-1 rounded-md text-[11px] font-medium transition ${
                        editGenMode === m ? 'bg-indigo-600 text-white' : 'text-zinc-400 hover:text-zinc-200'
                      }`}
                    >
                      {MODE_LABELS[m]}
                    </button>
                  ))}
                </div>
              </div>
              <label className="space-y-1">
                <span className="text-zinc-400">时长 (秒)</span>
                <input
                  type="number"
                  min={4}
                  max={15}
                  value={editDuration}
                  onChange={(e) => setEditDuration(Number(e.target.value))}
                  className="w-full rounded-lg bg-zinc-900 border border-zinc-700 px-2.5 py-1.5 text-zinc-100 font-mono"
                />
              </label>
              <label className="space-y-1">
                <span className="text-zinc-400">采样步数</span>
                <select
                  value={editSteps}
                  onChange={(e) => setEditSteps(Number(e.target.value))}
                  className="w-full rounded-lg bg-zinc-900 border border-zinc-700 px-2 py-1.5 text-zinc-100 font-mono"
                >
                  <option value={4}>4步 Turbo</option>
                  <option value={6}>6步 LoRA</option>
                  <option value={8}>8步 LoRA</option>
                  <option value={20}>20步 标准</option>
                </select>
              </label>
              <label className="space-y-1">
                <span className="text-zinc-400">批次标签</span>
                <input
                  value={editRunTag}
                  onChange={(e) => setEditRunTag(e.target.value)}
                  placeholder="r1 / r2"
                  className="w-full rounded-lg bg-zinc-900 border border-zinc-700 px-2.5 py-1.5 text-zinc-100 font-mono"
                />
              </label>
            </div>

            {/* First/Last Frame Anchors (visible in i2v / flf mode) */}
            {(editGenMode === 'i2v' || editGenMode === 'flf') && (
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 rounded-xl border border-sky-800/40 bg-sky-950/15 p-3.5 text-xs">
                {(['first_frame', ...(editGenMode === 'flf' ? ['last_frame'] : [])] as Array<'first_frame' | 'last_frame'>).map((slot) => {
                  const url = slot === 'first_frame' ? selectedClip.firstFrameUrl : selectedClip.lastFrameUrl;
                  const mid = slot === 'first_frame' ? selectedClip.firstFrameMediaId : selectedClip.lastFrameMediaId;
                  const title = slot === 'first_frame' ? '严格首帧 (first_frame)' : '严格尾帧 (last_frame · FL2VA)';
                  return (
                    <div key={slot} className="rounded-lg border border-zinc-800 bg-zinc-950/80 p-3 space-y-2">
                      <div className="flex items-center justify-between">
                        <span className="font-medium text-sky-300 flex items-center gap-1">
                          <ImageIcon className="w-3.5 h-3.5" />
                          {title}
                        </span>
                        <div className="flex gap-1">
                          <button
                            type="button"
                            onClick={() =>
                              setFrameModal({
                                slot,
                                prompt: slot === 'last_frame' ? '以首帧为底图，保持静止人物位置和构图完全不变，仅变化需要运动的物体…' : editStory,
                                baseMediaId: slot === 'last_frame' ? selectedClip.firstFrameMediaId || '' : '',
                                refMediaIds: [],
                              })
                            }
                            className="px-2 py-0.5 rounded bg-indigo-600/30 hover:bg-indigo-600/50 text-indigo-200 text-[11px]"
                          >
                            AI 生成/改图
                          </button>
                          <label className="px-2 py-0.5 rounded bg-zinc-800 hover:bg-zinc-700 text-zinc-200 text-[11px] cursor-pointer flex items-center gap-1">
                            <Upload className="w-3 h-3" />
                            上传
                            <input
                              type="file"
                              accept="image/*"
                              className="hidden"
                              onChange={(e) => {
                                const f = e.target.files?.[0];
                                if (f) uploadFrameMut.mutate({ slot, file: f });
                              }}
                            />
                          </label>
                        </div>
                      </div>
                      {url ? (
                        <img src={url} alt={title} className="w-full h-32 object-contain rounded bg-black" />
                      ) : (
                        <div className="h-24 rounded border border-dashed border-zinc-800 flex items-center justify-center text-zinc-500">
                          未绑定{slot === 'first_frame' ? '首帧' : '尾帧'}
                        </div>
                      )}
                      <select
                        value={mid || ''}
                        onChange={(e) => bindFrameAssetMut.mutate({ slot, mediaId: e.target.value })}
                        className="w-full rounded bg-zinc-900 border border-zinc-700 px-2 py-1 text-[11px] text-zinc-200"
                      >
                        <option value="">从已有资产选图…</option>
                        {assetsWithImages.map((a) => (
                          <option key={a.id} value={a.imageMediaId || ''}>
                            {a.code} · {a.name}
                          </option>
                        ))}
                      </select>
                    </div>
                  );
                })}
              </div>
            )}

            {/* Story (rendered Markdown preview / multi-line editor) + ContinueFrom */}
            <div className="space-y-3 text-xs">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-zinc-300 font-medium">剧情桥段摘要 / 分镜说明</span>
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-[11px] text-zinc-500">{editStory.length} 字</span>
                    <div className="flex rounded-md bg-zinc-900 border border-zinc-800 p-0.5">
                      <button
                        type="button"
                        onClick={() => setStoryViewMode('preview')}
                        className={`px-2 py-0.5 rounded text-[11px] flex items-center gap-1 transition ${
                          storyViewMode === 'preview' ? 'bg-zinc-700 text-white font-medium' : 'text-zinc-400 hover:text-zinc-200'
                        }`}
                      >
                        <Eye className="w-3 h-3" />
                        预览
                      </button>
                      <button
                        type="button"
                        onClick={() => setStoryViewMode('edit')}
                        className={`px-2 py-0.5 rounded text-[11px] flex items-center gap-1 transition ${
                          storyViewMode === 'edit' ? 'bg-zinc-700 text-white font-medium' : 'text-zinc-400 hover:text-zinc-200'
                        }`}
                      >
                        <Pencil className="w-3 h-3" />
                        编辑
                      </button>
                    </div>
                  </div>
                </div>
                {storyViewMode === 'preview' ? (
                  <div className="w-full max-h-[260px] overflow-y-auto rounded-xl bg-zinc-950/90 border border-zinc-800 p-3.5">
                    <MarkdownView content={editStory} compact />
                  </div>
                ) : (
                  <textarea
                    rows={7}
                    value={editStory}
                    onChange={(e) => setEditStory(e.target.value)}
                    placeholder="填写本段剧情桥段、镜头切点、成片时间、生成模式与参考素材说明…"
                    className="w-full min-h-[140px] resize-y rounded-xl bg-zinc-950 border border-zinc-800 p-3 text-xs font-mono text-zinc-100 leading-relaxed focus:outline-none focus:border-indigo-500"
                  />
                )}
              </div>
              <label className="block sm:max-w-sm space-y-1">
                <span className="text-zinc-400">承接上游尾帧（continue_from）</span>
                <select
                  value={editContinueFrom}
                  onChange={(e) => setEditContinueFrom(e.target.value)}
                  className="w-full rounded-lg bg-zinc-900 border border-zinc-700 px-3 py-1.5 text-zinc-100"
                >
                  <option value="">独立镜头</option>
                  {clips
                    .filter((c) => c.id !== selectedClip.id)
                    .map((c) => (
                      <option key={c.id} value={c.id}>
                        {c.code} {c.finalEndingFrameUrl ? '（已有真实尾帧）' : '（待出片）'}
                      </option>
                    ))}
                </select>
              </label>
            </div>

            {editGenMode === 'r2v' && (
              <div className="space-y-1.5">
                <div className="text-xs text-zinc-400">绑定参考资产（正文用 [编号] 引用，提交时自动按顺序编译为 &lt;Picture N&gt;）</div>
                <div className="flex flex-wrap gap-1.5">
                  {data.assets.map((a) => {
                    const checked = selectedAssetIds.includes(a.id);
                    return (
                      <button
                        key={a.id}
                        type="button"
                        onClick={() =>
                          setSelectedAssetIds((prev) => (prev.includes(a.id) ? prev.filter((x) => x !== a.id) : [...prev, a.id]))
                        }
                        className={`px-2.5 py-1 rounded-lg text-xs border transition flex items-center gap-1.5 ${
                          checked
                            ? 'bg-indigo-600/20 border-indigo-500 text-indigo-200'
                            : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:border-zinc-700'
                        }`}
                      >
                        <span className="font-mono">{a.code}</span>
                        <span>{a.name}</span>
                      </button>
                    );
                  })}
                </div>
              </div>
            )}

            {/* Prompt Editor */}
            <div className="space-y-1.5">
              <div className="flex justify-between items-center text-xs">
                <span className="text-zinc-300 font-medium">视频生成提示词</span>
                <div className="flex items-center gap-3">
                  <label className="flex items-center gap-1 text-zinc-400">
                    <input type="checkbox" checked={editUseLora} onChange={(e) => setEditUseLora(e.target.checked)} className="accent-indigo-500" />
                    启用加速 LoRA
                  </label>
                  <span className="font-mono text-zinc-500">{editPrompt.length} / 7000</span>
                </div>
              </div>
              <textarea
                rows={9}
                value={editPrompt}
                onChange={(e) => setEditPrompt(e.target.value)}
                placeholder="subject_definitions:&#10;<Subject 1> ... [C00001-A]&#10;&#10;detailed_description:&#10;0-6秒，...&#10;&#10;overall_soundscape:&#10;..."
                className="w-full rounded-xl bg-zinc-950 border border-zinc-800 p-3.5 text-xs font-mono text-zinc-100 leading-relaxed focus:outline-none focus:border-indigo-500"
              />
            </div>

            {/* Live Preflight Results */}
            {preflight && (
              <div
                className={`rounded-xl border p-4 space-y-2 text-xs ${
                  preflight.passed ? 'bg-emerald-950/30 border-emerald-700/50' : 'bg-red-950/30 border-red-700/50'
                }`}
              >
                <div className="flex items-center justify-between">
                  <div className="flex items-center gap-2 font-semibold">
                    {preflight.passed ? <CheckCircle2 className="w-4 h-4 text-emerald-400" /> : <AlertTriangle className="w-4 h-4 text-red-400" />}
                    <span>{preflight.passed ? '预检通过，可提交抽卡' : `预检拦截：${preflight.errors.length} 项错误`}</span>
                  </div>
                  <span className="font-mono text-zinc-300">模式：{preflight.mode} · 预估 {preflight.estimatePoints} 积分</span>
                </div>
                {preflight.errors.map((e, i) => (
                  <div key={i} className="text-red-300 flex gap-2">
                    <span className="font-mono text-red-400">[{e.group}]</span>
                    <span>{e.message}</span>
                  </div>
                ))}
                {preflight.warnings.map((w, i) => (
                  <div key={i} className="text-amber-300 flex gap-2">
                    <span className="font-mono text-amber-400">[{w.group}]</span>
                    <span>{w.message}</span>
                  </div>
                ))}
              </div>
            )}

            {/* Multi-Take Attempts Gallery (a1, a2, a3...) */}
            <div className="space-y-3 pt-2 border-t border-zinc-800">
              <div className="flex items-center justify-between">
                <div>
                  <h3 className="text-sm font-semibold text-zinc-100">抽卡候选画廊 / Takes ({takes.length})</h3>
                  <p className="text-[11px] text-zinc-400">每次生成保留完整 Attempt（含 4×2 抽帧大拼板与黑/冻帧/首帧 SSIM 自动自检），互不覆盖</p>
                </div>
                <button
                  onClick={() => genVideoMut.mutate({ isRetake: true })}
                  disabled={genVideoMut.isPending}
                  className="px-3 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-xs text-indigo-300 font-medium flex items-center gap-1"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  一键 Retake
                </button>
              </div>

              {takes.length === 0 ? (
                <div className="rounded-xl border border-dashed border-zinc-800 p-6 text-center text-xs text-zinc-500">
                  暂无抽卡记录。点击上方「提交新抽卡」生成第一版 Take (a1)。
                </div>
              ) : (
                <div className="space-y-3">
                  {takes.map((tk) => {
                    const isActive = tk.status === 'queued' || tk.status === 'running';
                    const isSelected = tk.status === 'selected' || tk.id === selectedClip.selectedTakeId;
                    const issues = tk.check?.autoIssues || [];
                    return (
                      <div
                        key={tk.id}
                        className={`rounded-xl border p-3.5 space-y-3 text-xs ${
                          isSelected
                            ? 'border-emerald-500/60 bg-emerald-950/15'
                            : tk.status === 'cancelled' || tk.status === 'rejected'
                            ? 'border-zinc-800/60 bg-zinc-950/50 opacity-70'
                            : 'border-zinc-800 bg-zinc-900/70'
                        }`}
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="font-mono font-bold text-zinc-100">a{tk.attemptNo}</span>
                            {tk.runTag && <span className="px-1.5 py-0.5 rounded bg-zinc-800 text-zinc-400 font-mono text-[10px]">{tk.runTag}</span>}
                            <span className="px-1.5 py-0.5 rounded bg-sky-500/15 text-sky-300 font-mono text-[10px] uppercase">{tk.genMode}</span>
                            <span className="text-[10px] font-mono text-zinc-400">seed:{tk.seed} · {tk.steps}步</span>
                            {tk.genSeconds != null && <span className="text-[10px] font-mono text-zinc-500">{tk.genSeconds.toFixed(1)}s</span>}
                            <span
                              className={`px-2 py-0.5 rounded text-[10px] font-medium ${
                                isSelected
                                  ? 'bg-emerald-500/20 text-emerald-300'
                                  : tk.status === 'error'
                                  ? 'bg-red-500/20 text-red-300'
                                  : isActive
                                  ? 'bg-indigo-500/20 text-indigo-300'
                                  : 'bg-zinc-800 text-zinc-300'
                              }`}
                            >
                              {isSelected ? '✓ 当前采用' : tk.status}
                            </span>
                            {tk.autoPass === true && (
                              <span className="px-2 py-0.5 rounded bg-emerald-500/15 text-emerald-300 text-[10px]">自检通过</span>
                            )}
                            {tk.autoPass === false && (
                              <span className="px-2 py-0.5 rounded bg-amber-500/20 text-amber-300 text-[10px]">自检提醒 ({issues.length})</span>
                            )}
                          </div>

                          <div className="flex flex-wrap gap-1.5">
                            {isActive && (
                              <button
                                onClick={() => cancelTakeMut.mutate(tk.id)}
                                className="px-2 py-1 rounded-lg bg-red-600/20 hover:bg-red-600/30 border border-red-500/40 text-red-300 flex items-center gap-1"
                                title="从 ComfyUI 队列删除或中断当前任务，避免浪费 GPU"
                              >
                                <Square className="w-3 h-3" />
                                撤单
                              </button>
                            )}
                            {tk.videoUrl && !isSelected && (
                              <button
                                onClick={() => selectTakeMut.mutate(tk.id)}
                                className="px-2.5 py-1 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white font-medium"
                              >
                                选定采用
                              </button>
                            )}
                            {tk.videoUrl && (
                              <>
                                <button
                                  onClick={() => recheckTakeMut.mutate(tk.id)}
                                  className="px-2 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-300 flex items-center gap-1"
                                  title="重跑黑/冻帧/SSIM 自检并生成 4×2 抽帧大拼板"
                                >
                                  <RefreshCw className="w-3 h-3" />
                                  自检
                                </button>
                                <button
                                  onClick={() =>
                                    setLessonModal({
                                      symptom: '',
                                      remedy: '',
                                      evidence: `${data.project.title} ${selectedClip.code} a${tk.attemptNo} (${tk.genMode}, seed=${tk.seed})`,
                                    })
                                  }
                                  className="px-2 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-amber-300 flex items-center gap-1"
                                >
                                  <BookOpen className="w-3 h-3" />
                                  记坑
                                </button>
                              </>
                            )}
                          </div>
                        </div>

                        {tk.errorMessage && <div className="text-red-300 font-mono text-[11px]">{tk.errorMessage}</div>}

                        {/* Auto QA summary */}
                        {tk.check && (tk.check.probe || issues.length > 0) && (
                          <div className="flex flex-wrap gap-3 font-mono text-[11px] text-zinc-400">
                            {tk.check.probe && (
                              <span>
                                {tk.check.probe.width}×{tk.check.probe.height} · {tk.check.probe.duration}s
                              </span>
                            )}
                            {tk.check.loudnessLufs != null && <span>{tk.check.loudnessLufs.toFixed(1)} LUFS</span>}
                            {tk.check.firstFrameSsim != null && <span>首帧 SSIM: {tk.check.firstFrameSsim.toFixed(3)}</span>}
                            {issues.map((iss, idx) => (
                              <span key={idx} className="text-amber-300">⚠ {iss}</span>
                            ))}
                          </div>
                        )}

                        {/* 4x2 Review Sheet + Video side by side */}
                        {(tk.sheetUrl || tk.videoUrl) && (
                          <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
                            {tk.sheetUrl && (
                              <div className="relative group rounded-lg overflow-hidden border border-zinc-800 bg-black">
                                <img
                                  src={tk.sheetUrl}
                                  alt="4x2 抽帧大拼板"
                                  onClick={() => setZoomImg(tk.sheetUrl!)}
                                  className="w-full h-44 object-contain cursor-zoom-in"
                                />
                                <button
                                  onClick={() => setZoomImg(tk.sheetUrl!)}
                                  className="absolute bottom-2 right-2 px-2 py-1 rounded bg-black/80 text-[10px] text-zinc-200 flex items-center gap-1"
                                >
                                  <Maximize2 className="w-3 h-3" />
                                  放大 4×2 拼板
                                </button>
                              </div>
                            )}
                            {tk.videoUrl && <video src={tk.videoUrl} controls className="w-full h-44 rounded-lg bg-black" />}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          </>
        )}
      </section>

      {/* Lightbox for 4x2 review sheet */}
      {zoomImg && (
        <div onClick={() => setZoomImg(null)} className="fixed inset-0 z-50 bg-black/90 flex items-center justify-center p-6 cursor-zoom-out">
          <img src={zoomImg} alt="4x2 抽帧大拼板" className="max-w-full max-h-full rounded-xl shadow-2xl" />
        </div>
      )}

      {/* Frame Generator Modal */}
      {frameModal && (
        <div className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4">
          <div className="w-full max-w-lg rounded-2xl border border-zinc-800 bg-zinc-900 p-5 space-y-3 text-xs">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-zinc-100">
                AI 生成/改图：{frameModal.slot === 'first_frame' ? '严格首帧 (first_frame)' : '严格尾帧 (last_frame)'}
              </h3>
              <button onClick={() => setFrameModal(null)} className="p-1 text-zinc-400 hover:text-zinc-200">
                <X className="w-4 h-4" />
              </button>
            </div>
            <label className="block space-y-1">
              <span className="text-zinc-400">底图（制作 FL2VA 尾帧时建议以首帧为底图，只动该动的物体）</span>
              <select
                value={frameModal.baseMediaId}
                onChange={(e) => setFrameModal({ ...frameModal, baseMediaId: e.target.value })}
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
              >
                <option value="">纯文生图（无底图）</option>
                {selectedClip?.firstFrameMediaId && (
                  <option value={selectedClip.firstFrameMediaId}>本片段当前首帧</option>
                )}
                {assetsWithImages.map((a) => (
                  <option key={a.id} value={a.imageMediaId || ''}>
                    {a.code} · {a.name}
                  </option>
                ))}
              </select>
            </label>
            <label className="block space-y-1">
              <span className="text-zinc-400">提示词 *</span>
              <textarea
                rows={4}
                value={frameModal.prompt}
                onChange={(e) => setFrameModal({ ...frameModal, prompt: e.target.value })}
                className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2.5 text-zinc-100"
              />
            </label>
            <div className="flex justify-end gap-2 pt-2">
              <button onClick={() => setFrameModal(null)} className="px-3.5 py-1.5 rounded-lg border border-zinc-700 text-zinc-300">
                取消
              </button>
              <button
                onClick={() => genFrameMut.mutate()}
                disabled={!frameModal.prompt.trim() || genFrameMut.isPending}
                className="px-4 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium"
              >
                提交生成
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Quick Log Lesson Modal */}
      {lessonModal && (
        <div className="fixed inset-0 z-50 bg-black/75 flex items-center justify-center p-4">
          <div className="w-full max-w-lg rounded-2xl border border-zinc-800 bg-zinc-900 p-5 space-y-3 text-xs">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-zinc-100">从本次抽卡沉淀实战经验</h3>
              <button onClick={() => setLessonModal(null)} className="p-1 text-zinc-400 hover:text-zinc-200">
                <X className="w-4 h-4" />
              </button>
            </div>
            <input
              value={lessonModal.evidence}
              onChange={(e) => setLessonModal({ ...lessonModal, evidence: e.target.value })}
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-1.5 text-zinc-400 font-mono"
            />
            <input
              value={lessonModal.symptom}
              onChange={(e) => setLessonModal({ ...lessonModal, symptom: e.target.value })}
              placeholder="问题现象 *（例：近景飞机机腹被补画标志）"
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-2 text-zinc-100"
            />
            <textarea
              rows={3}
              value={lessonModal.remedy}
              onChange={(e) => setLessonModal({ ...lessonModal, remedy: e.target.value })}
              placeholder="规避做法 *（例：保持远景剪影，不做近景特写）"
              className="w-full rounded-lg bg-zinc-950 border border-zinc-700 p-2.5 text-zinc-100"
            />
            <div className="flex justify-end gap-2">
              <button onClick={() => setLessonModal(null)} className="px-3.5 py-1.5 rounded-lg border border-zinc-700 text-zinc-300">
                取消
              </button>
              <button
                onClick={() => saveLessonMut.mutate()}
                disabled={!lessonModal.symptom.trim() || !lessonModal.remedy.trim() || saveLessonMut.isPending}
                className="px-4 py-1.5 rounded-lg bg-amber-600 hover:bg-amber-500 text-white font-medium"
              >
                写入全局经验库
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
