"use client";

import { Badge, Button } from "@cbr-maw/design-system";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { apiFetch } from "@/lib/api";

const NAV_ITEMS = [
  { href: "/", label: "执行终端" },
  { href: "/courses", label: "提前选课" },
  { href: "/connect", label: "教务连接" },
];

export function NavShell({
  username,
  role,
  engineOk,
  jwxtStatus,
}: {
  username?: string;
  role?: string;
  engineOk?: boolean;
  jwxtStatus?: string;
}) {
  const pathname = usePathname();
  const router = useRouter();
  const navItems = role === "admin"
    ? [...NAV_ITEMS, { href: "/admin", label: "邀请码管理" }]
    : NAV_ITEMS;

  const logout = async () => {
    await apiFetch("/api/auth/logout", { method: "POST" }).catch(() => {});
    router.push("/login");
  };

  return (
    <header className="border-b border-[var(--border-subtle)] bg-[var(--surface-base)]">
      <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-6 py-3">
        <div className="flex items-center gap-6">
          <Link href="/" className="font-mono-code text-subtitle font-semibold tracking-tight">
            socl-x <span className="text-meta font-normal text-[var(--text-tertiary)]">QUANT</span>
          </Link>
          <nav className="flex items-center gap-1">
            {navItems.map((item) => {
              const active = pathname === item.href;
              return (
                <Link
                  key={item.href}
                  href={item.href}
                  className={`rounded-md px-3 py-1.5 text-dense transition-colors ${
                    active
                      ? "bg-[var(--surface-sunken)] font-medium text-[var(--text-primary)]"
                      : "text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                  }`}
                >
                  {item.label}
                </Link>
              );
            })}
          </nav>
        </div>

        <div className="flex items-center gap-2">
          <Badge tone={engineOk ? "ok" : "warn"}>
            {engineOk ? "Rust 引擎在线" : "Rust 引擎离线"}
          </Badge>
          {jwxtStatus && (
            <Badge tone={jwxtStatus === "active" ? "ok" : jwxtStatus === "expired" ? "danger" : "neutral"}>
              {jwxtStatus === "active" ? "教务会话有效" : jwxtStatus === "expired" ? "会话过期" : "未连接教务"}
            </Badge>
          )}
          {username && (
            <>
              <span className="text-meta text-[var(--text-tertiary)]">{username}</span>
              <Button onClick={logout}>退出</Button>
            </>
          )}
        </div>
      </div>
    </header>
  );
}
