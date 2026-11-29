import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Background,
  Controls,
  Edge,
  Handle,
  MarkerType,
  MiniMap,
  Node,
  NodeProps,
  Position,
  ReactFlow,
  ReactFlowInstance,
  useEdgesState,
  useNodesState,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import {
  ArrowLeft,
  ArrowRight,
  Check,
  Clapperboard,
  Crosshair,
  Download,
  ExternalLink,
  Film,
  History,
  ImagePlus,
  LayoutGrid,
  Maximize2,
  Play,
  Save,
  ShieldCheck,
  User,
  X,
} from 'lucide-react';
import { api, AssetItem, ClipItem, PreflightReport } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

// ----- Layout Constants for Serpentine Multi-Zone Storyboard Canvas -----
const ZONE_W = 860;
const ZONE_H = 472;
const CLIP_W = ZONE_W - 48; // 812px wide bottom bar inside each clip sub-canvas
const CLIP_H = 152;
const CLIP_Y = 296;
const INPUT_TOP_Y = 58;
const INPUT_H = 182;
const COL_GAP = 140;
const ROW_GAP = 112;
const STEP_X = ZONE_W + COL_GAP;
const STEP_Y = ZONE_H + ROW_GAP;
const LAYOUT_SCOPE = 'storyboard-zones-v2';

type ZoneNodeData = {
  kind: 'clipZone';
  index: number;
  clipId: string;
  code: string;
  durationSec: number;
  genMode: string;
  status: string;
  rowDir: 'ltr' | 'rtl';
  inputCount: number;
  takeCount: number;
  inSide?: 'left' | 'right' | 'top';
  outSide?: 'left' | 'right' | 'bottom';
  focused?: boolean;
  dimmed?: boolean;
};

type InputNodeData = {
  kind: 'input';
  role: 'first_frame' | 'asset' | 'last_frame';
  roleLabel: string;
  title: string;
  code: string;
  imageUrl?: string;
  status: string;
  clipId: string;
  assetId?: string;
  widthPx: number;
  related?: boolean;
  dimmed?: boolean;
};

type ClipCardNodeData = {
  kind: 'clipCard';
  index: number;
  clipId: string;
  code: string;
  durationSec: number;
  genMode: string;
  status: string;
  story: string;
  continuity: string;
  previewUrl?: string;
  sheetUrl?: string;
  takeCount: number;
  autoPass?: boolean | null;
  related?: boolean;
  dimmed?: boolean;
};

type MasterNodeData = {
  kind: 'master';
  projectId: string;
  title: string;
  episodeCode: string;
  episodeTitle: string;
  ratio: string;
  resolution: string;
  approvedCount: number;
  totalClips: number;
  totalSec: number;
  inSide?: 'left' | 'right' | 'top';
  latestVideoUrl?: string;
  related?: boolean;
  dimmed?: boolean;
};

type CanvasNodeData = ZoneNodeData | InputNodeData | ClipCardNodeData | MasterNodeData;

function statusBadgeCls(status: string): string {
  if (status === 'approved') return 'bg-emerald-500/20 text-emerald-300 border-emerald-500/40';
  if (status === 'generated') return 'bg-amber-500/20 text-amber-300 border-amber-500/40';
  return 'bg-zinc-800 text-zinc-400 border-zinc-700';
}

function modeBadgeCls(mode: string): string {
  if (mode === 'flf') return 'bg-fuchsia-500/20 text-fuchsia-300 border-fuchsia-500/40';
  if (mode === 'i2v') return 'bg-sky-500/20 text-sky-300 border-sky-500/40';
  return 'bg-indigo-500/20 text-indigo-300 border-indigo-500/40';
}

const ZONE_PORT_CLS = '!w-2 !h-2 !bg-indigo-400/75 !border !border-zinc-950';

// ----- 1. Sub-Canvas Zone Container (1 per Clip) -----
function ClipZoneNode({ data }: NodeProps<Node<ZoneNodeData>>) {
  const shortCode = data.code.split('/').pop() || data.code;
  return (
    <div
      className={`w-full h-full rounded-2xl border transition-all duration-200 flex flex-col relative ${
        data.focused
          ? 'border-indigo-400/80 bg-indigo-950/20 shadow-2xl shadow-indigo-500/15'
          : 'border-zinc-800/90 bg-zinc-900/35 hover:border-zinc-700'
      } ${data.dimmed ? 'opacity-35' : 'opacity-100'}`}
    >
      {/* Subtle minimal ports centered on the exact border sides needed for clean inter-zone edges */}
      {data.inSide === 'left' && <Handle type="target" position={Position.Left} id="in-left" className={ZONE_PORT_CLS} />}
      {data.inSide === 'right' && <Handle type="target" position={Position.Right} id="in-right" className={ZONE_PORT_CLS} />}
      {data.inSide === 'top' && <Handle type="target" position={Position.Top} id="in-top" className={ZONE_PORT_CLS} />}
      {data.outSide === 'right' && <Handle type="source" position={Position.Right} id="out-right" className={ZONE_PORT_CLS} />}
      {data.outSide === 'left' && <Handle type="source" position={Position.Left} id="out-left" className={ZONE_PORT_CLS} />}
      {data.outSide === 'bottom' && <Handle type="source" position={Position.Bottom} id="out-bottom" className={ZONE_PORT_CLS} />}

      <div className="px-4 py-2.5 rounded-t-2xl border-b border-zinc-800/80 bg-zinc-950/75 flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className="px-2 py-0.5 rounded-md bg-indigo-600/20 border border-indigo-500/35 text-indigo-300 text-[11px] font-mono font-bold">
            #{String(data.index + 1).padStart(2, '0')}
          </span>
          <span className="text-xs font-bold text-zinc-100 font-mono truncate">{shortCode}</span>
          <span className={`text-[10px] font-mono px-1.5 py-0.5 rounded border ${modeBadgeCls(data.genMode)}`}>
            {data.genMode.toUpperCase()}
          </span>
          <span className="text-[10px] font-mono text-zinc-400">{data.durationSec}s</span>
          <span className="text-[10px] text-zinc-500">
            · {data.inputCount} 素材 · {data.takeCount} 卡
          </span>
        </div>

        <div className="flex items-center gap-2 shrink-0">
          <span className="text-[10px] text-zinc-500 flex items-center gap-0.5 font-mono" title="本行时间线方向">
            {data.rowDir === 'ltr' ? (
              <ArrowRight className="w-3.5 h-3.5 text-zinc-500" />
            ) : (
              <ArrowLeft className="w-3.5 h-3.5 text-zinc-500" />
            )}
          </span>
          <span className={`text-[10px] px-1.5 py-0.5 rounded border ${statusBadgeCls(data.status)}`}>
            {data.status}
          </span>
        </div>
      </div>

      {data.inputCount === 0 && (
        <div className="px-6 pt-16 text-center text-[11px] text-zinc-500 pointer-events-none">
          该片段暂未绑定参考素材或首尾帧（点击下方片段卡片可在右侧编辑）
        </div>
      )}
    </div>
  );
}

