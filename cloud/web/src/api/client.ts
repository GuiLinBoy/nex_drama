export interface AuthSession {
  authenticated: boolean;
  loginUrl: string;
  logoutUrl: string;
  devBypass?: boolean;
  error?: string;
  csrfToken?: string;
  user?: {
    userId: string;
    handle?: string;
    displayName: string;
    role: string;
  };
}

export interface ProviderProfile {
  id: string;
  category: 'llm' | 'image' | 'video' | 'tts' | 'asr' | 'render';
  driver: string;
  name: string;
  baseUrl: string;
  hasApiKey: boolean;
  apiKeyMask: string;
  defaultModel: string;
  config: Record<string, unknown>;
  isDefault: boolean;
  enabled: boolean;
  updatedAt: string;
}

export interface ProjectSummary {
  id: string;
  title: string;
  description: string;
  genre: string;
  mode: 'short' | 'series';
  ratio: string;
  targetDurationSec: number;
  workflowMode: 'strict' | 'streamlined' | 'auto';
  libraryStatus: 'in_progress' | 'completed' | 'archived';
  videoResolution: string;
  coverUrl?: string;
  updatedAt: string;
  counts: {
    assets: number;
    assetsApproved: number;
    clips: number;
    clipsApproved: number;
    activeTasks: number;
    pendingReviews: number;
  };
}

export interface AssetVersion {
  id: string;
  versionNo: number;
  label: string;
  operation: 'generate' | 'edit' | 'upload' | 'sheet';
  promptText: string;
  baseMediaId?: string | null;
  mediaId: string;
  imageUrl: string;
  providerName: string;
  modelName: string;
  sizeLabel: string;
  status: 'candidate' | 'selected' | 'rejected';
  note: string;
  createdAt: string;
}

export interface AssetItem {
  id: string;
  code: string;
  assetType: 'character' | 'scene' | 'prop';
  name: string;
  parentAssetId?: string | null;
  relation: string;
  detailText: string;
  visualSummary: string;
  voiceDesc: string;
  promptText: string;
  sheetPromptText: string;
  imageMediaId?: string | null;
  sheetMediaId?: string | null;
  imageUrl?: string;
  sheetUrl?: string;
  status: 'planned' | 'generated' | 'approved' | 'failed';
  width?: number;
  height?: number;
  versions?: AssetVersion[];
  updatedAt: string;
}

export interface ShotEntry {
  start: number;
  end: number;
  visual: string;
  dialogue?: string;
}

export interface NarrationEntry {
  id: string;
  start: number;
  reserved: number;
  text: string;
  audioMediaId?: string;
  narration_duration?: number;
}

export interface SelfCheckReport {
  probe?: { width: number; height: number; duration: number; audioCodec?: string };
  blackRanges?: Array<[number, number]>;
  freezeStarts?: number[];
  loudnessLufs?: number;
  truePeakDbfs?: number;
  firstFrameSsim?: number;
  sheetTimes?: number[];
  autoIssues?: string[];
  autoPass?: boolean;
}

export interface ClipTake {
  id: string;
  taskId?: string | null;
  attemptNo: number;
  runTag: string;
  genMode: 'r2v' | 'i2v' | 'flf';
  seed: number;
  steps: number;
  useLora: boolean;
  resolution: string;
  durationSec: number;
  mediaId?: string | null;
  videoUrl?: string;
  endingFrameId?: string | null;
  endingFrameUrl?: string;
  sheetMediaId?: string | null;
  sheetUrl?: string;
  check?: SelfCheckReport;
  autoPass?: boolean | null;
  status: 'queued' | 'running' | 'done' | 'selected' | 'rejected' | 'cancelled' | 'error';
  genSeconds?: number | null;
  providerDriver: string;
  providerTaskId: string;
  errorMessage: string;
  note: string;
  createdAt: string;
}

export interface LessonItem {
  id: string;
  code: string;
  category: 'video' | 'image' | 'post' | 'storyboard' | 'continuity';
  symptom: string;
  cause: string;
  remedy: string;
  evidence: string;
  status: 'pending_verify' | 'observed' | 'confirmed' | 'rule' | 'invalid';
  hitCount: number;
  sourceProjectId?: string | null;
  enabled: boolean;
  createdBy: string;
  updatedAt: string;
}

