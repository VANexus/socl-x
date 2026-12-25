"use client";

import { Badge, Button, PageHeader, Surface } from "@cbr-maw/design-system";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { NavShell } from "@/components/NavShell";
import { apiFetch, useTelemetryStream } from "@/lib/api";
import type { Attempt, CalibrationResult, Job, JwxtStatus, User } from "@/lib/types";

export default function TerminalPage() {
  const router = useRouter();
  const [user, setUser] = useState<User | null>(null);
  const [engineOk, setEngineOk] = useState(false);
  const [jwxtStatus, setJwxtStatus] = useState<JwxtStatus | null>(null);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [selectedJobId, setSelectedJobId] = useState<string>("");
  const [attempts, setAttempts] = useState<Attempt[]>([]);
  const [calibration, setCalibration] = useState<CalibrationResult | null>(null);
  const [err, setErr] = useState("");
  const [now, setNow] = useState(0);

  const { events, connected } = useTelemetryStream(Boolean(user));

  const load = useCallback(async () => {
    try {
      const me = await apiFetch<{ user: User }>("/api/auth/me");
      setUser(me.user);
      const [jw, eng, jb] = await Promise.all([
        apiFetch<JwxtStatus>("/api/jwxt/status"),
        apiFetch<{ ok: boolean }>("/api/engine/health"),
        apiFetch<{ jobs: Job[] }>("/api/jobs"),
      ]);
      setJwxtStatus(jw);
      setEngineOk(Boolean(eng.ok));
      const list = jb.jobs ?? [];
      setJobs(list);
      if (list.length > 0 && !selectedJobId) {
        setSelectedJobId(list[0].id);
      }
    } catch {
      router.push("/login");
    }
  }, [router, selectedJobId]);

  useEffect(() => {
    load();
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 250);
    return () => clearInterval(timer);
  }, [load]);

  useEffect(() => {
    if (!selectedJobId) return;
    apiFetch<{ attempts: Attempt[] }>(`/api/jobs/${selectedJobId}/attempts`)
      .then((res) => setAttempts(res.attempts ?? []))
      .catch(() => {});
  }, [selectedJobId, events.length]);

  const handleCalibrate = async () => {
    setErr("");
    try {
      const res = await apiFetch<CalibrationResult>("/api/engine/calibrate", {
        method: "POST",
        body: JSON.stringify({ samples: 8 }),
      });
      setCalibration(res);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  const actJob = async (jobId: string, action: "arm" | "disarm" | "fire") => {
    setErr("");
    try {
      await apiFetch(`/api/jobs/${jobId}/${action}`, { method: "POST" });
      await load();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    }
  };

  const nextArmed = jobs.find((j) => j.status === "armed" && j.mode === "scheduled");
  const countdownSec = nextArmed ? Math.max(0, Math.round((nextArmed.fireAt - now) / 1000)) : null;

  return (
    <div className="min-h-dvh">
      <NavShell username={user?.username} role={user?.role} engineOk={engineOk} jwxtStatus={jwxtStatus?.status} />
      <main className="mx-auto max-w-6xl px-6 py-8">
        <PageHeader
          title="量化执行终端"
          description="Rust 1.100 亚毫秒执行引擎 · 实时 SSE 遥测流 · 时钟校准与熔断保护"
          badges={<Badge tone={connected ? "ok" : "warn"}>{connected ? "SSE 实时连接" : "SSE 重连中"}</Badge>}
          actions={
            <div className="flex flex-wrap gap-2">
              <Button onClick={handleCalibrate}>校准教务时钟</Button>
              <Link href="/courses">
                <Button variant="primary">去提前选课</Button>
              </Link>
            </div>
          }
        />

        {err && <p role="alert" className="mt-3 text-dense text-[var(--danger-ink)]">{err}</p>}

        {/* Telemetry Strip */}
        <div className="mt-6 grid gap-3 md:grid-cols-4">
          <Surface>
            <p className="text-meta text-[var(--text-tertiary)]">下一次开抢倒计时</p>
            <p className="mt-1 font-mono-code text-subtitle tabular-nums">
              {countdownSec !== null ? `${countdownSec}s` : "无武装任务"}
            </p>
          </Surface>
          <Surface>
            <p className="text-meta text-[var(--text-tertiary)]">时钟偏移 (Offset)</p>
            <p className="mt-1 font-mono-code text-subtitle tabular-nums">
              {calibration ? `${calibration.server_offset_ms.toFixed(1)} ms` : "未校准"}
            </p>
          </Surface>
          <Surface>
            <p className="text-meta text-[var(--text-tertiary)]">RTT P50 / P99</p>
            <p className="mt-1 font-mono-code text-subtitle tabular-nums">
              {calibration ? `${calibration.rtt_p50_us} / ${calibration.rtt_p99_us} µs` : "—"}
            </p>
          </Surface>
          <Surface>
            <p className="text-meta text-[var(--text-tertiary)]">当前系统时间</p>
            <p className="mt-1 font-mono-code text-subtitle tabular-nums">
              {now > 0 ? new Date(now).toLocaleTimeString("zh-CN", { hour12: false }) : "—"}
            </p>
          </Surface>
        </div>

        {/* Jobs List */}
        <section className="mt-8">
          <h2 className="mb-3 text-subtitle font-semibold">抢课任务队列 ({jobs.length})</h2>
          {jobs.length === 0 ? (
            <Surface>
              <p className="text-dense text-[var(--text-tertiary)]">
                还没有抢课任务，前往「提前选课」选择课程并一键武装。
              </p>
            </Surface>
          ) : (
            <div className="space-y-3">
              {jobs.map((job) => (
                <Surface key={job.id} padding="sm">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <button
                      type="button"
                      onClick={() => setSelectedJobId(job.id)}
                      className="text-left"
                    >
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-body font-semibold">{job.name}</span>
                        <Badge tone={job.status === "succeeded" ? "ok" : job.status === "armed" || job.status === "running" ? "accent" : job.status === "failed" ? "danger" : "neutral"}>
                          {job.status}
                        </Badge>
                        <Badge tone="neutral">{job.mode === "watch" ? "余量捡漏" : "定时开抢"}</Badge>
                      </div>
                      <p className="mt-1 text-meta text-[var(--text-secondary)]">
                        {job.targets?.length ?? 0} 个志愿班 ·
                        {job.mode === "scheduled"
                          ? ` 开抢时间 ${new Date(job.fireAt).toLocaleString("zh-CN", { hour12: false })}`
                          : ` 轮询间隔 ${job.watchIntervalMs}ms`}
                        {job.lastError ? ` · 错误: ${job.lastError}` : ""}
                      </p>
                    </button>
                    <div className="flex flex-wrap gap-2">
                      {job.status === "draft" && (
                        <Button variant="primary" onClick={() => actJob(job.id, "arm")}>
                          武装
                        </Button>
                      )}
                      {job.status === "armed" && (
                        <Button onClick={() => actJob(job.id, "disarm")}>撤销</Button>
                      )}
                      {job.status !== "running" && (
                        <Button variant="danger" onClick={() => actJob(job.id, "fire")}>
                          立即开火
                        </Button>
                      )}
                    </div>
                  </div>
                </Surface>
              ))}
            </div>
          )}
        </section>

        {/* Live SSE Waterfall */}
        <section className="mt-8 grid gap-6 lg:grid-cols-2">
          <div>
            <h2 className="mb-3 text-subtitle font-semibold">执行瀑布图 (Attempts)</h2>
            {attempts.length === 0 ? (
              <Surface><p className="text-dense text-[var(--text-tertiary)]">暂无提交记录。</p></Surface>
            ) : (
              <div className="space-y-2">
                {attempts.map((a, i) => (
                  <Surface key={a.id ?? i} padding="sm">
                    <div className="flex flex-wrap items-center gap-2 text-meta">
                      <Badge tone={a.success ? "ok" : a.outcome === "full" ? "warn" : "danger"}>{a.outcome}</Badge>
                      <span className="font-mono-code">W{a.wave}</span>
                      <span className="font-mono-code text-[var(--text-tertiary)]">{a.latencyUs} µs</span>
                      <code className="text-[var(--text-tertiary)]">{a.classId}</code>
                    </div>
                    <p className="mt-1 text-dense text-[var(--text-secondary)]">{a.message}</p>
                  </Surface>
                ))}
              </div>
            )}
          </div>

          <div>
            <h2 className="mb-3 text-subtitle font-semibold">实时遥测流 (SSE Events)</h2>
            {events.length === 0 ? (
              <Surface><p className="text-dense text-[var(--text-tertiary)]">等待实时事件...</p></Surface>
            ) : (
              <div className="max-h-96 space-y-2 overflow-y-auto">
                {events.map((evt, i) => (
                  <Surface key={i} padding="sm">
                    <div className="flex items-center justify-between text-meta">
                      <Badge tone="neutral">{evt.type}</Badge>
                      <span className="font-mono-code text-[var(--text-tertiary)]">
                        {new Date(evt.atUnixMs).toLocaleTimeString("zh-CN", { hour12: false })}
                      </span>
                    </div>
                    {evt.payload && (
                      <pre className="mt-1 overflow-x-auto font-mono-code text-[11px] text-[var(--text-secondary)]">
                        {JSON.stringify(evt.payload)}
                      </pre>
                    )}
                  </Surface>
                ))}
              </div>
            )}
          </div>
        </section>
      </main>
    </div>
  );
}
