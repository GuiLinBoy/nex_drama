import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AlertTriangle, Plus, RefreshCw, X, Ban, DollarSign } from 'lucide-react';
import { api } from '../api/client';
import { useUIStore } from '../stores/uiStore';

const STATUS_BADGE: Record<string, string> = {
  queued: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
  submitting: 'bg-sky-500/15 text-sky-300 border-sky-500/30',
  running: 'bg-indigo-500/20 text-indigo-300 border-indigo-500/30',
  verifying: 'bg-violet-500/20 text-violet-300 border-violet-500/30',
  succeeded: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  failed: 'bg-red-500/15 text-red-300 border-red-500/30',
  blocked: 'bg-red-500/15 text-red-300 border-red-500/30',
  cancelled: 'bg-zinc-700/40 text-zinc-400 border-zinc-600/30',
  unknown: 'bg-amber-500/20 text-amber-300 border-amber-500/40',
};

export function TaskDrawer({ projectId, onClose }: { projectId: string; onClose: () => void }) {
  const qc = useQueryClient();
  const pushToast = useUIStore((s) => s.pushToast);
  const [tab, setTab] = useState<'tasks' | 'budgets' | 'ledger'>('tasks');
  const [newBatch, setNewBatch] = useState({ name: '', kind: 'video', limitAmount: 500 });

  const tasksQ = useQuery({ queryKey: ['tasks', projectId], queryFn: () => api.listTasks(projectId), refetchInterval: 6000 });
  const projQ = useQuery({ queryKey: ['project', projectId], queryFn: () => api.getProject(projectId) });
  const ledgerQ = useQuery({ queryKey: ['ledger', projectId], queryFn: () => api.listLedger(projectId), enabled: tab === 'ledger' });

  const reconcileMut = useMutation({
    mutationFn: (id: string) => api.reconcileTask(id),
    onSuccess: (res) => {
      pushToast('info', `平台对账结果：${JSON.stringify(res)}`);
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const cancelMut = useMutation({
    mutationFn: (id: string) => api.cancelTask(id),
    onSuccess: () => {
      pushToast('success', '排队任务已取消并退回预占额度');
      qc.invalidateQueries({ queryKey: ['tasks', projectId] });
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const addBatchMut = useMutation({
    mutationFn: () => api.createBudget(projectId, newBatch),
    onSuccess: () => {
      pushToast('success', '预算批次已创建');
      setNewBatch({ name: '', kind: 'video', limitAmount: 500 });
      qc.invalidateQueries({ queryKey: ['project', projectId] });
    },
    onError: (e: Error) => pushToast('error', e.message),
  });

  const budgets = projQ.data?.budgets || [];
  const tasks = tasksQ.data?.items || [];

  return (
    <div className="fixed inset-0 z-40 flex justify-end bg-black/50 backdrop-blur-[2px]">
      <div className="w-full max-w-xl bg-zinc-900 border-l border-zinc-800 h-full flex flex-col shadow-2xl">
        <div className="h-14 px-5 border-b border-zinc-800 flex items-center justify-between">
          <div>
            <h2 className="text-sm font-semibold text-zinc-100">异步任务中心与预算账本</h2>
            <p className="text-[11px] text-zinc-400">PostgreSQL + River 事务化调度 · unknown 严禁自动重发</p>
          </div>
          <button onClick={onClose} className="p-1.5 rounded-lg text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="px-5 pt-3 flex gap-2 border-b border-zinc-800 pb-3">
          {(['tasks', 'budgets', 'ledger'] as const).map((k) => (
            <button
              key={k}
              onClick={() => setTab(k)}
              className={`px-3 py-1.5 rounded-lg text-xs font-medium transition ${
                tab === k ? 'bg-indigo-600 text-white' : 'bg-zinc-800/70 text-zinc-400 hover:text-zinc-100'
              }`}
            >
              {k === 'tasks' ? `生成任务 (${tasks.length})` : k === 'budgets' ? `预算批次 (${budgets.length})` : '不可变账本'}
            </button>
          ))}
        </div>

        <div className="flex-1 overflow-y-auto p-5 space-y-3">
          {tab === 'tasks' &&
            (tasks.length === 0 ? (
              <p className="text-sm text-zinc-500 text-center py-12">暂无异步任务。在分镜、资产或后期台触发生成后会实时出现在这里。</p>
            ) : (
              tasks.map((t) => (
                <div key={t.id} className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-3.5 space-y-2">
                  <div className="flex items-center justify-between gap-2">
                    <div className="min-w-0">
                      <span className="text-xs font-mono text-indigo-400 mr-2">{t.taskType}</span>
                      <span className="text-xs font-medium text-zinc-100">{t.targetCode || t.targetType}</span>
                    </div>
                    <span className={`text-[11px] px-2 py-0.5 rounded-md border font-medium ${STATUS_BADGE[t.status] || 'bg-zinc-800 text-zinc-300'}`}>
                      {t.status}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-3 text-[11px] text-zinc-400">
                    {t.model && <span>模型：{t.model}</span>}
                    {t.estimatePoints > 0 && <span>预占：{t.estimatePoints} 积分</span>}
                    {t.actualPoints != null && <span>实结：{t.actualPoints} 积分</span>}
                    {t.estimateImages > 0 && <span>图片：{t.estimateImages} 张</span>}
                    <span>计费：{t.billingStatus}</span>
                    {t.elapsedMinutes != null && (
                      <span className={t.over60Min ? 'text-amber-400 font-semibold flex items-center gap-1' : ''}>
                        {t.over60Min && <AlertTriangle className="w-3 h-3" />}
                        已等待 {t.elapsedMinutes.toFixed(1)} 分钟
                      </span>
                    )}
                  </div>
                  {t.errorMessage && (
                    <div className="text-xs text-red-300 bg-red-950/50 border border-red-800/40 rounded-lg p-2">
                      {t.errorMessage}
                    </div>
                  )}
                  <div className="flex items-center gap-2 pt-1">
                    {(t.status === 'unknown' || t.status === 'running') && t.providerTaskId && (
                      <button
                        onClick={() => reconcileMut.mutate(t.id)}
                        disabled={reconcileMut.isPending}
                        className="text-[11px] px-2.5 py-1 rounded-lg bg-amber-500/15 hover:bg-amber-500/25 text-amber-300 border border-amber-500/30 flex items-center gap-1"
                      >
                        <RefreshCw className="w-3 h-3" />
                        手动向平台核对状态
                      </button>
                    )}
                    {t.status === 'queued' && (
                      <button
                        onClick={() => cancelMut.mutate(t.id)}
                        disabled={cancelMut.isPending}
                        className="text-[11px] px-2.5 py-1 rounded-lg bg-zinc-800 hover:bg-zinc-700 text-zinc-300 flex items-center gap-1"
                      >
                        <Ban className="w-3 h-3" />
                        取消排队
                      </button>
                    )}
                  </div>
                </div>
              ))
            ))}

          {tab === 'budgets' && (
            <div className="space-y-4">
              {budgets.map((b) => {
                const pct = b.limitAmount > 0 ? Math.min(100, (b.usedAmount / b.limitAmount) * 100) : 0;
                const pendingCnt = Object.keys(b.pendingSettlements || {}).length;
                return (
                  <div key={b.id} className="rounded-xl border border-zinc-800 bg-zinc-950/70 p-4 space-y-2">
                    <div className="flex justify-between items-center">
                      <span className="text-sm font-medium text-zinc-100">{b.name}</span>
                      <span className="text-xs font-mono text-zinc-400">
                        {b.usedAmount} / {b.limitAmount} {b.unit === 'images' ? '张' : '积分'}
                      </span>
                    </div>
                    <div className="h-2 rounded-full bg-zinc-800 overflow-hidden">
                      <div className="h-full bg-indigo-500 rounded-full" style={{ width: `${pct}%` }} />
                    </div>
                    {pendingCnt > 0 && (
                      <p className="text-xs text-amber-400">存在 {pendingCnt} 笔超额待核对结算，该批次新提交已自动锁定。</p>
                    )}
                  </div>
                );
              })}

              <div className="rounded-xl border border-zinc-800 bg-zinc-950/40 p-4 space-y-3">
                <div className="text-xs font-semibold text-zinc-300 flex items-center gap-1.5">
                  <DollarSign className="w-3.5 h-3.5 text-indigo-400" />
                  新增预算批次
                </div>
                <div className="grid grid-cols-3 gap-2">
                  <input
                    value={newBatch.name}
                    onChange={(e) => setNewBatch({ ...newBatch, name: e.target.value })}
                    placeholder="批次名如 EP002-视频"
                    className="col-span-3 sm:col-span-1 rounded-lg bg-zinc-900 border border-zinc-700 px-3 py-1.5 text-xs text-zinc-100"
                  />
                  <select
                    value={newBatch.kind}
                    onChange={(e) => setNewBatch({ ...newBatch, kind: e.target.value })}
                    className="rounded-lg bg-zinc-900 border border-zinc-700 px-2.5 py-1.5 text-xs text-zinc-100"
                  >
                    <option value="video">视频（积分）</option>
                    <option value="image">生图（张数）</option>
                    <option value="speech">旁白（积分）</option>
                  </select>
                  <input
                    type="number"
                    value={newBatch.limitAmount}
                    onChange={(e) => setNewBatch({ ...newBatch, limitAmount: Number(e.target.value) })}
                    className="rounded-lg bg-zinc-900 border border-zinc-700 px-3 py-1.5 text-xs text-zinc-100"
                  />
                </div>
                <button
                  onClick={() => addBatchMut.mutate()}
                  disabled={!newBatch.name.trim() || addBatchMut.isPending}
                  className="px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-xs text-white font-medium flex items-center gap-1"
                >
                  <Plus className="w-3.5 h-3.5" />
                  创建预算批次
                </button>
              </div>
            </div>
          )}

          {tab === 'ledger' && (
            <div className="space-y-2">
              <p className="text-xs text-amber-300/90 bg-amber-500/10 border border-amber-500/25 rounded-lg p-2.5">
                账本记录 charge / settle / refund 独立事件（按 operation_id 幂等去重），请勿将所有事件直接相加。
              </p>
              {(ledgerQ.data?.items || []).map((row) => (
                <div key={String(row.id)} className="rounded-lg border border-zinc-800 bg-zinc-950/60 px-3 py-2 text-xs flex justify-between items-center">
                  <div>
                    <span className="font-mono text-indigo-400 mr-2">{String(row.eventType)}</span>
                    <span className="text-zinc-200">{String(row.batchName || row.providerDriver)}</span>
                    <div className="text-[11px] text-zinc-500">{new Date(String(row.createdAt)).toLocaleString('zh-CN')}</div>
                  </div>
                  <div className="font-mono text-zinc-200">
                    {Number(row.imagesDelta) !== 0 ? `${row.imagesDelta} 张` : `${row.pointsDelta} 积分`}
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
