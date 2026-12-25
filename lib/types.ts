export type User = {
  id: string;
  username: string;
  displayName?: string;
  role: string;
  disabled?: boolean;
  createdAt: number;
};

export type JwxtStatus = {
  userId?: string;
  studentNo: string;
  status: "active" | "expired" | "disconnected";
  lastVerifiedAt: number;
  lastError: string;
};

export type Course = {
  id: string;
  category: string;
  endpoint: string;
  courseCode: string;
  courseName: string;
  teacher: string;
  scheduleRaw: string;
  room: string;
  capacity: number;
  seats: number;
  conflictText: string;
  classId: string;
  observedAt: number;
};

export type ConflictPair = {
  aId: string;
  aName: string;
  bId: string;
  bName: string;
  reason: string;
};

export type JobTarget = {
  id: string;
  jobId: string;
  groupKey: string;
  priority: number;
  classId: string;
  endpoint: string;
  courseName: string;
  teacher: string;
  scheduleRaw: string;
  status: "pending" | "submitted" | "skipped" | "failed";
  lastError: string;
};

export type Job = {
  id: string;
  name: string;
  mode: "scheduled" | "watch";
  fireAt: number;
  leadMs: number;
  waveIntervalMs: number;
  maxWaves: number;
  maxConcurrentGroups: number;
  watchIntervalMs: number;
  status: "draft" | "armed" | "running" | "succeeded" | "partial" | "failed" | "cancelled";
  lastError: string;
  createdAt: number;
  targets?: JobTarget[];
};

export type Attempt = {
  id?: number;
  jobId?: string;
  targetId?: string;
  groupKey?: string;
  classId?: string;
  wave?: number;
  statusCode?: number;
  success?: boolean;
  outcome?: string;
  message?: string;
  latencyUs?: number;
  requestedAt?: number;
};

export type CalibrationResult = {
  server_offset_ms: number;
  rtt_p50_us: number;
  rtt_p99_us: number;
  jitter_us: number;
  samples: number;
};

export type TelemetryEvent = {
  type: string;
  atUnixMs: number;
  payload?: Record<string, unknown>;
};

export type GlobalSettings = {
  fireAt: number;
  leadMs: number;
  waveIntervalMs: number;
  maxWaves: number;
  maxConcurrentGroups: number;
  catalogSyncedAt: number;
};
