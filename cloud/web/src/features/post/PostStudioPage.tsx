import React, { useState } from 'react';
import { useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Download, Film, Music, Play, ShieldCheck, Upload } from 'lucide-react';
import { api } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

export function PostStudioPage() {
  const { projectId } = useParams();
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);
  const setTaskDrawerOpen = useUIStore((s) => s.setTaskDrawerOpen);

  const [purpose, setPurpose] = useState<'preview' | 'public_release'>('preview');
  const [musicId, setMusicId] = useState('');
  const [newTrack, setNewTrack] = useState({ title: '', artist: '', licenseName: 'CC-BY 4.0', licenseVerified: false, loopable: true });

  const projQ = useQuery({
    queryKey: ['project', projectId],
    queryFn: () => api.getProject(projectId!),
    enabled: Boolean(projectId),
  });
  const musicQ = useQuery({
    queryKey: ['music'],
    queryFn: () => api.listMusic(),
  });

  const assembleMut = useMutation({
    mutationFn: (episodeId: string) =>
      api.assembleEpisode(episodeId, {
        purpose,
        musicTrackId: musicId || undefined,
      }),
    onSuccess: () => {
      pushToast('success', '成片合成任务已入队（自动统一分辨率、混音、-14 LUFS 两遍响度与解码校验）');
      setTaskDrawerOpen(true);
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const uploadMusicMut = useMutation({
    mutationFn: async (file: File) => {
      const up = await api.uploadMedia(file);
      return api.createMusic({
        title: newTrack.title || file.name,
        artist: newTrack.artist,
        mediaId: up.id,
        durationSec: up.durationSec || 0,
        loopable: newTrack.loopable,
        licenseName: newTrack.licenseName,
        licenseVerified: newTrack.licenseVerified,
      });
    },
    onSuccess: () => {
      pushToast('success', '配乐已上传至云端曲库');
      setNewTrack({ title: '', artist: '', licenseName: 'CC-BY 4.0', licenseVerified: false, loopable: true });
      qc.invalidateQueries({ queryKey: ['music'] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const data = projQ.data;
  if (!data) return <div className="p-8 text-sm text-zinc-400">正在加载后期与成片交付台…</div>;

  const ep = data.episodes[0];
  const approvedClips = data.clips.filter((c) => c.finalStatus === 'approved');
  const totalSec = approvedClips.reduce((s, c) => s + c.durationSec, 0);
  const musicTracks = musicQ.data?.items || [];

  return (
    <div className="max-w-7xl w-full mx-auto px-6 py-6 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-bold text-zinc-100">后期时间线与合规交付台</h1>
          <p className="text-xs text-zinc-400 mt-0.5">
            多轨预览、版权曲库核验、FFmpeg 两遍 -14 LUFS 响度标准化、AIGC 元数据标识与完整解码校验。
          </p>
        </div>
      </div>

      {/* Visual Multi-track Timeline Overview */}
      <div className="rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-2">
            <Film className="w-4 h-4 text-indigo-400" />
            <h2 className="text-sm font-semibold text-zinc-100">
              {ep ? `${ep.code} · ${ep.title}` : '剧集时间线'}（已定稿 {approvedClips.length} / {data.clips.length} 段 · 共 {totalSec}s）
            </h2>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs">
            <select
              value={purpose}
              onChange={(e) => setPurpose(e.target.value as 'preview' | 'public_release')}
              className="rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-1.5 text-zinc-100"
            >
              <option value="preview">内部预览导出 (preview)</option>
              <option value="public_release">公开发布交付 (强制 AIGC + 配乐授权校验)</option>
            </select>
            <select
              value={musicId}
              onChange={(e) => setMusicId(e.target.value)}
              className="rounded-lg bg-zinc-950 border border-zinc-700 px-3 py-1.5 text-zinc-100"
            >
              <option value="">不叠加配乐（仅保留片段原声）</option>
              {musicTracks.map((m) => (
                <option key={String(m.id)} value={String(m.id)}>
                  {String(m.title)} {m.licenseVerified ? '✓已核验授权' : '(未核验授权)'}
                </option>
              ))}
            </select>
            {ep && (
              <>
                <a
                  href={api.exportEpisodeBundleUrl(ep.id)}
                  download
                  className="px-4 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white font-medium flex items-center gap-1.5"
                  title="打包下载每段选定 Take 的 MP4 + manifest.json + timeline_notes.md，直接拖入剪映 / PR 精剪"
                >
                  <Download className="w-3.5 h-3.5" />
                  导出剪映/PR素材包 (.zip)
                </a>
                <button
                  onClick={() => assembleMut.mutate(ep.id)}
                  disabled={approvedClips.length === 0 || assembleMut.isPending}
                  className="px-4 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-white font-medium flex items-center gap-1.5"
                >
                  <Play className="w-3.5 h-3.5" />
                  粗剪合成 MP4
                </button>
              </>
            )}
          </div>
        </div>

        {/* Track strip + Selected Take Cut Sheet */}
        <div className="rounded-xl bg-zinc-950 border border-zinc-800 p-4 space-y-3 overflow-x-auto">
          <div className="text-[11px] font-mono text-zinc-500">V1 选片时间轨（支持直接打包进剪映/PR，或一键内置 -14 LUFS 粗剪预览）</div>
          <div className="flex gap-1.5 min-w-max">
            {data.clips.map((c) => {
              const selTake = c.takes?.find((t) => t.id === c.selectedTakeId || t.status === 'selected');
              const hasVid = Boolean(selTake?.videoUrl || c.finalVideoUrl);
              return (
                <div
                  key={c.id}
                  style={{ width: `${Math.max(108, c.durationSec * 15)}px` }}
                  className={`rounded-lg border px-2.5 py-2 text-[11px] ${
                    hasVid
                      ? 'bg-indigo-600/20 border-indigo-500/50 text-indigo-100'
                      : 'bg-zinc-900 border-zinc-800 text-zinc-500 border-dashed'
                  }`}
                >
                  <div className="font-mono font-semibold truncate">{c.code.split('/').pop()}</div>
                  <div className="text-[10px] opacity-80 font-mono">
                    {c.durationSec}s · {(c.genMode || 'r2v').toUpperCase()} {selTake ? `· a${selTake.attemptNo}` : ''}
                  </div>
                </div>
              );
            })}
          </div>
          <div className="text-[11px] font-mono text-zinc-500">A1 粗剪音频目标：48kHz Stereo · -14 LUFS · True Peak ≤ -1 dBTP</div>
        </div>
      </div>

      {/* Renders & Cloud Music Library */}
      <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
        <div className="lg:col-span-7 rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-4">
          <h2 className="text-sm font-semibold text-zinc-100 flex items-center gap-2">
            <ShieldCheck className="w-4 h-4 text-emerald-400" />
            成片与技术验收报告 ({data.renders.length})
          </h2>
          {data.renders.length === 0 ? (
            <p className="text-xs text-zinc-500 py-8 text-center">尚无合成成片。确保片段审核通过后点击上方「合成成片 MP4」。</p>
          ) : (
            data.renders.map((r) => (
              <div key={r.id} className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4 space-y-3 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <span className="font-mono font-semibold text-zinc-100">{r.episodeCode}</span>
                    <span className="px-2 py-0.5 rounded bg-zinc-800 text-zinc-300">{r.purpose}</span>
                    {r.deliveryCheckPassed && (
                      <span className="px-2 py-0.5 rounded bg-emerald-500/20 text-emerald-300 flex items-center gap-1">
                        <CheckCircle2 className="w-3 h-3" /> 完整解码通过
                      </span>
                    )}
                    {r.aigcLabeled && <span className="px-2 py-0.5 rounded bg-indigo-500/20 text-indigo-300">AIGC 标识</span>}
                  </div>
                  <span className="text-zinc-500">{new Date(r.createdAt).toLocaleString('zh-CN')}</span>
                </div>
                <div className="flex gap-4 font-mono text-[11px] text-zinc-400">
                  <span>时长：{r.actualDurationSec?.toFixed(2) ?? '—'}s</span>
                  <span>实测响度：{r.measuredLufs?.toFixed(2) ?? '—'} LUFS</span>
                  <span>真峰值：{r.measuredTruePeak?.toFixed(2) ?? '—'} dBTP</span>
                </div>
                {r.videoUrl && <video src={r.videoUrl} controls className="w-full rounded-xl max-h-80 bg-black" />}
              </div>
            ))
          )}
        </div>

        <div className="lg:col-span-5 rounded-2xl border border-zinc-800 bg-zinc-900/70 p-5 space-y-4 text-xs">
          <h2 className="text-sm font-semibold text-zinc-100 flex items-center gap-2">
            <Music className="w-4 h-4 text-indigo-400" />
            云端授权曲库 ({musicTracks.length})
          </h2>

          <div className="rounded-xl border border-zinc-800 bg-zinc-950/60 p-3.5 space-y-2.5">
            <input
              value={newTrack.title}
              onChange={(e) => setNewTrack({ ...newTrack, title: e.target.value })}
              placeholder="曲目名称"
              className="w-full rounded-lg bg-zinc-900 border border-zinc-700 px-3 py-1.5 text-zinc-100"
            />
            <div className="grid grid-cols-2 gap-2">
              <input
                value={newTrack.artist}
                onChange={(e) => setNewTrack({ ...newTrack, artist: e.target.value })}
                placeholder="作者 / 来源"
                className="rounded-lg bg-zinc-900 border border-zinc-700 px-3 py-1.5 text-zinc-100"
              />
              <input
                value={newTrack.licenseName}
                onChange={(e) => setNewTrack({ ...newTrack, licenseName: e.target.value })}
                placeholder="许可协议如 CC-BY 4.0"
                className="rounded-lg bg-zinc-900 border border-zinc-700 px-3 py-1.5 text-zinc-100"
              />
            </div>
            <label className="flex items-center gap-2 text-zinc-300">
              <input
                type="checkbox"
                checked={newTrack.licenseVerified}
                onChange={(e) => setNewTrack({ ...newTrack, licenseVerified: e.target.checked })}
                className="accent-indigo-500"
              />
              已人工核实公开发布商用许可证据
            </label>
            <label className="w-full py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium flex items-center justify-center gap-1.5 cursor-pointer">
              <Upload className="w-3.5 h-3.5" />
              上传音频文件入库
              <input
                type="file"
                accept="audio/*"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) uploadMusicMut.mutate(f);
                }}
              />
            </label>
          </div>

          <div className="space-y-2">
            {musicTracks.map((m) => (
              <div key={String(m.id)} className="rounded-xl border border-zinc-800 bg-zinc-950/60 p-3 space-y-2">
                <div className="flex justify-between items-center">
                  <span className="font-medium text-zinc-100">{String(m.title)}</span>
                  <span className={m.licenseVerified ? 'text-emerald-400' : 'text-amber-400'}>
                    {m.licenseVerified ? '已验证授权' : '仅内部预览'}
                  </span>
                </div>
                <audio src={String(m.audioUrl)} controls className="w-full h-8" />
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
