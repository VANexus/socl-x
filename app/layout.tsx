import type { Metadata } from "next";
import "./globals.css";

export const metadata: Metadata = {
  title: "socl-x QUANT — 极低延迟量化选课 SaaS 平台",
  description: "Go 1.27 控制面 + Rust 1.100 极速执行引擎 + Next.js 16.5.3 实时遥测控制台",
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return (
    <html lang="zh-CN">
      <body>{children}</body>
    </html>
  );
}
