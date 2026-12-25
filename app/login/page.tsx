"use client";

import { Button, Surface } from "@cbr-maw/design-system";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { apiFetch } from "@/lib/api";

export default function LoginPage() {
  const router = useRouter();
  const [mode, setMode] = useState<"jwxt" | "cookie">("jwxt");
  const [studentNo, setStudentNo] = useState("");
  const [password, setPassword] = useState("");
  const [captcha, setCaptcha] = useState("");
  const [captchaKey, setCaptchaKey] = useState(0);
  const [jsessionid, setJsessionid] = useState("");
  const [inviteCode, setInviteCode] = useState("");
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  const onJwxtLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError("");
    try {
      await apiFetch("/api/auth/jwxt-login", {
        method: "POST",
        body: JSON.stringify({ studentNo, password, captcha, inviteCode }),
      });
      router.push("/courses");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      setCaptchaKey((k) => k + 1);
      setCaptcha("");
    } finally {
      setLoading(false);
    }
  };

  const onCookieLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError("");
    try {
      await apiFetch("/api/auth/jwxt-session", {
        method: "POST",
        body: JSON.stringify({ studentNo, jsessionid, inviteCode }),
      });
      router.push("/courses");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  };

  return (
    <main className="mx-auto flex min-h-dvh max-w-md flex-col justify-center px-6 py-12">
      <Surface>
        <h1 className="font-mono-code text-title font-semibold">socl-x QUANT</h1>
        <p className="mt-1 text-dense text-[var(--text-secondary)]">
          直接登录教务系统，姓名自动识别；无需单独注册。
        </p>

        <div className="mt-5 flex gap-2">
          <Button variant={mode === "jwxt" ? "primary" : undefined} onClick={() => { setMode("jwxt"); setError(""); }}>
            教务账号登录
          </Button>
          <Button variant={mode === "cookie" ? "primary" : undefined} onClick={() => { setMode("cookie"); setError(""); }}>
            JSESSIONID 登录
          </Button>
        </div>

        {mode === "jwxt" ? (
          <form onSubmit={onJwxtLogin} className="mt-5 space-y-4">
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">学号</label>
              <input
                required
                value={studentNo}
                onChange={(e) => setStudentNo(e.target.value)}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body outline-none focus:border-[var(--accent-ink)]"
                placeholder="输入教务学号"
              />
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">教务密码</label>
              <input
                required
                type="password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 text-body outline-none focus:border-[var(--accent-ink)]"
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
                  className="min-w-0 flex-1 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body outline-none focus:border-[var(--accent-ink)]"
                  placeholder="输入图中字符"
                />
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  key={captchaKey}
                  src={`/api/auth/captcha?t=${captchaKey}`}
                  alt="教务验证码"
                  onClick={() => setCaptchaKey((k) => k + 1)}
                  className="h-10 cursor-pointer rounded border border-[var(--border-subtle)] bg-white"
                />
              </div>
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">邀请码（选填 · 首次登录使用，之后免填）</label>
              <input
                value={inviteCode}
                onChange={(e) => setInviteCode(e.target.value)}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body outline-none focus:border-[var(--accent-ink)]"
                placeholder="老用户或管理员留空即可"
              />
            </div>
            {error && <p role="alert" className="text-dense text-[var(--danger-ink)]">{error}</p>}
            <Button variant="primary" type="submit" disabled={loading} className="w-full">
              {loading ? "登录教务中..." : "登录教务系统"}
            </Button>
          </form>
        ) : (
          <form onSubmit={onCookieLogin} className="mt-5 space-y-4">
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">JSESSIONID</label>
              <input
                required
                value={jsessionid}
                onChange={(e) => setJsessionid(e.target.value)}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body outline-none focus:border-[var(--accent-ink)]"
                placeholder="直接粘贴浏览器 Cookie 中的 JSESSIONID"
              />
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">学号（选填 · 一般自动识别）</label>
              <input
                value={studentNo}
                onChange={(e) => setStudentNo(e.target.value)}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body outline-none focus:border-[var(--accent-ink)]"
                placeholder="如无法识别再填"
              />
            </div>
            <div>
              <label className="block text-meta text-[var(--text-secondary)]">邀请码（选填 · 首次登录使用）</label>
              <input
                value={inviteCode}
                onChange={(e) => setInviteCode(e.target.value)}
                className="mt-1 w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-2 font-mono-code text-body outline-none focus:border-[var(--accent-ink)]"
                placeholder="老用户或管理员留空即可"
              />
            </div>
            {error && <p role="alert" className="text-dense text-[var(--danger-ink)]">{error}</p>}
            <Button variant="primary" type="submit" disabled={loading} className="w-full">
              {loading ? "验证会话中..." : "快捷登录"}
            </Button>
          </form>
        )}
      </Surface>
    </main>
  );
}
