"use client";

import { Badge, Button, PageHeader, Surface } from "@cbr-maw/design-system";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { NavShell } from "@/components/NavShell";
import { apiFetch } from "@/lib/api";
import type { GlobalSettings, JwxtStatus, User } from "@/lib/types";

type InviteCode = {
  code: string;
  maxUses: number;
  usedCount: number;
  expiresAt: number;
  note: string;
  createdBy: string;
  createdAt: number;
};

type AdminUser = {
  id: string;
  username: string;
  displayName: string;
  role: string;
  disabled: boolean;
  jwxtStatus: string;
  armedJobs: number;
  createdAt: number;
};

export default function AdminPage() {
  const router = useRouter();
  const [user, setUser] = useState<User | null>(null);
  const [engineOk, setEngineOk] = useState(false);
  const [jwxtStatus, setJwxtStatus] = useState<JwxtStatus | null>(null);
  const [invites, setInvites] = useState<InviteCode[]>([]);
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [settings, setSettings] = useState<GlobalSettings | null>(null);
  const [fireAtLocal, setFireAtLocal] = useState("");
  const [now, setNow] = useState(0);

  const [code, setCode] = useState("");
  const [maxUses, setMaxUses] = useState(0);
  const [expiresInHours, setExpiresInHours] = useState(168);
  const [note, setNote] = useState("");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const me = await apiFetch<{ user: User }>("/api/auth/me");
      if (me.user.role !== "admin") {
        router.push("/");
        return;
      }
      setUser(me.user);
      const [jw, eng, inv, us, gs] = await Promise.all([
        apiFetch<JwxtStatus>("/api/jwxt/status"),
        apiFetch<{ ok: boolean }>("/api/engine/health"),
        apiFetch<{ invites: InviteCode[] }>("/api/admin/invites"),
        apiFetch<{ users: AdminUser[] }>("/api/admin/users"),
        apiFetch<GlobalSettings>("/api/settings/public"),
      ]);
      setJwxtStatus(jw);
      setEngineOk(Boolean(eng.ok));
      setInvites(inv.invites ?? []);
      setUsers(us.users ?? []);
      setSettings(gs);
      if (gs.fireAt > 0) {
        const d = new Date(gs.fireAt);
        d.setMinutes(d.getMinutes() - d.getTimezoneOffset());
        setFireAtLocal(d.toISOString().slice(0, 16));
      }
      setNow(Date.now());
    } catch {
      router.push("/login");
    }
  }, [router]);

  useEffect(() => {
    load();
  }, [load]);

  const handleSaveGlobalSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const fireAt = fireAtLocal ? new Date(fireAtLocal).getTime() : settings.fireAt;
      const updated = await apiFetch<GlobalSettings>("/api/admin/settings", {
        method: "PUT",
        body: JSON.stringify({ ...settings, fireAt }),
      });
      setSettings(updated);
      setMsg("全局开抢时间已保存并同步至所有已武装定时任务");
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(false);
    }
  };

  const handleSyncCatalog = async () => {
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const res = await apiFetch<{ count: number; syncedAt: number }>("/api/courses/sync", { method: "POST" });
      setMsg(`已从教务刷新全校共享课表：共 ${res.count} 个教学班`);
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(false);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const res = await apiFetch<{ invite: InviteCode }>("/api/admin/invites", {
        method: "POST",
        body: JSON.stringify({ code, maxUses, expiresInHours, note }),
      });
      setMsg(`已生成可复用邀请码：${res.invite.code}`);
      setCode("");
      setNote("");
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async (targetCode: string) => {
    setErr("");
    try {
      await apiFetch(`/api/admin/invites/${encodeURIComponent(targetCode)}`, { method: "DELETE" });
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    }
  };

  const handleKick = async (targetId: string, name: string) => {
    setErr("");
    setMsg("");
    try {
      await apiFetch(`/api/admin/users/${encodeURIComponent(targetId)}/kick`, { method: "POST" });
      setMsg(`已踢出 ${name}，会话已清除且武装任务已撤销`);
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    }
  };

  const handleUnban = async (targetId: string, name: string) => {
    setErr("");
    setMsg("");
    try {
      await apiFetch(`/api/admin/users/${encodeURIComponent(targetId)}/unban`, { method: "POST" });
      setMsg(`已恢复 ${name} 登录权限`);
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    }
  };

  const copyCode = async (value: string) => {
    try {
      await navigator.clipboard.writeText(value);
      setMsg(`已复制：${value}`);
    } catch {
      setErr("复制失败，请手动选中复制");
    }
  };

  return (
    <div className="min-h-dvh">
      <NavShell username={user?.username} role={user?.role} engineOk={engineOk} jwxtStatus={jwxtStatus?.status} />
      <main className="mx-auto max-w-5xl px-6 py-8">
        <PageHeader
          title="管理员 · 全局调度、用户与邀请码"
          description="统一设定全员开抢时间、刷新全校共享课表、签发可复用邀请码以及管理用户。"
          actions={
            <Button onClick={handleSyncCatalog} disabled={busy}>
              立即从教务刷新全校课表
            </Button>
          }
        />

        {settings && (
          <Surface className="mt-6">
            <h2 className="text-subtitle font-semibold">全局开抢时间与引擎参数</h2>
            <p className="mt-0.5 text-meta text-[var(--text-tertiary)]">
              保存后会自动同步所有用户的待命/武装定时任务；普通用户无需各自设置。
            </p>
            <form onSubmit={handleSaveGlobalSettings} className="mt-4 grid gap-3 md:grid-cols-5">
              <label className="md:col-span-2 block text-meta text-[var(--text-secondary)]">
                统一开抢时间
                <input
                  type="datetime-local"
                  value={fireAtLocal}
                  onChange={(e) => setFireAtLocal(e.target.value)}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-1.5 font-mono-code text-dense"
                />
              </label>
              <label className="block text-meta text-[var(--text-secondary)]">
                提前补偿 (ms)
                <input
                  type="number"
                  value={settings.leadMs}
                  onChange={(e) => setSettings({ ...settings, leadMs: Number(e.target.value) })}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-1.5 font-mono-code text-dense"
                />
              </label>
              <label className="block text-meta text-[var(--text-secondary)]">
                波次间隔 (ms)
                <input
                  type="number"
                  value={settings.waveIntervalMs}
                  onChange={(e) => setSettings({ ...settings, waveIntervalMs: Number(e.target.value) })}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-1.5 font-mono-code text-dense"
                />
              </label>
              <label className="block text-meta text-[var(--text-secondary)]">
                最大波次
                <input
                  type="number"
                  value={settings.maxWaves}
                  onChange={(e) => setSettings({ ...settings, maxWaves: Number(e.target.value) })}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-1.5 font-mono-code text-dense"
                />
              </label>
              <div className="md:col-span-5">
                <Button variant="primary" type="submit" disabled={busy}>
                  保存并同步所有定时任务
                </Button>
              </div>
            </form>
          </Surface>
        )}

        <Surface className="mt-6">
          <form onSubmit={handleCreate} className="grid gap-4 md:grid-cols-4">
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">自定义邀请码（留空随机）</label>
              <input
                value={code}
                onChange={(e) => setCode(e.target.value)}
                placeholder="例如 GDUFE2026"
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-dense"
              />
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">有效期</label>
              <select
                value={expiresInHours}
                onChange={(e) => setExpiresInHours(Number(e.target.value))}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-dense"
              >
                <option value={24}>24 小时</option>
                <option value={72}>3 天</option>
                <option value={168}>7 天</option>
                <option value={720}>30 天</option>
                <option value={0}>永不过期</option>
              </select>
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">最大次数（0 = 不限）</label>
              <input
                type="number"
                min={0}
                value={maxUses}
                onChange={(e) => setMaxUses(Number(e.target.value))}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-dense"
              />
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">备注</label>
              <input
                value={note}
                onChange={(e) => setNote(e.target.value)}
                placeholder="选填"
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-dense"
              />
            </div>
            <div className="md:col-span-4">
              <Button variant="primary" type="submit" disabled={busy}>
                {busy ? "生成中..." : "签发邀请码"}
              </Button>
            </div>
          </form>
          {msg && <p className="mt-3 text-dense text-[var(--ok-ink)]">{msg}</p>}
          {err && <p role="alert" className="mt-3 text-dense text-[var(--danger-ink)]">{err}</p>}
        </Surface>

        <section className="mt-8 space-y-2">
          <h2 className="text-subtitle font-semibold">用户管理 ({users.length})</h2>
          {users.length === 0 ? (
            <Surface><p className="text-dense text-[var(--text-tertiary)]">暂无用户。</p></Surface>
          ) : (
            users.map((u) => (
              <Surface key={u.id} padding="sm">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-body font-medium">{u.displayName || "未填姓名"}</span>
                    <code className="font-mono-code text-meta text-[var(--text-secondary)]">{u.username}</code>
                    <Badge tone={u.role === "admin" ? "accent" : "neutral"}>{u.role === "admin" ? "管理员 · 优先抢课" : "普通用户"}</Badge>
                    <Badge tone={u.jwxtStatus === "active" ? "ok" : "neutral"}>
                      {u.jwxtStatus === "active" ? "教务在线" : u.jwxtStatus === "expired" ? "会话过期" : "未连教务"}
                    </Badge>
                    <Badge tone="neutral">武装任务 {u.armedJobs}</Badge>
                    {u.disabled && <Badge tone="danger">已踢出</Badge>}
                  </div>
                  {u.id !== user?.id && (
                    <div className="flex gap-2">
                      {u.disabled ? (
                        <Button onClick={() => handleUnban(u.id, u.displayName || u.username)}>恢复</Button>
                      ) : (
                        <Button variant="danger" onClick={() => handleKick(u.id, u.displayName || u.username)}>踢出</Button>
                      )}
                    </div>
                  )}
                </div>
              </Surface>
            ))
          )}
        </section>

        <section className="mt-8 space-y-2">
          <h2 className="text-subtitle font-semibold">已签发邀请码 ({invites.length})</h2>
          {invites.length === 0 ? (
            <Surface><p className="text-dense text-[var(--text-tertiary)]">暂无邀请码。</p></Surface>
          ) : (
            invites.map((ic) => {
              const expired = ic.expiresAt > 0 && now > 0 && ic.expiresAt <= now;
              return (
                <Surface key={ic.code} padding="sm">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="font-mono-code text-body font-semibold">{ic.code}</code>
                      <Badge tone={expired ? "danger" : "ok"}>{expired ? "已过期" : "有效"}</Badge>
                      <Badge tone="neutral">
                        已用 {ic.usedCount} / {ic.maxUses === 0 ? "不限" : ic.maxUses}
                      </Badge>
                      <span className="text-meta text-[var(--text-secondary)]">
                        {ic.expiresAt === 0
                          ? "永不过期"
                          : `过期：${new Date(ic.expiresAt).toLocaleString("zh-CN", { hour12: false })}`}
                      </span>
                      {ic.note && <span className="text-meta text-[var(--text-tertiary)]">· {ic.note}</span>}
                    </div>
                    <div className="flex gap-2">
                      <Button onClick={() => copyCode(ic.code)}>复制</Button>
                      <Button variant="danger" onClick={() => handleDelete(ic.code)}>删除</Button>
                    </div>
                  </div>
                </Surface>
              );
            })
          )}
        </section>
      </main>
    </div>
  );
}