export interface ClipItem {
  id: string;
  episodeId: string;
  episodeCode: string;
  code: string;
  sortOrder: number;
  durationSec: number;
  sourceStory: string;
  continueFromClipId?: string | null;
  continuityReason: string;
  shots: ShotEntry[];
  narration: NarrationEntry[];
  promptText: string;
  needsDraft: boolean;
  draftStatus: 'planned' | 'generated' | 'approved' | 'failed';
  finalStatus: 'planned' | 'generated' | 'approved' | 'failed';
  genMode: 'r2v' | 'i2v' | 'flf';
  firstFrameMediaId?: string | null;
  firstFrameUrl?: string;
  lastFrameMediaId?: string | null;
  lastFrameUrl?: string;
  parentClipId?: string | null;
  selectedTakeId?: string | null;
  samplingSteps: number;
  useLora: boolean;
  draftVideoUrl?: string;
  finalVideoUrl?: string;
  finalEndingFrameUrl?: string;
  assets: Array<{
    assetId: string;
    role: string;
    code: string;
    name: string;
    assetType: string;
    imageUrl?: string;
  }>;
  takes?: ClipTake[];
  updatedAt: string;
}

export interface VoiceItem {
  id: string;
  characterCode: string;
  displayName: string;
  sourceClipId?: string;
  sourceClipCode: string;
  startSec: number;
  endSec: number;
  sampleText: string;
  audioUrl?: string;
  status: string;
}

export interface VoiceCloseoutAudit {
  characters: Array<{
    characterCode: string;
    name: string;
    sourceClipId: string;
    sourceClip: string;
    state: 'extract' | 'confirm' | 'adopt' | 'complete';
    action: string;
    complete: boolean;
  }>;
  pending: number;
  complete: number;
  errors: string[];
}

export interface ReviewItem {
  id: string;
  reviewKey: string;
  stage: number;
  kind: string;
  subjectType: string;
  subjectId?: string;
  subjectCode: string;
  title: string;
  summary: string;
  payload: Record<string, unknown>;
  fingerprint: string;
  status: string;
  updatedAt: string;
}

export interface BudgetBatch {
  id: string;
  name: string;
  kind: 'video' | 'image' | 'speech';
  unit: 'points' | 'images';
  limitAmount: number;
  usedAmount: number;
  pendingSettlements: Record<string, number>;
}

export interface TaskItem {
  id: string;
  taskType: string;
  targetType: string;
  targetId?: string;
  targetCode: string;
  providerDriver: string;
  providerTaskId: string;
  model: string;
  status: string;
  active: boolean;
  estimatePoints: number;
  actualPoints?: number;
  estimateImages: number;
  billingStatus: string;
  errorMessage: string;
  result?: Record<string, unknown>;
  outputUrl?: string;
  elapsedMinutes?: number;
  over60Min: boolean;
  createdAt: string;
}

export interface PreflightReport {
  passed: boolean;
  estimatePoints: number;
  mode: string;
  compiledPrompt: string;
  labelMapping: Record<string, string>;
  errors: Array<{ group: string; severity: string; message: string }>;
  warnings: Array<{ group: string; severity: string; message: string }>;
  groupStatus: Record<string, string>;
}

export interface ProjectWorkspace {
  project: {
    id: string;
    title: string;
    description: string;
    genre: string;
    mode: 'short' | 'series';
    ratio: string;
    targetDurationSec: number;
    workflowMode: 'strict' | 'streamlined' | 'auto';
    libraryStatus: 'in_progress' | 'completed' | 'archived';
    imageModel: string;
    videoModel: string;
    videoResolution: string;
    videoAudioMode: 'generate' | 'mute';
    useContextIr: boolean;
    narrationVoiceId: string;
    narrationSpeed: number;
    stylePrompt: string;
    conventionsMd: string;
    continuityBible: string;
    visualStyleBible: string;
    complianceRules: string;
    llmProviderId?: string | null;
    imageProviderId?: string | null;
    videoProviderId?: string | null;
    ttsProviderId?: string | null;
    asrProviderId?: string | null;
    postConfig: Record<string, unknown>;
    deliveryIntent: Record<string, unknown>;
  };
  documents: Array<{
    id: string;
    docType: 'source' | 'outline' | 'style_guide';
    title: string;
    contentText: string;
    sha256: string;
    updatedAt: string;
  }>;
  episodes: Array<{
    id: string;
    code: string;
    title: string;
    synopsis: string;
    targetDurationSec: number;
    sortOrder: number;
    status: string;
  }>;
  assets: AssetItem[];
  clips: ClipItem[];
  voices: VoiceItem[];
  voiceAudit: VoiceCloseoutAudit;
  reviews: {
    items: ReviewItem[];
    history: Array<{
      id: string;
      seqNo: number;
      action: string;
      note: string;
      title: string;
      actorUserId: string;
      actorType: string;
      createdAt: string;
    }>;
  };
  budgets: BudgetBatch[];
  renders: Array<{
    id: string;
    episodeId: string;
    episodeCode: string;
    purpose: string;
    videoUrl?: string;
    measuredLufs?: number;
    measuredTruePeak?: number;
    actualDurationSec?: number;
    deliveryCheckPassed: boolean;
    aigcLabeled: boolean;
    createdAt: string;
  }>;
}

