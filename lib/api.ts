"use client";

import { useEffect, useState } from "react";
import type { TelemetryEvent } from "./types";

export async function apiFetch<T = unknown>(
  path: string,
  options: RequestInit = {},
): Promise<T> {
  const res = await fetch(path, {
    credentials: "include",
    cache: "no-store",
    headers: {
      "Content-Type": "application/json",
      ...(options.headers ?? {}),
    },
    ...options,
  });
  const text = await res.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = { message: text };
  }
  if (!res.ok) {
    const errMsg =
      (data as { error?: string; message?: string } | null)?.error ??
      (data as { message?: string } | null)?.message ??
      `HTTP ${res.status}`;
    const err = new Error(errMsg) as Error & { status?: number };
    err.status = res.status;
    throw err;
  }
  return data as T;
}

export function useTelemetryStream(enabled: boolean) {
  const [events, setEvents] = useState<TelemetryEvent[]>([]);
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (!enabled) return;
    const es = new EventSource("/api/stream", { withCredentials: true });
    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
    es.onmessage = (msg) => {
      try {
        const parsed = JSON.parse(msg.data) as TelemetryEvent;
        if (parsed.type === "connected") {
          setConnected(true);
          return;
        }
        setEvents((prev) => [parsed, ...prev].slice(0, 120));
      } catch {
        // ignore malformed heartbeat
      }
    };
    return () => {
      es.close();
      setConnected(false);
    };
  }, [enabled]);

  return { events, connected };
}
