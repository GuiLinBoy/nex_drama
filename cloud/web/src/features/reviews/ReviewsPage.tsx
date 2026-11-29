import React, { useState } from 'react';
import { useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Clock, Maximize2, MessageSquare, PauseCircle, RotateCcw } from 'lucide-react';
import { api, ReviewItem } from '../../api/client';
import { useUIStore } from '../../stores/uiStore';

const STAGES = ['例外', '方案与预算', '分镜/图提示词', '图片与音色', '视频提示词', '视频片段', '成片'];

export function ReviewsPage() {
  const { projectId } = useParams();
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);

  const [picked, setPicked] = useState<Record<string, ReviewItem>>({});
  const [note, setNote] = useState('');
  const [tab, setTab] = useState<'pending' | 'all' | 'history'>('pending');
  const [zoomImg, setZoomImg] = useState<string | null>(null);

  const projQ = useQuery({
    queryKey: ['project', projectId],
    queryFn: () => api.getProject(projectId!),
    enabled: Boolean(projectId),
  });

  const decideMut = useMutation({
    mutationFn: (action: string) =>
      api.decideReviews(projectId!, {
        requestId: crypto.randomUUID(),
        action,
        note,
        items: Object.values(picked).map((i) => ({ id: i.id, fingerprint: i.fingerprint })),
      }),
    onSuccess: (res, action) => {
      pushToast('success', `已保存 ${res.count} 项审核决定（${action}），并写入不可变哈希链`);
      setPicked({});
      setNote('');
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const data = projQ.data;
  if (!data) return <div className="p-8 text-sm text-zinc-400">正在加载导演审核台…</div>;

  const items = data.reviews.items;
  const visible = items.filter((i) => tab === 'all' || i.status !== 'approved');
  const selectedList = Object.values(picked);

  const toggle = (item: ReviewItem) => {
    setPicked((prev) => {
      const next = { ...prev };
      if (next[item.id]) delete next[item.id];
      else next[item.id] = item;
      return next;
    });
  };

  return (
    <div className="max-w-7xl w-full mx-auto px-6 py-6 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-bold text-zinc-100">导演审核与采用台</h1>
          <p className="text-xs text-zinc-400 mt-0.5">
            每次批量审核均绑定 SHA-256 版本指纹写入 PostgreSQL 哈希链，通过后同步采用素材或片段。
          </p>
        </div>
        <div className="inline-flex rounded-xl bg-zinc-900 border border-zinc-800 p-1 gap-1 text-xs">
          {([
            ['pending', `待处理 (${items.filter((i) => i.status !== 'approved').length})`],
            ['all', `全部 (${items.length})`],
            ['history', `审核哈希链 (${data.reviews.history.length})`],
          ] as const).map(([k, label]) => (
            <button
              key={k}
              onClick={() => setTab(k)}
              className={`px-3 py-1.5 rounded-lg font-medium ${tab === k ? 'bg-indigo-600 text-white' : 'text-zinc-400'}`}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      {tab === 'history' ? (
        <div className="space-y-2.5">
          {data.reviews.history.map((h) => (
            <div key={h.id} className="rounded-xl border border-zinc-800 bg-zinc-900/60 p-4 text-xs flex justify-between items-start gap-4">
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-indigo-400">#{h.seqNo}</span>
                  <span className="font-semibold text-zinc-100">{h.title}</span>
                  <span className="px-2 py-0.5 rounded bg-zinc-800 text-zinc-300">{h.action}</span>
                </div>
                <p className="text-zinc-300">{h.note || '无附加意见'}</p>
              </div>
              <span className="text-zinc-500 shrink-0">{new Date(h.createdAt).toLocaleString('zh-CN')}</span>
            </div>
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 lg:grid-cols-12 gap-6">
          <div className="lg:col-span-7 space-y-3">
            {visible.length === 0 ? (
              <div className="rounded-2xl border border-dashed border-zinc-800 p-12 text-center text-xs text-zinc-500">
                当前没有待处理送审项。生成参考图、音色模板、视频片段或成片后将自动进入审核队列。
              </div>
            ) : (
              visible.map((item) => {
                const mediaId = typeof item.payload?.mediaId === 'string' ? item.payload.mediaId : '';
                const sheetMediaId = typeof item.payload?.sheetMediaId === 'string' ? item.payload.sheetMediaId : '';
                const autoPass = item.payload?.autoPass;
                const isSelected = Boolean(picked[item.id]);
                return (
                  <div
                    key={item.id}
                    className={`rounded-2xl border p-4 space-y-3 transition ${
                      isSelected ? 'border-indigo-500 bg-indigo-500/10' : 'border-zinc-800 bg-zinc-900/70'
                    }`}
                  >
                    <div className="flex items-start gap-3">
                      <input
                        type="checkbox"
                        checked={isSelected}
                        onChange={() => toggle(item)}
                        className="mt-1 accent-indigo-500 w-4 h-4"
                      />
                      <div className="flex-1 min-w-0 space-y-1">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <h3 className="text-sm font-semibold text-zinc-100">{item.title}</h3>
                          <div className="flex items-center gap-1.5">
                            {autoPass === true && (
                              <span className="text-[10px] px-2 py-0.5 rounded bg-emerald-500/20 text-emerald-300">自动自检通过</span>
                            )}
                            {autoPass === false && (
                              <span className="text-[10px] px-2 py-0.5 rounded bg-amber-500/20 text-amber-300">自检有提醒</span>
                            )}
                            <span className="text-[10px] font-mono px-2 py-0.5 rounded bg-zinc-800 text-zinc-300">
                              {STAGES[item.stage] || item.kind} · {item.status}
                            </span>
                          </div>
                        </div>
                        <p className="text-xs text-zinc-400">{item.summary}</p>
                        <div className="text-[10px] font-mono text-zinc-500">SHA: {item.fingerprint.slice(0, 16)}</div>
                      </div>
                    </div>

                    {sheetMediaId && (
                      <div className="relative rounded-xl overflow-hidden border border-zinc-800 bg-black">
                        <img
                          src={`/api/v1/media/${sheetMediaId}`}
                          alt="4×2 抽帧大拼板"
                          onClick={() => setZoomImg(`/api/v1/media/${sheetMediaId}`)}
                          className="w-full max-h-56 object-contain cursor-zoom-in"
                        />
                        <button
                          onClick={() => setZoomImg(`/api/v1/media/${sheetMediaId}`)}
                          className="absolute bottom-2 right-2 px-2 py-1 rounded bg-black/80 text-[10px] text-zinc-200 flex items-center gap-1"
                        >
                          <Maximize2 className="w-3 h-3" />
                          放大 4×2 抽帧拼板
                        </button>
                      </div>
                    )}
                    {mediaId && item.kind === 'image' && (
                      <img src={`/api/v1/media/${mediaId}`} alt={item.title} className="w-full max-h-64 object-contain rounded-xl bg-black" />
                    )}
                    {mediaId && (item.kind === 'video' || item.kind === 'final') && (
                      <video src={`/api/v1/media/${mediaId}`} controls className="w-full max-h-64 rounded-xl bg-black" />
                    )}
                    {mediaId && item.kind === 'audio' && (
                      <audio src={`/api/v1/media/${mediaId}`} controls className="w-full" />
                    )}
                  </div>
                );
              })
            )}
          </div>

          <div className="lg:col-span-5">
            <div className="sticky top-20 rounded-2xl border border-zinc-800 bg-zinc-900/90 p-5 space-y-4 text-xs">
              <div className="flex items-center justify-between">
                <h2 className="text-sm font-semibold text-zinc-100">批量审核决定（已选 {selectedList.length} 项）</h2>
                {selectedList.length > 0 && (
                  <button onClick={() => setPicked({})} className="text-zinc-400 hover:text-zinc-200">
                    清空勾选
                  </button>
                )}
              </div>

              <label className="block space-y-1.5">
                <span className="text-zinc-400">审核意见 / 返工说明（要求修改或补充意见时必填）</span>
                <textarea
                  rows={4}
                  value={note}
                  onChange={(e) => setNote(e.target.value)}
                  placeholder="写明需要修改的构图、口型、音色或节奏问题…"
                  className="w-full rounded-xl bg-zinc-950 border border-zinc-700 p-3 text-zinc-100"
                />
              </label>

              <div className="grid grid-cols-2 gap-2">
                <button
                  onClick={() => decideMut.mutate('approve')}
                  disabled={!selectedList.length || decideMut.isPending}
                  className="col-span-2 py-2.5 rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 text-white font-medium flex items-center justify-center gap-1.5"
                >
                  <CheckCircle2 className="w-4 h-4" />
                  通过并采用所选内容
                </button>
                <button
                  onClick={() => decideMut.mutate('request_changes')}
                  disabled={!selectedList.length || !note.trim() || decideMut.isPending}
                  className="py-2 rounded-xl bg-red-600/20 hover:bg-red-600/30 border border-red-500/40 disabled:opacity-40 text-red-300 font-medium flex items-center justify-center gap-1"
                >
                  <MessageSquare className="w-3.5 h-3.5" />
                  要求修改
                </button>
                <button
                  onClick={() => decideMut.mutate('defer')}
                  disabled={!selectedList.length || decideMut.isPending}
                  className="py-2 rounded-xl bg-zinc-800 hover:bg-zinc-700 disabled:opacity-40 text-zinc-200 flex items-center justify-center gap-1"
                >
                  <PauseCircle className="w-3.5 h-3.5" />
                  暂缓
                </button>
                <button
                  onClick={() => decideMut.mutate('resume')}
                  disabled={!selectedList.length || decideMut.isPending}
                  className="col-span-2 py-2 rounded-xl bg-zinc-800 hover:bg-zinc-700 disabled:opacity-40 text-zinc-300 flex items-center justify-center gap-1"
                >
                  <RotateCcw className="w-3.5 h-3.5" />
                  取消暂缓，恢复待确认
                </button>
              </div>
              <p className="text-[11px] text-zinc-500 flex items-center gap-1.5">
                <Clock className="w-3.5 h-3.5" />
                每条审核决定按项目顺序链式哈希持久化，不可篡改。
              </p>
            </div>
          </div>
        </div>
      )}
      {zoomImg && (
        <div onClick={() => setZoomImg(null)} className="fixed inset-0 z-50 bg-black/90 flex items-center justify-center p-6 cursor-zoom-out">
          <img src={zoomImg} alt="4×2 抽帧大拼板" className="max-w-full max-h-full rounded-xl shadow-2xl" />
        </div>
      )}
    </div>
  );
}