// ----- 2. Input Card inside a Clip Zone (First Frame / Reference Asset / Last Frame) -----
function InputCardNode({ data, selected }: NodeProps<Node<InputNodeData>>) {
  const roleBadge =
    data.role === 'first_frame'
      ? 'bg-sky-500/20 text-sky-200 border-sky-400/40'
      : data.role === 'last_frame'
      ? 'bg-fuchsia-500/20 text-fuchsia-200 border-fuchsia-400/40'
      : 'bg-zinc-800/90 text-zinc-200 border-zinc-700';

  const borderCls = selected
    ? 'border-indigo-400 ring-2 ring-indigo-500/40'
    : data.related
    ? 'border-sky-400/75 ring-1 ring-sky-400/25'
    : data.role === 'first_frame'
    ? 'border-sky-500/40 hover:border-sky-400/80'
    : data.role === 'last_frame'
    ? 'border-fuchsia-500/40 hover:border-fuchsia-400/80'
    : 'border-zinc-800 hover:border-zinc-600';

  return (
    <div
      style={{ width: `${data.widthPx}px`, height: `${INPUT_H}px` }}
      className={`rounded-xl border bg-zinc-950/95 shadow-lg overflow-hidden flex flex-col transition-all duration-200 ${borderCls} ${
        data.dimmed ? 'opacity-35 hover:opacity-85' : 'opacity-100'
      }`}
    >
      <div className="px-2 py-1.5 border-b border-zinc-800/80 bg-zinc-900/90 flex items-center justify-between gap-1 shrink-0">
        <span className={`text-[9px] font-medium px-1.5 py-0.2 rounded border shrink-0 ${roleBadge}`}>
          {data.roleLabel}
        </span>
        <span className="text-[10px] font-mono text-zinc-300 truncate" title={data.title}>
          {data.code}
        </span>
      </div>
      <div className="flex-1 min-h-0 bg-black flex items-center justify-center overflow-hidden p-0.5">
        {data.imageUrl ? (
          <img src={data.imageUrl} alt={data.title} className="w-full h-full object-contain" />
        ) : (
          <span className="text-[10px] text-zinc-600 px-2 text-center">待生成图</span>
        )}
      </div>
      <div className="px-2 py-1 border-t border-zinc-800/80 bg-zinc-950 text-[10px] text-zinc-400 truncate shrink-0">
        {data.title}
      </div>
      <Handle type="source" position={Position.Bottom} id="out-bottom" className="!w-1.5 !h-1.5 !bg-zinc-500/80 !border-0" />
    </div>
  );
}

// ----- 3. Wide Clip Output Card at bottom of each Clip Zone -----
function ClipCardNode({ data, selected }: NodeProps<Node<ClipCardNodeData>>) {
  const shortCode = data.code.split('/').pop() || data.code;
  return (
    <div
      style={{ width: `${CLIP_W}px`, height: `${CLIP_H}px` }}
      className={`rounded-xl border bg-zinc-900/95 shadow-xl overflow-hidden flex items-stretch transition-all duration-200 ${
        selected
          ? 'border-indigo-400 ring-2 ring-indigo-500/40 shadow-indigo-500/20'
          : data.related
          ? 'border-sky-400/75 ring-1 ring-sky-400/25'
          : 'border-zinc-800 hover:border-zinc-600'
      } ${data.dimmed ? 'opacity-40 hover:opacity-85' : 'opacity-100'}`}
    >
      <Handle type="target" position={Position.Top} id="in-top" className="!w-2 !h-2 !bg-indigo-400/80 !border !border-zinc-950" />

      {/* Left: Video frame preview (uncropped object-contain) */}
      <div className="w-[228px] shrink-0 bg-black border-r border-zinc-800 flex items-center justify-center relative overflow-hidden">
        {data.previewUrl ? (
          <img src={data.previewUrl} alt={data.code} className="w-full h-full object-contain" />
        ) : (
          <div className="flex flex-col items-center gap-1 text-zinc-600 text-[11px]">
            <Film className="w-6 h-6" />
            <span>尚未生成视频</span>
          </div>
        )}
        <span className="absolute bottom-1.5 left-1.5 px-1.5 py-0.5 rounded bg-black/80 text-[10px] font-mono text-zinc-200">
          {data.durationSec}s · {data.genMode.toUpperCase()}
        </span>
      </div>

      {/* Middle: Story beat, continuity & status */}
      <div className="flex-1 min-w-0 p-3 flex flex-col justify-between">
        <div className="space-y-1">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <span className="text-sm font-bold text-zinc-100 font-mono truncate">{shortCode}</span>
              <span className={`text-[10px] px-1.5 py-0.5 rounded border ${statusBadgeCls(data.status)}`}>
                {data.status}
              </span>
              {data.autoPass === true && (
                <span className="text-[10px] px-1.5 py-0.5 rounded bg-emerald-500/15 text-emerald-300 border border-emerald-500/30">
                  自检通过
                </span>
              )}
            </div>
            <span className="text-[11px] font-mono text-indigo-300 shrink-0">{data.takeCount} 支抽卡</span>
          </div>
          <p className="text-xs text-zinc-300 line-clamp-2 leading-snug">{data.story}</p>
        </div>

        {data.continuity && (
          <p className="text-[11px] text-zinc-400 line-clamp-1 border-t border-zinc-800/80 pt-1.5">
            衔接：{data.continuity}
          </p>
        )}
      </div>

      {/* Right: 4x2 Review Contact Sheet mini preview when available */}
      {data.sheetUrl && (
        <div className="w-[196px] shrink-0 bg-zinc-950 border-l border-zinc-800 p-1.5 flex flex-col justify-between">
          <div className="flex-1 min-h-0 flex items-center justify-center bg-black rounded overflow-hidden">
            <img src={data.sheetUrl} alt="4×2 拼板" className="w-full h-full object-contain" />
          </div>
          <span className="text-[9px] text-zinc-400 text-center pt-1 font-mono">4×2 抽帧拼板</span>
        </div>
      )}
    </div>
  );
}