let csrfTokenCache = '';

export function setCSRFToken(token?: string) {
  csrfTokenCache = token || '';
}

export async function apiFetch<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers || {});
  const isFormData = init.body instanceof FormData;
  if (!isFormData && init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const method = (init.method || 'GET').toUpperCase();
  if (!['GET', 'HEAD', 'OPTIONS'].includes(method) && csrfTokenCache) {
    headers.set('X-CSRF-Token', csrfTokenCache);
  }
  const resp = await fetch(path, {
    ...init,
    headers,
    credentials: 'same-origin',
  });
  const text = await resp.text();
  let data: unknown = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!resp.ok) {
    const errObj = data as { error?: string };
    throw new Error(errObj?.error || `请求失败 (${resp.status})`);
  }
  return data as T;
}

export const api = {
  getSession: () => apiFetch<AuthSession>('/api/v1/auth/session'),
  getRuntimeSettings: () => apiFetch<Record<string, unknown>>('/api/v1/settings/runtime'),
  updateRuntimeSettings: (body: Record<string, unknown>) =>
    apiFetch<Record<string, unknown>>('/api/v1/settings/runtime', { method: 'PATCH', body: JSON.stringify(body) }),

  listProviders: (category = '') =>
    apiFetch<{ items: ProviderProfile[] }>(`/api/v1/providers${category ? `?category=${category}` : ''}`),
  createProvider: (body: Record<string, unknown>) =>
    apiFetch<ProviderProfile>('/api/v1/providers', { method: 'POST', body: JSON.stringify(body) }),
  updateProvider: (id: string, body: Record<string, unknown>) =>
    apiFetch<{ updated: boolean }>(`/api/v1/providers/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteProvider: (id: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/providers/${id}`, { method: 'DELETE' }),
  testProvider: (id: string) =>
    apiFetch<Record<string, unknown>>(`/api/v1/providers/${id}/test`, { method: 'POST' }),

  listProjects: (status = '', q = '') => {
    const params = new URLSearchParams();
    if (status && status !== 'all') params.set('status', status);
    if (q) params.set('q', q);
    const qs = params.toString();
    return apiFetch<{ items: ProjectSummary[] }>(`/api/v1/projects${qs ? `?${qs}` : ''}`);
  },
  createProject: (body: Record<string, unknown>) =>
    apiFetch<{ id: string; title: string }>('/api/v1/projects', { method: 'POST', body: JSON.stringify(body) }),
  getProject: (id: string) => apiFetch<ProjectWorkspace>(`/api/v1/projects/${id}`),
  updateProject: (id: string, body: Record<string, unknown>) =>
    apiFetch<{ updated: boolean }>(`/api/v1/projects/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteProject: (id: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/projects/${id}`, { method: 'DELETE' }),

  upsertDocument: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ id: string }>(`/api/v1/projects/${projectId}/documents`, { method: 'POST', body: JSON.stringify(body) }),
  aiBreakdown: (projectId: string) =>
    apiFetch<{ taskId: string }>(`/api/v1/projects/${projectId}/ai-breakdown`, { method: 'POST' }),

  createEpisode: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ id: string; code: string }>(`/api/v1/projects/${projectId}/episodes`, { method: 'POST', body: JSON.stringify(body) }),

  createAsset: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ id: string; code: string }>(`/api/v1/projects/${projectId}/assets`, { method: 'POST', body: JSON.stringify(body) }),
  updateAsset: (assetId: string, body: Record<string, unknown>) =>
    apiFetch<{ updated: boolean }>(`/api/v1/assets/${assetId}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteAsset: (assetId: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/assets/${assetId}`, { method: 'DELETE' }),
  generateAssetImage: (assetId: string, body: Record<string, unknown> = {}) =>
    apiFetch<{ taskId: string }>(`/api/v1/assets/${assetId}/generate`, { method: 'POST', body: JSON.stringify(body) }),
  editAssetImage: (assetId: string, body: Record<string, unknown>) =>
    apiFetch<{ taskId: string }>(`/api/v1/assets/${assetId}/edit`, { method: 'POST', body: JSON.stringify(body) }),
  selectAssetVersion: (assetId: string, versionId: string) =>
    apiFetch<{ selected: boolean; versionNo: number }>(`/api/v1/assets/${assetId}/versions/${versionId}/select`, { method: 'POST' }),
  aiPromptAsset: (assetId: string) =>
    apiFetch<{ taskId: string }>(`/api/v1/assets/${assetId}/ai-prompt`, { method: 'POST' }),
  setAssetStatus: (assetId: string, status: string) =>
    apiFetch<{ status: string }>(`/api/v1/assets/${assetId}/status`, { method: 'POST', body: JSON.stringify({ status }) }),

  cutVoice: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ voiceId: string; taskId: string }>(`/api/v1/projects/${projectId}/voices/cut`, { method: 'POST', body: JSON.stringify(body) }),
  setVoiceStatus: (voiceId: string, status: string) =>
    apiFetch<{ status: string }>(`/api/v1/voices/${voiceId}/status`, { method: 'POST', body: JSON.stringify({ status }) }),

  createClip: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ id: string; code: string }>(`/api/v1/projects/${projectId}/clips`, { method: 'POST', body: JSON.stringify(body) }),
  updateClip: (clipId: string, body: Record<string, unknown>) =>
    apiFetch<{ updated: boolean }>(`/api/v1/clips/${clipId}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteClip: (clipId: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/clips/${clipId}`, { method: 'DELETE' }),
  createSubshot: (clipId: string, body: Record<string, unknown>) =>
    apiFetch<{ id: string; code: string }>(`/api/v1/clips/${clipId}/subshot`, { method: 'POST', body: JSON.stringify(body) }),
  generateClipFrame: (clipId: string, body: Record<string, unknown>) =>
    apiFetch<{ taskId: string; slot: string }>(`/api/v1/clips/${clipId}/generate-frame`, { method: 'POST', body: JSON.stringify(body) }),
  clipPreflight: (clipId: string, promptText = '') =>
    apiFetch<PreflightReport>(`/api/v1/clips/${clipId}/preflight`, { method: 'POST', body: JSON.stringify({ promptText }) }),
  aiPromptClip: (clipId: string) =>
    apiFetch<{ taskId: string }>(`/api/v1/clips/${clipId}/ai-prompt`, { method: 'POST' }),
  generateClipVideo: (clipId: string, body: Record<string, unknown> = {}) =>
    apiFetch<{ taskId: string; takeId: string; attemptNo: number; seed: number; estimatePoints: number }>(`/api/v1/clips/${clipId}/generate-video`, { method: 'POST', body: JSON.stringify(body) }),
  selectClipTake: (clipId: string, takeId: string) =>
    apiFetch<{ selected: boolean; attemptNo: number }>(`/api/v1/clips/${clipId}/takes/${takeId}/select`, { method: 'POST' }),
  rejectClipTake: (clipId: string, takeId: string, note = '') =>
    apiFetch<{ rejected: boolean }>(`/api/v1/clips/${clipId}/takes/${takeId}/reject`, { method: 'POST', body: JSON.stringify({ note }) }),
  cancelClipTake: (clipId: string, takeId: string) =>
    apiFetch<{ cancelled: boolean; remoteAction: string }>(`/api/v1/clips/${clipId}/takes/${takeId}/cancel`, { method: 'POST' }),
  recheckClipTake: (clipId: string, takeId: string) =>
    apiFetch<{ check: SelfCheckReport }>(`/api/v1/clips/${clipId}/takes/${takeId}/recheck`, { method: 'POST' }),
  generateClipNarration: (clipId: string) =>
    apiFetch<{ taskId: string }>(`/api/v1/clips/${clipId}/generate-narration`, { method: 'POST' }),
  clipASRCheck: (clipId: string) =>
    apiFetch<{ taskId: string }>(`/api/v1/clips/${clipId}/asr-check`, { method: 'POST' }),
  setClipStatus: (clipId: string, status: string, pass = 'final') =>
    apiFetch<{ status: string }>(`/api/v1/clips/${clipId}/status`, { method: 'POST', body: JSON.stringify({ status, pass }) }),

  decideReviews: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ saved: boolean; count: number }>(`/api/v1/projects/${projectId}/reviews/decide`, { method: 'POST', body: JSON.stringify(body) }),

  createBudget: (projectId: string, body: Record<string, unknown>) =>
    apiFetch<{ id: string }>(`/api/v1/projects/${projectId}/budgets`, { method: 'POST', body: JSON.stringify(body) }),
  updateBudget: (batchId: string, limitAmount: number) =>
    apiFetch<{ updated: boolean }>(`/api/v1/budgets/${batchId}`, { method: 'PATCH', body: JSON.stringify({ limitAmount }) }),

  listTasks: (projectId: string) => apiFetch<{ items: TaskItem[] }>(`/api/v1/projects/${projectId}/tasks`),
  reconcileTask: (taskId: string) => apiFetch<Record<string, unknown>>(`/api/v1/tasks/${taskId}/reconcile`, { method: 'POST' }),
  cancelTask: (taskId: string) => apiFetch<{ cancelled: boolean }>(`/api/v1/tasks/${taskId}/cancel`, { method: 'POST' }),
  listLedger: (projectId: string) => apiFetch<{ items: Array<Record<string, unknown>> }>(`/api/v1/projects/${projectId}/ledger`),

  getCanvasLayout: (projectId: string, scope = 'default') =>
    apiFetch<{ layout: Record<string, { x: number; y: number }>; hiddenNodes: string[] }>(
      `/api/v1/projects/${projectId}/canvas-layout?scope=${encodeURIComponent(scope)}`
    ),
  saveCanvasLayout: (projectId: string, scopeKey: string, layout: Record<string, { x: number; y: number }>, hiddenNodes: string[]) =>
    apiFetch<{ saved: boolean }>(`/api/v1/projects/${projectId}/canvas-layout`, {
      method: 'PUT',
      body: JSON.stringify({ scopeKey, layout, hiddenNodes }),
    }),

  uploadMedia: (file: File, projectId?: string) => {
    const fd = new FormData();
    fd.append('file', file);
    if (projectId) fd.append('projectId', projectId);
    return apiFetch<{ id: string; url: string; filename: string; durationSec?: number }>('/api/v1/media/upload', {
      method: 'POST',
      body: fd,
    });
  },
  listMusic: () => apiFetch<{ items: Array<Record<string, unknown>> }>('/api/v1/music'),
  createMusic: (body: Record<string, unknown>) =>
    apiFetch<{ id: string }>('/api/v1/music', { method: 'POST', body: JSON.stringify(body) }),
  deleteMusic: (id: string) => apiFetch<{ deleted: boolean }>(`/api/v1/music/${id}`, { method: 'DELETE' }),
  assembleEpisode: (episodeId: string, body: Record<string, unknown>) =>
    apiFetch<{ taskId: string }>(`/api/v1/episodes/${episodeId}/assemble`, { method: 'POST', body: JSON.stringify(body) }),
  exportEpisodeBundleUrl: (episodeId: string) => `/api/v1/episodes/${episodeId}/export-bundle`,

  listLessons: (category = '', status = '') => {
    const p = new URLSearchParams();
    if (category && category !== 'all') p.set('category', category);
    if (status && status !== 'all') p.set('status', status);
    const qs = p.toString();
    return apiFetch<{ items: LessonItem[] }>(`/api/v1/lessons${qs ? `?${qs}` : ''}`);
  },
  createLesson: (body: Record<string, unknown>) =>
    apiFetch<{ id: string; code: string }>('/api/v1/lessons', { method: 'POST', body: JSON.stringify(body) }),
  updateLesson: (id: string, body: Record<string, unknown>) =>
    apiFetch<{ updated: boolean }>(`/api/v1/lessons/${id}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteLesson: (id: string) =>
    apiFetch<{ deleted: boolean }>(`/api/v1/lessons/${id}`, { method: 'DELETE' }),
};
