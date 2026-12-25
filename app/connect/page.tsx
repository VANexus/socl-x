"use client";

import { Badge, Button, PageHeader, Surface } from "@cbr-maw/design-system";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import { NavShell } from "@/components/NavShell";
import { apiFetch } from "@/lib/api";
import type { JwxtStatus, User } from "@/lib/types";

export default function ConnectPage() {
  const router = useRouter();
  const [user, setUser] = useState<User | null>(null);
  const [engineOk, setEngineOk] = useState(false);
  const [status, setStatus] = useState<JwxtStatus | null>(null);
  const [mode, setMode] = useState<"login" | "cookie">("login");

  const [studentNo, setStudentNo] = useState("");
  const [password, setPassword] = useState("");
  const [captcha, setCaptcha] = useState("");
  const [captchaKey, setCaptchaKey] = useState(0);

  const [jsessionid, setJsessionid] = useState("");
  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const me = await apiFetch<{ user: User }>("/api/auth/me");
      setUser(me.user);
      const [jw, eng] = await Promise.all([
        apiFetch<JwxtStatus>("/api/jwxt/status"),
        apiFetch<{ ok: boolean }>("/api/engine/health"),
      ]);
      setStatus(jw);
      setEngineOk(Boolean(eng.ok));
      if (jw.studentNo) setStudentNo(jw.studentNo);
    } catch {
      router.push("/login");
    }
  }, [router]);

  useEffect(() => {
    load();
  }, [load]);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      await apiFetch("/api/jwxt/login", {
        method: "POST",
        body: JSON.stringify({ studentNo, password, captcha }),
      });
      setMsg("教务登录成功，后台心跳保活已启动。");
      setCaptcha("");
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
      setCaptchaKey((k) => k + 1);
    } finally {
      setBusy(false);
    }
  };

  const handleImportCookie = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const res = await apiFetch<{ ok: boolean; status: string; message?: string }>("/api/jwxt/session", {
        method: "POST",
        body: JSON.stringify({ studentNo, jsessionid }),
      });
      setMsg(res.ok ? "JSESSIONID 导入成功并验证有效！" : `已导入但验证未通过：${res.message || "会话无效"}`);
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(false);
    }
  };

  const handleCheck = async () => {
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const res = await apiFetch<{ ok: boolean; message?: string }>("/api/jwxt/check", { method: "POST" });
      setMsg(res.ok ? "会话心跳正常，仍处于登录状态。" : `会话已失效：${res.message || ""}`);
      await load();
    } catch (error) {
      setErr(error instanceof Error ? error.message : String(error));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="min-h-dvh">
      <NavShell username={user?.username} role={user?.role} engineOk={engineOk} jwxtStatus={status?.status} />
      <main className="mx-auto max-w-4xl px-6 py-8">
        <PageHeader
          title="教务系统连接与保活"
          description="支持学号密码 + 人工验证码登录（AES-256-GCM 加密存储），或直接导入 JSESSIONID。"
          badges={
            <Badge tone={status?.status === "active" ? "ok" : status?.status === "expired" ? "danger" : "neutral"}>
              {status?.status === "active" ? "在线保活中" : status?.status === "expired" ? "已过期" : "未连接"}
            </Badge>
          }
          actions={
            <Button onClick={handleCheck} disabled={busy || status?.status === "disconnected"}>
              立即检测心跳
            </Button>
          }
        />

        {status?.lastVerifiedAt ? (
          <Surface className="mt-4" padding="sm">
            <p className="text-dense text-[var(--text-secondary)]">
              最近心跳验证：{new Date(status.lastVerifiedAt).toLocaleString("zh-CN", { hour12: false })}
              {status.lastError ? ` · ${status.lastError}` : ""}
            </p>
          </Surface>
        ) : null}

        <div className="mt-6 flex gap-2">
          <Button variant={mode === "login" ? "primary" : undefined} onClick={() => setMode("login")}>
            学号密码 + 验证码
          </Button>
          <Button variant={mode === "cookie" ? "primary" : undefined} onClick={() => setMode("cookie")}>
            导入 JSESSIONID
          </Button>
        </div>

        <Surface className="mt-4">
          {mode === "login" ? (
            <form onSubmit={handleLogin} className="space-y-4">
              <div>
                <label className="block text-meta text-[var(--text-secondary)]">学号</label>
                <input
                  required
                  value={studentNo}
                  onChange={(e) => setStudentNo(e.target.value)}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-body"
                  placeholder="输入教务学号"
                />
              </div>
              <div>
                <label className="block text-meta text-[var(--text-secondary)]">密码（AES-256-GCM 密文存储）</label>
                <input
                  required
                  type="password"
                  value={password}
                  onChange={(e) => setPassword(e.target.value)}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-body"
                  placeholder="输入教务密码"
                />
              </div>
              <div>
                <label className="block text-meta text-[var(--text-secondary)]">验证码（点击图片刷新）</label>
                <div className="mt-1 flex items-center gap-3">
                  <input
                    required
                    value={captcha}
                    onChange={(e) => setCaptcha(e.target.value)}
                    className="w-40 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-body"
                    placeholder="输入图中字符"
                  />
                  {/* eslint-disable-next-line @next/next/no-img-element */}
                  <img
                    key={captchaKey}
                    src={`/api/jwxt/captcha?t=${captchaKey}`}
                    alt="教务验证码"
                    onClick={() => setCaptchaKey((k) => k + 1)}
                    className="h-10 cursor-pointer rounded border border-[var(--border-subtle)] bg-white"
                  />
                  <Button type="button" onClick={() => setCaptchaKey((k) => k + 1)}>
                    换一张
                  </Button>
                </div>
              </div>
              <Button variant="primary" type="submit" disabled={busy}>
                {busy ? "登录中..." : "登录并开启保活"}
              </Button>
            </form>
          ) : (
            <form onSubmit={handleImportCookie} className="space-y-4">
              <div>
                <label className="block text-meta text-[var(--text-secondary)]">学号（选填备注）</label>
                <input
                  value={studentNo}
                  onChange={(e) => setStudentNo(e.target.value)}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-body"
                />
              </div>
              <div>
                <label className="block text-meta text-[var(--text-secondary)]">JSESSIONID</label>
                <input
                  required
                  value={jsessionid}
                  onChange={(e) => setJsessionid(e.target.value)}
                  className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body"
                  placeholder="直接粘贴浏览器中的 JSESSIONID 值"
                />
              </div>
              <Button variant="primary" type="submit" disabled={busy}>
                {busy ? "验证中..." : "导入并验证"}
              </Button>
            </form>
          )}

          {msg && <p className="mt-4 text-dense text-[var(--ok-ink)]">{msg}</p>}
          {err && <p role="alert" className="mt-4 text-dense text-[var(--danger-ink)]">{err}</p>}
        </Surface>
      </main>
    </div>
  );
}