// ----- 4. Final Master Output Node on its own centered bottom row -----
function MasterNode({ data, selected }: NodeProps<Node<MasterNodeData>>) {
  const pct = data.totalClips ? Math.round((data.approvedCount / data.totalClips) * 100) : 0;
  return (
    <div
      style={{ width: `${ZONE_W}px`, height: `${ZONE_H}px` }}
      className={`rounded-2xl border bg-gradient-to-br from-emerald-950/40 via-zinc-900/95 to-indigo-950/35 shadow-2xl p-6 flex flex-col justify-between transition-all duration-200 ${
        selected
          ? 'border-emerald-400 ring-2 ring-emerald-500/35'
          : data.related
          ? 'border-emerald-400/75'
          : 'border-emerald-600/45 hover:border-emerald-400/75'
      } ${data.dimmed ? 'opacity-40' : 'opacity-100'}`}
    >
      {data.inSide === 'top' && (
        <Handle type="target" position={Position.Top} id="in-top" className="!w-2.5 !h-2.5 !bg-emerald-400 !border !border-zinc-950" />
      )}

      <div className="flex items-start justify-between gap-4">
        <div className="space-y-1.5">
          <span className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full bg-emerald-500/15 border border-emerald-500/35 text-emerald-300 text-xs font-medium">
            <Clapperboard className="w-3.5 h-3.5" />
            最终成片交付 · FINAL MASTER
          </span>
          <h2 className="text-2xl font-bold text-zinc-100">
            《{data.title}》 · {data.episodeCode}
          </h2>
          <p className="text-xs text-zinc-400">
            {data.episodeTitle} · {data.ratio} · {data.resolution} · 合计 {data.totalSec}s
          </p>
        </div>
        <div className="text-right">
          <div className="text-3xl font-bold font-mono text-emerald-300">{pct}%</div>
          <div className="text-xs text-zinc-400">
            已定稿 {data.approvedCount} / {data.totalClips} 段
          </div>
        </div>
      </div>

      <div className="flex-1 my-4 rounded-xl border border-zinc-800 bg-black/70 flex items-center justify-center overflow-hidden">
        {data.latestVideoUrl ? (
          <video src={data.latestVideoUrl} controls className="w-full h-full object-contain" />
        ) : (
          <div className="text-center space-y-2 px-6">
            <Clapperboard className="w-10 h-10 text-emerald-500/55 mx-auto" />
            <p className="text-sm text-zinc-300 font-medium">全部分镜按顺序汇流至最终成片</p>
            <p className="text-xs text-zinc-500">
              点击此节点在右侧一键导出剪映 / Premiere 素材包 (.zip) 或粗剪合成 MP4
            </p>
          </div>
        )}
      </div>

      <div className="space-y-2">
        <div className="h-2 rounded-full bg-zinc-800 overflow-hidden">
          <div className="h-full bg-emerald-500 rounded-full transition-all" style={{ width: `${pct}%` }} />
        </div>
        <div className="flex justify-between text-xs text-zinc-400 font-mono">
          <span>交付顺序：#01 → #{String(data.totalClips).padStart(2, '0')}</span>
          <span className="text-emerald-300">点击展开交付工作台 →</span>
        </div>
      </div>
    </div>
  );
}

const nodeTypes = {
  clipZone: ClipZoneNode,
  inputCard: InputCardNode,
  clipCard: ClipCardNode,
  master: MasterNode,
};

export function CanvasStudioPage() {
  const { projectId } = useParams();
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);
  const setTaskDrawerOpen = useUIStore((s) => s.setTaskDrawerOpen);

  const projQ = useQuery({
    queryKey: ['project', projectId],
    queryFn: () => api.getProject(projectId!),
    enabled: Boolean(projectId),
  });
  const layoutQ = useQuery({
    queryKey: ['canvas-layout', projectId, LAYOUT_SCOPE],
    queryFn: () => api.getCanvasLayout(projectId!, LAYOUT_SCOPE),
    enabled: Boolean(projectId),
  });

  const [nodes, setNodes, onNodesChange] = useNodesState<Node<CanvasNodeData>>([]);
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [colsPerRow, setColsPerRow] = useState<number>(3);
  const [layoutNonce, setLayoutNonce] = useState<number>(0);
  const [quickPrompt, setQuickPrompt] = useState('');
  const [preflight, setPreflight] = useState<PreflightReport | null>(null);
  const [zoomImg, setZoomImg] = useState<{ url: string; title: string } | null>(null);
  const [rfInstance, setRfInstance] = useState<ReactFlowInstance<Node<CanvasNodeData>, Edge> | null>(null);
  const hasFittedRef = useRef(false);
  const rfRef = useRef<ReactFlowInstance<Node<CanvasNodeData>, Edge> | null>(null);
  rfRef.current = rfInstance;

  const data = projQ.data;
  const savedLayout = layoutQ.data?.layout || {};

  // Clear ALL selection state (both our selectedId and React Flow's internal node/edge selection)
  const clearSelection = useCallback(() => {
    setSelectedId('');
    setNodes((nds) => (nds.some((n) => n.selected) ? nds.map((n) => (n.selected ? { ...n, selected: false } : n)) : nds));
    setEdges((eds) => (eds.some((e) => e.selected) ? eds.map((e) => (e.selected ? { ...e, selected: false } : e)) : eds));
  }, [setNodes, setEdges]);

  const fitOverview = useCallback(() => {
    clearSelection();
    window.setTimeout(() => {
      rfRef.current?.fitView({ padding: 0.08, duration: 320 });
    }, 30);
  }, [clearSelection]);

  useEffect(() => {
    hasFittedRef.current = false;
    setSelectedId('');
  }, [projectId]);

  useEffect(() => {
    if (!data) return;
    const assetById = new Map<string, AssetItem>();
    data.assets.forEach((a) => assetById.set(a.id, a));

    const nextNodes: Node<CanvasNodeData>[] = [];
    const nextEdges: Edge[] = [];
    const pos = (id: string, fallbackX: number, fallbackY: number) =>
      savedLayout[id] ? { x: savedLayout[id].x, y: savedLayout[id].y } : { x: fallbackX, y: fallbackY };

    const cellCoord = (idx: number) => {
      const row = Math.floor(idx / colsPerRow);
      const offset = idx % colsPerRow;
      const isLtr = row % 2 === 0;
      const col = isLtr ? offset : colsPerRow - 1 - offset;
      return { row, col, isLtr, x: 40 + col * STEP_X, y: 40 + row * STEP_Y };
    };

    const clipCount = data.clips.length;
    const inSideForClip = (idx: number): 'left' | 'right' | 'top' | undefined => {
      if (idx <= 0) return undefined;
      const prev = cellCoord(idx - 1);
      const cur = cellCoord(idx);
      if (prev.row < cur.row) return 'top';
      return cur.isLtr ? 'left' : 'right';
    };
    const outSideForClip = (idx: number): 'left' | 'right' | 'bottom' | undefined => {
      if (idx === clipCount - 1) return 'bottom';
      const cur = cellCoord(idx);
      const next = cellCoord(idx + 1);
      if (next.row > cur.row) return 'bottom';
      return cur.isLtr ? 'right' : 'left';
    };

    const zoneNodeIds: string[] = [];

    data.clips.forEach((c, idx) => {
      const cell = cellCoord(idx);
      const zoneId = `zone:${c.id}`;
      const clipNodeId = `clip:${c.id}`;
      zoneNodeIds.push(zoneId);

      type LocalInput = {
        id: string;
        role: 'first_frame' | 'asset' | 'last_frame';
        roleLabel: string;
        code: string;
        title: string;
        imageUrl?: string;
        status: string;
        assetId?: string;
      };
      const localInputs: LocalInput[] = [];

      if (c.firstFrameUrl) {
        localInputs.push({
          id: `in:${c.id}:first`,
          role: 'first_frame',
          roleLabel: '首帧',
          code: 'FIRST',
          title: '严格首帧 (first_frame)',
          imageUrl: c.firstFrameUrl,
          status: 'approved',
        });
      }

      c.assets.forEach((ref) => {
        const full = assetById.get(ref.assetId);
        if (c.firstFrameMediaId && full?.imageMediaId && full.imageMediaId === c.firstFrameMediaId && c.assets.length === 1) {
          localInputs[0].code = ref.code;
          localInputs[0].title = `首帧 · ${ref.name}`;
          localInputs[0].assetId = ref.assetId;
          return;
        }
        const typeLabel = ref.assetType === 'character' ? '角色' : ref.assetType === 'scene' ? '场景' : '道具';
        localInputs.push({
          id: `in:${c.id}:asset:${ref.assetId}`,
          role: 'asset',
          roleLabel: typeLabel,
          code: ref.code,
          title: ref.name,
          imageUrl: full?.imageUrl || ref.imageUrl,
          status: full?.status || 'planned',
          assetId: ref.assetId,
        });
      });

      if (c.lastFrameUrl) {
        localInputs.push({
          id: `in:${c.id}:last`,
          role: 'last_frame',
          roleLabel: '尾帧',
          code: 'LAST',
          title: '严格尾帧 (last_frame)',
          imageUrl: c.lastFrameUrl,
          status: 'approved',
        });
      }

      const selectedTake =
        c.takes?.find((t) => t.id === c.selectedTakeId || t.status === 'selected') ||
        c.takes?.find((t) => Boolean(t.videoUrl));
      const previewUrl = selectedTake?.endingFrameUrl || c.finalEndingFrameUrl || c.firstFrameUrl;

      // 1) Parent Clip Zone container
      nextNodes.push({
        id: zoneId,
        type: 'clipZone',
        position: pos(zoneId, cell.x, cell.y),
        style: { width: ZONE_W, height: ZONE_H },
        zIndex: 0,
        data: {
          kind: 'clipZone',
          index: idx,
          clipId: c.id,
          code: c.code,
          durationSec: c.durationSec,
          genMode: c.genMode || 'r2v',
          status: c.finalStatus,
          rowDir: cell.isLtr ? 'ltr' : 'rtl',
          inputCount: localInputs.length,
          takeCount: c.takes?.length || 0,
          inSide: inSideForClip(idx),
          outSide: outSideForClip(idx),
        },
      });

      // 2) Child Input Nodes centered in top half
      const nInputs = localInputs.length;
      const gap = nInputs > 5 ? 10 : 16;
      const maxCardW = nInputs > 0 ? Math.floor((ZONE_W - 48 - gap * (nInputs - 1)) / nInputs) : 148;
      const cardW = Math.max(106, Math.min(152, maxCardW));
      const totalInputsW = nInputs * cardW + Math.max(0, nInputs - 1) * gap;
      const startX = Math.round((ZONE_W - totalInputsW) / 2);

      localInputs.forEach((inp, iIdx) => {
        nextNodes.push({
          id: inp.id,
          type: 'inputCard',
          parentId: zoneId,
          extent: 'parent',
          draggable: false,
          position: { x: startX + iIdx * (cardW + gap), y: INPUT_TOP_Y },
          zIndex: 10,
          data: {
            kind: 'input',
            role: inp.role,
            roleLabel: inp.roleLabel,
            code: inp.code,
            title: inp.title,
            imageUrl: inp.imageUrl,
            status: inp.status,
            clipId: c.id,
            assetId: inp.assetId,
            widthPx: cardW,
          },
        });

        const stroke =
          inp.role === 'first_frame' ? '#38bdf8' : inp.role === 'last_frame' ? '#e879f9' : '#6366f1';
        nextEdges.push({
          id: `${inp.id}->${clipNodeId}`,
          source: inp.id,
          sourceHandle: 'out-bottom',
          target: clipNodeId,
          targetHandle: 'in-top',
          type: 'default',
          style: { stroke, strokeWidth: 1.5, strokeLinecap: 'round' },
          markerEnd: { type: MarkerType.ArrowClosed, width: 11, height: 11, color: stroke },
        });
      });

      // 3) Child Clip Output Bar
      nextNodes.push({
        id: clipNodeId,
        type: 'clipCard',
        parentId: zoneId,
        extent: 'parent',
        draggable: false,
        position: { x: 24, y: CLIP_Y },
        zIndex: 10,
        data: {
          kind: 'clipCard',
          index: idx,
          clipId: c.id,
          code: c.code,
          durationSec: c.durationSec,
          genMode: c.genMode || 'r2v',
          status: c.finalStatus,
          story: c.sourceStory || c.promptText || '待编写剧情摘要与提示词',
          continuity: c.continuityReason || '',
          previewUrl,
          sheetUrl: selectedTake?.sheetUrl,
          takeCount: c.takes?.length || 0,
          autoPass: selectedTake?.autoPass,
        },
      });
    });

    // 4) Final Master Node on its own centered bottom row
    const totalClipRows = clipCount > 0 ? Math.ceil(clipCount / colsPerRow) : 0;
    const effectiveCols = clipCount > 0 ? Math.min(colsPerRow, clipCount) : 1;
    const gridTotalW = effectiveCols * ZONE_W + Math.max(0, effectiveCols - 1) * COL_GAP;
    const masterX = 40 + Math.round((gridTotalW - ZONE_W) / 2);
    const masterY = 40 + totalClipRows * STEP_Y;
    const masterNodeId = `master:${data.project.id}`;
    const ep = data.episodes[0];
    const approvedClips = data.clips.filter((c) => c.finalStatus === 'approved').length;
    const totalSec = data.clips.reduce((s, c) => s + c.durationSec, 0);
    const latestRender = data.renders[0];

    nextNodes.push({
      id: masterNodeId,
      type: 'master',
      position: pos(masterNodeId, masterX, masterY),
      zIndex: 5,
      data: {
        kind: 'master',
        projectId: data.project.id,
        title: data.project.title,
        episodeCode: ep?.code || 'EP001',
        episodeTitle: ep?.title || '第 1 集',
        ratio: data.project.ratio,
        resolution: data.project.videoResolution,
        approvedCount: approvedClips,
        totalClips: data.clips.length,
        totalSec,
        inSide: clipCount > 0 ? 'top' : undefined,
        latestVideoUrl: latestRender?.videoUrl,
      },
    });

    // 5) Sleek Inter-Zone Sequence Edges (NO text badges on edges!)
    const sequenceZones = [...zoneNodeIds, masterNodeId];
    for (let i = 0; i < sequenceZones.length - 1; i++) {
      const isFinalToMaster = i === sequenceZones.length - 2;
      const outSide = outSideForClip(i) || 'bottom';
      const inSide = isFinalToMaster ? 'top' : inSideForClip(i + 1) || 'left';
      const stroke = isFinalToMaster ? '#10b981' : '#818cf8';

      nextEdges.push({
        id: `seq:${sequenceZones[i]}->${sequenceZones[i + 1]}`,
        source: sequenceZones[i],
        sourceHandle: `out-${outSide}`,
        target: sequenceZones[i + 1],
        targetHandle: `in-${inSide}`,
        type: 'smoothstep',
        pathOptions: { borderRadius: 24 },
        animated: false,
        style: {
          stroke,
          strokeWidth: isFinalToMaster ? 2.2 : 1.8,
          strokeLinecap: 'round',
        },
        markerEnd: {
          type: MarkerType.ArrowClosed,
          width: isFinalToMaster ? 15 : 13,
          height: isFinalToMaster ? 15 : 13,
          color: stroke,
        },
      } as Edge);
    }

    setNodes(nextNodes);
    setEdges(nextEdges);
  }, [data, layoutQ.data, colsPerRow, layoutNonce]);

  useEffect(() => {
    if (!rfInstance || nodes.length === 0 || hasFittedRef.current) return;
    hasFittedRef.current = true;
    const timer = window.setTimeout(() => {
      rfInstance.fitView({ padding: 0.08, duration: 250 });
    }, 60);
    return () => window.clearTimeout(timer);
  }, [rfInstance, nodes.length, layoutNonce, colsPerRow]);

  const selectedNode = useMemo(() => nodes.find((n) => n.id === selectedId), [nodes, selectedId]);
  const selectedInputData: InputNodeData | undefined =
    selectedNode?.data.kind === 'input' ? selectedNode.data : undefined;

  const selectedAsset: AssetItem | undefined = useMemo(() => {
    if (!selectedInputData?.assetId) return undefined;
    const targetAssetId = selectedInputData.assetId;
    return data?.assets.find((a) => a.id === targetAssetId);
  }, [selectedInputData, data]);

  const selectedClip: ClipItem | undefined = useMemo(() => {
    if (!selectedNode) return undefined;
    const d = selectedNode.data;
    if (d.kind === 'clipCard' || d.kind === 'clipZone') {
      const targetClipId = d.clipId;
      return data?.clips.find((c) => c.id === targetClipId);
    }
    if (d.kind === 'input' && !d.assetId) {
      const targetClipId = d.clipId;
      return data?.clips.find((c) => c.id === targetClipId);
    }
    return undefined;
  }, [selectedNode, data]);

  const selectedMaster = selectedNode?.data.kind === 'master' ? selectedNode.data : undefined;
  const isInspectorOpen = Boolean(selectedNode);

  // Sleek focus-based edge & zone highlighting
  const { styledNodes, styledEdges, relatedCount } = useMemo(() => {
    const activeIds = new Set<string>();
    if (selectedNode) {
      const d = selectedNode.data;
      if (d.kind === 'clipZone' || d.kind === 'clipCard') {
        activeIds.add(`clip:${d.clipId}`);
        activeIds.add(`zone:${d.clipId}`);
      } else {
        activeIds.add(selectedNode.id);
      }
    }

    if (activeIds.size === 0) {
      const calmEdges = edges.map((e) => {
        const isSeq = e.id.startsWith('seq:');
        const isMasterEdge = e.target.startsWith('master:');
        return {
          ...e,
          animated: false,
          style: {
            ...(e.style || {}),
            opacity: isMasterEdge ? 0.75 : isSeq ? 0.52 : 0.44,
          },
        };
      });
      return { styledNodes: nodes, styledEdges: calmEdges, relatedCount: 0 };
    }

    const neighborIds = new Set<string>();
    const activeZoneIds = new Set<string>();
    let highlightedEdgeCount = 0;

    const nextEdges = edges.map((e) => {
      const isRelated = activeIds.has(e.source) || activeIds.has(e.target);
      if (isRelated) {
        highlightedEdgeCount++;
        if (!activeIds.has(e.source)) neighborIds.add(e.source);
        if (!activeIds.has(e.target)) neighborIds.add(e.target);
        const isMasterEdge = e.target.startsWith('master:');
        const strokeCol = String((e.style as Record<string, unknown> | undefined)?.stroke || '#818cf8');
        const glowColor = isMasterEdge
          ? 'rgba(52, 211, 153, 0.55)'
          : strokeCol === '#38bdf8'
          ? 'rgba(56, 189, 248, 0.55)'
          : strokeCol === '#e879f9'
          ? 'rgba(232, 121, 249, 0.55)'
          : 'rgba(129, 140, 248, 0.55)';
        return {
          ...e,
          animated: true,
          zIndex: 30,
          style: {
            ...(e.style || {}),
            stroke: isMasterEdge ? '#34d399' : strokeCol,
            strokeWidth: isMasterEdge ? 2.8 : 2.3,
            opacity: 1,
            filter: `drop-shadow(0 0 6px ${glowColor})`,
          },
        };
      }
      return {
        ...e,
        animated: false,
        zIndex: 0,
        style: { ...(e.style || {}), strokeWidth: 1.2, opacity: 0.08, filter: undefined },
      };
    });

    nodes.forEach((n) => {
      if (activeIds.has(n.id) || neighborIds.has(n.id)) {
        if (n.data.kind === 'clipZone') activeZoneIds.add(n.id);
        if (n.parentId) activeZoneIds.add(n.parentId);
      }
    });

    const nextNodes = nodes.map((n) => {
      if (n.data.kind === 'clipZone') {
        const isFoc = activeZoneIds.has(n.id);
        return {
          ...n,
          data: { ...n.data, focused: isFoc, dimmed: !isFoc },
        };
      }
      const isSelf = activeIds.has(n.id);
      const isNeighbor = neighborIds.has(n.id);
      const inActiveZone = Boolean(n.parentId && activeZoneIds.has(n.parentId));
      return {
        ...n,
        data: {
          ...n.data,
          related: !isSelf && isNeighbor,
          dimmed: !isSelf && !isNeighbor && !inActiveZone,
        },
      };
    });

    return { styledNodes: nextNodes, styledEdges: nextEdges, relatedCount: highlightedEdgeCount };
  }, [nodes, edges, selectedNode]);

  useEffect(() => {
    setPreflight(null);
    if (selectedAsset) setQuickPrompt(selectedAsset.promptText || '');
    else if (selectedClip) setQuickPrompt(selectedClip.promptText || '');
    else setQuickPrompt('');
  }, [selectedId, selectedAsset?.updatedAt, selectedClip?.updatedAt]);

  const saveLayoutMut = useMutation({
    mutationFn: async () => {
      const map: Record<string, { x: number; y: number }> = {};
      nodes
        .filter((n) => !n.parentId)
        .forEach((n) => {
          map[n.id] = { x: Math.round(n.position.x), y: Math.round(n.position.y) };
        });
      await api.saveCanvasLayout(projectId!, LAYOUT_SCOPE, map, []);
      return map;
    },
    onSuccess: (map) => {
      qc.setQueryData(['canvas-layout', projectId, LAYOUT_SCOPE], { layout: map, hiddenNodes: [] });
      pushToast('success', '分镜小画布布局已持久化到云端');
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const resetLayoutMut = useMutation({
    mutationFn: () => api.saveCanvasLayout(projectId!, LAYOUT_SCOPE, {}, []),
    onSuccess: () => {
      hasFittedRef.current = false;
      clearSelection();
      qc.setQueryData(['canvas-layout', projectId, LAYOUT_SCOPE], { layout: {}, hiddenNodes: [] });
      setLayoutNonce((n) => n + 1);
      window.setTimeout(() => {
        rfRef.current?.fitView({ padding: 0.08, duration: 300 });
      }, 60);
      pushToast('success', '已恢复默认蛇形排版');
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const savePromptMut = useMutation({
    mutationFn: async () => {
      if (selectedAsset) return api.updateAsset(selectedAsset.id, { promptText: quickPrompt });
      if (selectedClip) return api.updateClip(selectedClip.id, { promptText: quickPrompt });
    },
    onSuccess: () => {
      pushToast('success', '节点提示词已保存');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const selectAssetVerMut = useMutation({
    mutationFn: ({ assetId, versionId }: { assetId: string; versionId: string }) =>
      api.selectAssetVersion(assetId, versionId),
    onSuccess: (res) => {
      pushToast('success', `已切换为 v${res.versionNo} 作为当前参考图`);
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const runGenMut = useMutation({
    mutationFn: async () => {
      if (selectedAsset) {
        await api.updateAsset(selectedAsset.id, { promptText: quickPrompt });
        return api.generateAssetImage(selectedAsset.id);
      }
      if (selectedClip) {
        await api.updateClip(selectedClip.id, { promptText: quickPrompt });
        return api.generateClipVideo(selectedClip.id, { pass: 'final' });
      }
    },
    onSuccess: () => {
      pushToast('success', '生成任务已从画布直接发起');
      setTaskDrawerOpen(true);
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const approveMut = useMutation({
    mutationFn: async () => {
      if (selectedAsset) return api.setAssetStatus(selectedAsset.id, 'approved');
      if (selectedClip) return api.setClipStatus(selectedClip.id, 'approved', 'final');
    },
    onSuccess: () => {
      pushToast('success', '已采用并通过该节点');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const assembleMut = useMutation({
    mutationFn: (episodeId: string) => api.assembleEpisode(episodeId, { purpose: 'preview' }),
    onSuccess: () => {
      pushToast('success', '成片合成任务已入队（-14 LUFS 响度统一 + 解码校验）');
      setTaskDrawerOpen(true);
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const preflightMut = useMutation({
    mutationFn: () => api.clipPreflight(selectedClip!.id, quickPrompt),
    onSuccess: (rep) => setPreflight(rep),
  });

  const selectedClipTake = useMemo(() => {
    if (!selectedClip) return undefined;
    return (
      selectedClip.takes?.find((t) => t.id === selectedClip.selectedTakeId || t.status === 'selected') ||
      selectedClip.takes?.[0]
    );
  }, [selectedClip]);

  const ep = data?.episodes[0];

  // Interactive MiniMap handlers: click any node in minimap to jump + select it!
  const handleMiniMapNodeClick = useCallback((_: React.MouseEvent, node: Node<CanvasNodeData>) => {
    const targetZoneId = node.parentId || node.id;
    const selectTargetId = node.data.kind === 'clipZone' ? `clip:${node.data.clipId}` : node.id;
    setSelectedId(selectTargetId);
    window.setTimeout(() => {
      rfRef.current?.fitView({ nodes: [{ id: targetZoneId }], padding: 0.16, duration: 350 });
    }, 20);
  }, []);

  const handleMiniMapClick = useCallback((_: React.MouseEvent, position: { x: number; y: number }) => {
    const inst = rfRef.current;
    if (!inst) return;
    inst.setCenter(position.x, position.y, { zoom: Math.max(inst.getZoom(), 0.65), duration: 300 });
  }, []);

  return (
    <div className="flex-1 relative min-h-[calc(100vh-3.5rem)] w-full overflow-hidden bg-zinc-950">
      {/* Full-Width Interactive Serpentine Canvas */}
      <div className="absolute inset-0">
        {/* Top Floating Controls */}
        <div className="absolute top-3 left-3 z-10 flex flex-wrap items-center gap-2 pointer-events-none">
          <div className="flex flex-wrap items-center gap-1.5 pointer-events-auto">
            <button
              onClick={fitOverview}
              className="px-2.5 py-1.5 rounded-lg bg-zinc-900/90 hover:bg-zinc-800 border border-zinc-700 text-xs text-zinc-100 flex items-center gap-1.5 shadow backdrop-blur transition"
              title="缩放查看完整蛇形分镜流与成片"
            >
              <Crosshair className="w-3.5 h-3.5 text-indigo-400" />
              全景总览
            </button>

            <div className="inline-flex rounded-lg bg-zinc-900/90 border border-zinc-700 p-0.5 text-[11px] backdrop-blur">
              {[2, 3, 4].map((n) => (
                <button
                  key={n}
                  onClick={() => {
                    setColsPerRow(n);
                    hasFittedRef.current = false;
                  }}
                  className={`px-2 py-1 rounded-md transition ${
                    colsPerRow === n ? 'bg-indigo-600 text-white' : 'text-zinc-400 hover:text-zinc-100'
                  }`}
                  title={`每行排列 ${n} 个分镜小画布`}
                >
                  {n}列
                </button>
              ))}
            </div>

            <button
              onClick={() => saveLayoutMut.mutate()}
              disabled={saveLayoutMut.isPending}
              className="px-2.5 py-1.5 rounded-lg bg-zinc-900/90 hover:bg-zinc-800 border border-zinc-700 text-xs text-zinc-100 flex items-center gap-1 shadow backdrop-blur"
            >
              <Save className="w-3.5 h-3.5 text-indigo-400" />
              保存布局
            </button>
            <button
              onClick={() => resetLayoutMut.mutate()}
              disabled={resetLayoutMut.isPending}
              className="px-2.5 py-1.5 rounded-lg bg-zinc-900/90 hover:bg-zinc-800 border border-zinc-700 text-xs text-zinc-300 flex items-center gap-1 shadow backdrop-blur"
              title="将所有小画布恢复回默认蛇形网格位置（不影响作品数据）"
            >
              <LayoutGrid className="w-3.5 h-3.5 text-zinc-400" />
              恢复默认排版
            </button>
          </div>

          <span className="px-2.5 py-1.5 rounded-lg bg-zinc-900/80 border border-zinc-800 text-[11px] text-zinc-400 backdrop-blur">
            {selectedId
              ? `已高亮 ${relatedCount} 条关联连线 · 点击空白处收起工作台`
              : `${data?.clips.length || 0} 个分镜小画布 · 点击节点打开工作台 · 小地图支持点选定位`}
          </span>
        </div>

        <ReactFlow
          nodes={styledNodes}
          edges={styledEdges}
          nodeTypes={nodeTypes}
          onInit={setRfInstance}
          onNodesChange={onNodesChange}
          onEdgesChange={onEdgesChange}
          onNodeClick={(_, n) => {
            if (n.data.kind === 'clipZone') {
              setSelectedId(`clip:${n.data.clipId}`);
            } else {
              setSelectedId(n.id);
            }
          }}
          onNodeDoubleClick={(_, n) => {
            const targetZoneId = n.parentId || n.id;
            window.setTimeout(() => {
              rfRef.current?.fitView({ nodes: [{ id: targetZoneId }], padding: 0.14, duration: 320 });
            }, 20);
          }}
          onPaneClick={clearSelection}
          fitView
          minZoom={0.1}
          maxZoom={1.6}
          proOptions={{ hideAttribution: true }}
        >
          <Background color="#27272a" gap={28} />
          <Controls className="[&>button]:!bg-zinc-900 [&>button]:!border-zinc-700 [&>button]:!text-zinc-200 [&>button:hover]:!bg-zinc-800 [&>button>svg]:!fill-current" />
          <MiniMap
            pannable
            zoomable
            onNodeClick={handleMiniMapNodeClick}
            onClick={handleMiniMapClick}
            bgColor="#121216"
            nodeBorderRadius={6}
            nodeColor={(n) => {
              if (n.type === 'master') return '#10b981';
              if (n.type === 'clipCard') return '#6366f1';
              if (n.data.kind === 'clipZone') return n.data.focused ? '#312e81' : '#27272a';
              return '#38bdf8';
            }}
            nodeStrokeColor={(n) => {
              if (n.id === selectedId || (n.data.kind === 'clipZone' && n.data.focused)) return '#a5b4fc';
              return '#3f3f46';
            }}
            nodeStrokeWidth={2}
            maskColor="rgba(9, 9, 11, 0.72)"
            style={{
              right: isInspectorOpen ? 428 : 16,
              bottom: 16,
              transition: 'right 220ms cubic-bezier(0.22, 1, 0.36, 1)',
              cursor: 'pointer',
            }}
            className="!border !border-zinc-700/90 !rounded-xl !shadow-2xl hover:!border-indigo-500/60"
          />
        </ReactFlow>
      </div>

      {/* Collapsible Right Slide-Over Inspector (Hidden when nothing selected!) */}
      <aside
        aria-hidden={!isInspectorOpen}
        className={`absolute top-0 right-0 bottom-0 z-20 w-[412px] max-w-[92vw] border-l border-zinc-800 bg-zinc-900/95 backdrop-blur-md shadow-2xl p-5 overflow-y-auto space-y-4 text-xs transition-transform duration-200 ease-out ${
          isInspectorOpen ? 'translate-x-0' : 'translate-x-full pointer-events-none'
        }`}
      >
        {selectedMaster ? (
          <div className="space-y-4">
            <div className="pb-3 border-b border-zinc-800 flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <Clapperboard className="w-4 h-4 text-emerald-400 shrink-0" />
                <h2 className="text-sm font-bold text-zinc-100 truncate">最终成片交付 · {selectedMaster.episodeCode}</h2>
              </div>
              <div className="flex items-center gap-2 shrink-0">
                <span className="px-2 py-0.5 rounded bg-emerald-500/20 text-emerald-300 font-mono">
                  {selectedMaster.approvedCount}/{selectedMaster.totalClips} 定稿
                </span>
                <button
                  onClick={clearSelection}
                  className="p-1 rounded-lg text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800"
                  title="收起工作台"
                >
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>

            <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-3.5 space-y-1.5 text-zinc-300">
              <div>作品：《{selectedMaster.title}》</div>
              <div>规格：{selectedMaster.ratio} · {selectedMaster.resolution} · 合计 {selectedMaster.totalSec} 秒</div>
              <div className="text-zinc-400 text-[11px]">
                所有 {selectedMaster.totalClips} 个分镜小画布的当前选定 Take 将按蛇形顺序打包导出或粗剪合成。
              </div>
            </div>

            {selectedMaster.latestVideoUrl && (
              <video src={selectedMaster.latestVideoUrl} controls className="w-full rounded-xl max-h-64 bg-black border border-zinc-800" />
            )}

            {ep && (
              <div className="flex flex-col gap-2">
                <a
                  href={api.exportEpisodeBundleUrl(ep.id)}
                  download
                  className="w-full py-2.5 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white font-medium flex items-center justify-center gap-1.5"
                >
                  <Download className="w-4 h-4" />
                  导出剪映 / PR 精剪素材包 (.zip)
                </a>
                <button
                  onClick={() => assembleMut.mutate(ep.id)}
                  disabled={selectedMaster.approvedCount === 0 || assembleMut.isPending}
                  className="w-full py-2.5 rounded-xl bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium flex items-center justify-center gap-1.5"
                >
                  <Play className="w-4 h-4" />
                  粗剪合成成片 MP4 (-14 LUFS)
                </button>
                <Link
                  to={`/projects/${projectId}/post`}
                  className="w-full py-2 rounded-xl bg-zinc-800 hover:bg-zinc-700 text-zinc-200 flex items-center justify-center gap-1.5"
                >
                  <ExternalLink className="w-3.5 h-3.5" />
                  前往后期时间线与版权曲库
                </Link>
              </div>
            )}
          </div>
        ) : selectedNode ? (
          <>
            <div className="pb-3 border-b border-zinc-800 flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                {selectedAsset ? (
                  <User className="w-4 h-4 text-sky-400 shrink-0" />
                ) : (
                  <Film className="w-4 h-4 text-indigo-400 shrink-0" />
                )}
                <h2 className="text-sm font-bold text-zinc-100 truncate">
                  {selectedAsset
                    ? `${selectedAsset.code} · ${selectedAsset.name}`
                    : selectedInputData
                    ? `${selectedInputData.roleLabel} · ${selectedInputData.title}`
                    : selectedClip
                    ? `${selectedClip.code} (${selectedClip.durationSec}s)`
                    : '节点详情'}
                </h2>
              </div>
              <button
                onClick={clearSelection}
                className="p-1 rounded-lg text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800 shrink-0"
                title="收起工作台"
              >
                <X className="w-4 h-4" />
              </button>
            </div>

            {/* Keyframe-only preview */}
            {selectedInputData && !selectedAsset && selectedInputData.imageUrl && (
              <div className="relative rounded-xl overflow-hidden bg-black border border-zinc-800">
                <img
                  src={selectedInputData.imageUrl}
                  alt={selectedInputData.title}
                  onClick={() => setZoomImg({ url: selectedInputData.imageUrl!, title: selectedInputData.title })}
                  className="w-full max-h-[360px] object-contain cursor-zoom-in"
                />
                <button
                  onClick={() => setZoomImg({ url: selectedInputData.imageUrl!, title: selectedInputData.title })}
                  className="absolute bottom-2 right-2 px-2 py-1 rounded bg-black/80 text-[10px] text-zinc-200 flex items-center gap-1"
                >
                  <Maximize2 className="w-3 h-3" />
                  查看大图
                </button>
              </div>
            )}

            {/* Asset preview + quick v1..vN version switcher */}
            {selectedAsset?.imageUrl && (
              <div className="space-y-2">
                <div className="relative rounded-xl overflow-hidden bg-black border border-zinc-800">
                  <img
                    src={selectedAsset.imageUrl}
                    alt={selectedAsset.name}
                    onClick={() =>
                      setZoomImg({ url: selectedAsset.imageUrl!, title: `${selectedAsset.code} · ${selectedAsset.name}` })
                    }
                    className="w-full max-h-[380px] object-contain cursor-zoom-in"
                  />
                  <button
                    onClick={() =>
                      setZoomImg({ url: selectedAsset.imageUrl!, title: `${selectedAsset.code} · ${selectedAsset.name}` })
                    }
                    className="absolute bottom-2 right-2 px-2 py-1 rounded bg-black/80 text-[10px] text-zinc-200 flex items-center gap-1"
                  >
                    <Maximize2 className="w-3 h-3" />
                    查看大图
                  </button>
                </div>

                {selectedAsset.versions && selectedAsset.versions.length > 1 && (
                  <div className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-2.5 space-y-1.5">
                    <div className="text-[11px] text-zinc-400 flex items-center gap-1">
                      <History className="w-3 h-3" />
                      历史版本一键切换（v1–v{selectedAsset.versions.length}）
                    </div>
                    <div className="flex gap-1.5 overflow-x-auto pb-0.5">
                      {selectedAsset.versions.map((v) => (
                        <button
                          key={v.id}
                          onClick={() => selectAssetVerMut.mutate({ assetId: selectedAsset.id, versionId: v.id })}
                          title={`${v.label} (${v.sizeLabel})`}
                          className={`relative shrink-0 rounded-md overflow-hidden border bg-black transition ${
                            v.status === 'selected'
                              ? 'border-indigo-400 ring-1 ring-indigo-400'
                              : 'border-zinc-700 opacity-70 hover:opacity-100'
                          }`}
                        >
                          <img src={v.imageUrl} alt={v.label} className="w-11 h-11 object-contain" />
                          <span className="absolute bottom-0 inset-x-0 bg-black/80 text-[9px] font-mono text-center text-zinc-100">
                            v{v.versionNo}
                          </span>
                        </button>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            )}

            {/* Clip video & 4x2 contact sheet preview */}
            {selectedClip && !selectedAsset && (
              <div className="space-y-2.5">
                {selectedClip.finalVideoUrl && (
                  <video
                    src={selectedClip.finalVideoUrl}
                    controls
                    className="w-full rounded-xl max-h-56 bg-black border border-zinc-800"
                  />
                )}
                {selectedClipTake?.sheetUrl && (
                  <div className="relative rounded-xl overflow-hidden border border-zinc-800 bg-black">
                    <img
                      src={selectedClipTake.sheetUrl}
                      alt="4×2 抽帧大拼板"
                      onClick={() =>
                        setZoomImg({
                          url: selectedClipTake.sheetUrl!,
                          title: `${selectedClip.code} · a${selectedClipTake.attemptNo} 4×2 抽帧大拼板`,
                        })
                      }
                      className="w-full max-h-40 object-contain cursor-zoom-in"
                    />
                    <button
                      onClick={() =>
                        setZoomImg({
                          url: selectedClipTake.sheetUrl!,
                          title: `${selectedClip.code} · a${selectedClipTake.attemptNo} 4×2 抽帧大拼板`,
                        })
                      }
                      className="absolute bottom-2 right-2 px-2 py-1 rounded bg-black/80 text-[10px] text-zinc-200 flex items-center gap-1"
                    >
                      <Maximize2 className="w-3 h-3" />
                      放大 4×2 拼板
                    </button>
                  </div>
                )}
              </div>
            )}

            {(selectedAsset || selectedClip) && (
              <div className="space-y-3">
                <label className="block space-y-1.5">
                  <span className="text-zinc-300 font-medium">{selectedAsset ? '生图提示词' : '视频生成提示词'}</span>
                  <textarea
                    rows={8}
                    value={quickPrompt}
                    onChange={(e) => setQuickPrompt(e.target.value)}
                    className="w-full rounded-xl bg-zinc-950 border border-zinc-800 p-3 font-mono text-zinc-100 leading-relaxed focus:outline-none focus:border-indigo-500"
                  />
                </label>

                <div className="flex flex-wrap gap-2">
                  <button
                    onClick={() => savePromptMut.mutate()}
                    className="px-3 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-200 flex items-center gap-1"
                  >
                    <Save className="w-3.5 h-3.5" />
                    保存提示词
                  </button>
                  {selectedClip && !selectedAsset && (
                    <button
                      onClick={() => preflightMut.mutate()}
                      className="px-3 py-1.5 rounded-lg bg-sky-600/20 hover:bg-sky-600/30 border border-sky-500/40 text-sky-200 flex items-center gap-1"
                    >
                      <ShieldCheck className="w-3.5 h-3.5" />
                      预检
                    </button>
                  )}
                  <button
                    onClick={() => runGenMut.mutate()}
                    disabled={runGenMut.isPending}
                    className="px-3.5 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium flex items-center gap-1"
                  >
                    {selectedAsset ? <ImagePlus className="w-3.5 h-3.5" /> : <Play className="w-3.5 h-3.5" />}
                    {selectedAsset ? '生成参考图' : '发起新抽卡'}
                  </button>
                  {((selectedAsset && selectedAsset.imageUrl) || (selectedClip && !selectedAsset && selectedClip.finalVideoUrl)) && (
                    <button
                      onClick={() => approveMut.mutate()}
                      className="px-3 py-1.5 rounded-lg bg-emerald-600/20 hover:bg-emerald-600/30 border border-emerald-500/40 text-emerald-300 flex items-center gap-1"
                    >
                      <Check className="w-3.5 h-3.5" />
                      通过采用
                    </button>
                  )}
                  {selectedClip && !selectedAsset && (
                    <Link
                      to={`/projects/${projectId}/script`}
                      className="px-2.5 py-1.5 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-300 flex items-center gap-1"
                    >
                      <ExternalLink className="w-3 h-3" />
                      多卡画廊
                    </Link>
                  )}
                </div>

                {preflight && (
                  <div
                    className={`rounded-xl border p-3 space-y-1 ${
                      preflight.passed ? 'border-emerald-700/50 bg-emerald-950/30' : 'border-red-700/50 bg-red-950/30'
                    }`}
                  >
                    <div className="font-semibold">
                      {preflight.passed
                        ? `预检通过 · 约 ${preflight.estimatePoints} 积分`
                        : `预检失败（${preflight.errors.length} 项错误）`}
                    </div>
                    {preflight.errors.map((e, i) => (
                      <div key={i} className="text-red-300">
                        [{e.group}] {e.message}
                      </div>
                    ))}
                    {preflight.warnings.map((w, i) => (
                      <div key={i} className="text-amber-300">
                        [{w.group}] {w.message}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            )}
          </>
        ) : null}
      </aside>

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
