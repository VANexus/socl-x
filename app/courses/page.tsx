"use client";

import { Badge, Button, PageHeader, Surface } from "@cbr-maw/design-system";
import Fuse from "fuse.js";
import { CalendarDays, Check, Layers, Plus, RefreshCw, Search, X } from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useState } from "react";
import { NavShell } from "@/components/NavShell";
import { VolunteerWorkbench } from "@/components/VolunteerWorkbench";
import { type VolunteerItem, WeeklyTimetable } from "@/components/WeeklyTimetable";
import { apiFetch } from "@/lib/api";
import { DAY_LABELS, parseScheduleSlots, slotsOverlap } from "@/lib/schedule";
import type { ConflictPair, Course, GlobalSettings, JwxtStatus, User } from "@/lib/types";

const CATEGORIES = [
  "all",
  "学科基础/专业必修",
  "专业选修课",
  "通识课",
  "专业内计划课",
  "专业内跨年级课",
] as const;

export default function CoursesPage() {
  const router = useRouter();
  const [user, setUser] = useState<User | null>(null);
  const [engineOk, setEngineOk] = useState(false);
  const [jwxtStatus, setJwxtStatus] = useState<JwxtStatus | null>(null);
  const [settings, setSettings] = useState<GlobalSettings | null>(null);

  const [courses, setCourses] = useState<Course[]>([]);
  const [syncedAt, setSyncedAt] = useState<number>(0);

  // Instant Fuse.js search & multi-dimensional filters
  const [q, setQ] = useState("");
  const [category, setCategory] = useState<string>("all");
  const [selectedDay, setSelectedDay] = useState<number>(0); // 0 = all, 1..7 = Mon..Sun
  const [onlyAvailable, setOnlyAvailable] = useState(false);
  const [hideConflict, setHideConflict] = useState(false);
  const [hideTicketConflict, setHideTicketConflict] = useState(false);
  const [sortBy, setSortBy] = useState<"relevance" | "seats" | "name">("relevance");

  // Volunteer workbench state
  const [ticket, setTicket] = useState<VolunteerItem[]>([]);
  const [hoveredCourse, setHoveredCourse] = useState<Course | null>(null);
  const [rightTab, setRightTab] = useState<"ticket" | "timetable">("ticket");
  const [jobName, setJobName] = useState("本轮选课志愿");
  const [mode, setMode] = useState<"scheduled" | "watch">("scheduled");
  const [watchIntervalMs, setWatchIntervalMs] = useState(1500);

  const [msg, setMsg] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  const loadAll = useCallback(async () => {
    try {
      const me = await apiFetch<{ user: User }>("/api/auth/me");
      setUser(me.user);
      const [jw, eng, gs, cs] = await Promise.all([
        apiFetch<JwxtStatus>("/api/jwxt/status"),
        apiFetch<{ ok: boolean }>("/api/engine/health"),
        apiFetch<GlobalSettings>("/api/settings/public"),
        apiFetch<{ courses: Course[]; syncedAt: number }>("/api/courses"),
      ]);
      setJwxtStatus(jw);
      setEngineOk(Boolean(eng.ok));
      setSettings(gs);
      setCourses(cs.courses ?? []);
      setSyncedAt(cs.syncedAt ?? 0);
    } catch {
      router.push("/login");
    }
  }, [router]);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  // Pre-build Fuse.js index once whenever catalog updates (<1ms query time)
  const fuse = useMemo(
    () =>
      new Fuse(courses, {
        keys: [
          { name: "courseName", weight: 0.4 },
          { name: "teacher", weight: 0.25 },
          { name: "courseCode", weight: 0.15 },
          { name: "scheduleRaw", weight: 0.1 },
          { name: "room", weight: 0.05 },
          { name: "classId", weight: 0.05 },
        ],
        threshold: 0.35,
        ignoreLocation: true,
        minMatchCharLength: 1,
      }),
    [courses],
  );

  // Category counts
  const categoryCounts = useMemo(() => {
    const map = new Map<string, number>();
    map.set("all", courses.length);
    for (const c of courses) {
      map.set(c.category, (map.get(c.category) ?? 0) + 1);
    }
    return map;
  }, [courses]);

  // Pre-parse ticket slots for fast conflict filtering
  const ticketParsed = useMemo(
    () => ticket.map((t) => ({ item: t, slots: parseScheduleSlots(t.scheduleRaw) })),
    [ticket],
  );

  // Compute cross-group conflicts in real time
  const conflicts = useMemo<ConflictPair[]>(() => {
    const pairs: ConflictPair[] = [];
    for (let i = 0; i < ticketParsed.length; i++) {
      for (let j = i + 1; j < ticketParsed.length; j++) {
        const a = ticketParsed[i];
        const b = ticketParsed[j];
        if (a.item.groupKey === b.item.groupKey) continue;
        if (slotsOverlap(a.slots, b.slots)) {
          pairs.push({
            aId: a.item.classId,
            aName: `${a.item.courseName}(${a.item.teacher})`,
            bId: b.item.classId,
            bName: `${b.item.courseName}(${b.item.teacher})`,
            reason: "上课时间重叠",
          });
        }
      }
    }
    return pairs;
  }, [ticketParsed]);

  // Filtered + sorted courses (instant)
  const filteredCourses = useMemo(() => {
    let list = q.trim() ? fuse.search(q.trim()).map((r) => r.item) : courses;

    if (category !== "all") {
      list = list.filter((c) => c.category === category);
    }
    if (onlyAvailable) {
      list = list.filter((c) => c.seats > 0);
    }
    if (hideConflict) {
      list = list.filter((c) => !c.conflictText);
    }
    if (selectedDay > 0) {
      list = list.filter((c) => parseScheduleSlots(c.scheduleRaw).some((s) => s.day === selectedDay));
    }
    if (hideTicketConflict && ticketParsed.length > 0) {
      list = list.filter((c) => {
        const cs = parseScheduleSlots(c.scheduleRaw);
        return !ticketParsed.some(
          (tp) => tp.item.groupKey !== c.courseName && slotsOverlap(cs, tp.slots),
        );
      });
    }

    if (sortBy === "seats") {
      list = [...list].sort((a, b) => b.seats - a.seats);
    } else if (sortBy === "name") {
      list = [...list].sort((a, b) => a.courseName.localeCompare(b.courseName, "zh-CN"));
    }
    return list;
  }, [courses, fuse, q, category, onlyAvailable, hideConflict, selectedDay, hideTicketConflict, ticketParsed, sortBy]);

  const handleAdminSync = async () => {
    setBusy(true);
    setErr("");
    setMsg("");
    try {
      const res = await apiFetch<{ count: number; syncedAt: number }>("/api/courses/sync", { method: "POST" });
      setMsg(`管理员已刷新全校共享课表，共 ${res.count} 个教学班`);
      setSyncedAt(res.syncedAt);
      const cs = await apiFetch<{ courses: Course[] }>("/api/courses");
      setCourses(cs.courses ?? []);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const addToTicket = (c: Course) => {
    if (ticket.some((t) => t.classId === c.classId)) return;
    setTicket((prev) => [...prev, { ...c, groupKey: c.courseName }]);
  };

  const handleSave = async (armNow: boolean) => {
    if (ticket.length === 0) {
      setErr("请先从左侧选择至少一门课程");
      return;
    }
    setBusy(true);
    setErr("");
    try {
      await apiFetch("/api/jobs", {
        method: "POST",
        body: JSON.stringify({
          name: jobName || "本轮选课志愿",
          mode,
          fireAt: settings?.fireAt ?? 0,
          watchIntervalMs,
          armNow,
          targets: ticket.map((t, idx) => ({
            groupKey: t.groupKey || t.courseName,
            priority: idx + 1,
            classId: t.classId,
            endpoint: t.endpoint,
            courseName: t.courseName,
            teacher: t.teacher,
            scheduleRaw: t.scheduleRaw,
          })),
        }),
      });
      router.push("/");
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="min-h-dvh">
      <NavShell username={user?.username} role={user?.role} engineOk={engineOk} jwxtStatus={jwxtStatus?.status} />
      <main className="mx-auto max-w-[1400px] px-5 py-6">
        <PageHeader
          title="选课与志愿组编排工作台"
          description={
            syncedAt
              ? `共享课表共 ${courses.length} 个教学班 · 上次更新：${new Date(syncedAt).toLocaleString("zh-CN", { hour12: false })} · Fuse.js 毫秒级模糊搜索`
              : `共享课表共 ${courses.length} 个教学班 · Fuse.js 毫秒级模糊搜索`
          }
          actions={
            user?.role === "admin" ? (
              <Button variant="primary" onClick={handleAdminSync} disabled={busy}>
                <span className="inline-flex items-center gap-1.5">
                  <RefreshCw className={`h-3.5 w-3.5 ${busy ? "animate-spin" : ""}`} />
                  管理员刷新全校课表
                </span>
              </Button>
            ) : undefined
          }
        />

        {msg && <p className="mt-3 text-dense text-[var(--ok-ink)]">{msg}</p>}
        {err && <p role="alert" className="mt-3 text-dense text-[var(--danger-ink)]">{err}</p>}

        <div className="mt-5 grid gap-5 xl:grid-cols-12">
          {/* Left: Instant Fuse.js Course Explorer */}
          <section className="space-y-3 xl:col-span-7">
            <Surface padding="sm" className="space-y-3">
              {/* Search Box */}
              <div className="relative flex items-center">
                <Search className="pointer-events-none absolute left-3 h-4 w-4 text-[var(--text-tertiary)]" />
                <input
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                  placeholder="毫秒级模糊搜索：课程名 / 教师 / 课号 / 时间 / 教室 / 教学班 ID..."
                  className="w-full rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-sunken)] py-2 pl-9 pr-20 text-dense outline-none transition-colors focus:border-[var(--accent-ink)]"
                />
                <div className="absolute right-2 flex items-center gap-1.5">
                  <span className="font-mono-code text-[11px] text-[var(--text-tertiary)]">
                    {filteredCourses.length} 门
                  </span>
                  {q && (
                    <button
                      type="button"
                      onClick={() => setQ("")}
                      className="rounded p-0.5 text-[var(--text-tertiary)] hover:bg-[var(--surface-base)] hover:text-[var(--text-primary)]"
                    >
                      <X className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              </div>

              {/* Category Chips */}
              <div className="flex flex-wrap gap-1.5">
                {CATEGORIES.map((cat) => {
                  const active = category === cat;
                  const count = categoryCounts.get(cat) ?? 0;
                  return (
                    <button
                      key={cat}
                      type="button"
                      onClick={() => setCategory(cat)}
                      className={`rounded-full border px-2.5 py-1 text-[11px] font-medium transition-colors ${
                        active
                          ? "border-[var(--accent-ink)] bg-[var(--accent-ink)]/15 text-[var(--accent-ink)]"
                          : "border-[var(--border-subtle)] bg-[var(--surface-sunken)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                      }`}
                    >
                      {cat === "all" ? "全部" : cat} <span className="opacity-70">{count}</span>
                    </button>
                  );
                })}
              </div>

              {/* Day Pills + Quick Toggles + Sort */}
              <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                <div className="flex flex-wrap items-center gap-1">
                  <button
                    type="button"
                    onClick={() => setSelectedDay(0)}
                    className={`rounded px-2 py-0.5 text-[11px] ${
                      selectedDay === 0
                        ? "bg-[var(--text-primary)] text-[var(--surface-base)] font-medium"
                        : "bg-[var(--surface-sunken)] text-[var(--text-secondary)]"
                    }`}
                  >
                    全周
                  </button>
                  {DAY_LABELS.map((label, idx) => {
                    const day = idx + 1;
                    return (
                      <button
                        key={label}
                        type="button"
                        onClick={() => setSelectedDay(day === selectedDay ? 0 : day)}
                        className={`rounded px-2 py-0.5 text-[11px] ${
                          selectedDay === day
                            ? "bg-[var(--accent-ink)] text-white font-medium"
                            : "bg-[var(--surface-sunken)] text-[var(--text-secondary)] hover:text-[var(--text-primary)]"
                        }`}
                      >
                        {label.replace("周", "")}
                      </button>
                    );
                  })}
                </div>

                <div className="flex flex-wrap items-center gap-3 text-[11px] text-[var(--text-secondary)]">
                  <label className="flex cursor-pointer items-center gap-1">
                    <input type="checkbox" checked={onlyAvailable} onChange={(e) => setOnlyAvailable(e.target.checked)} />
                    有余量
                  </label>
                  <label className="flex cursor-pointer items-center gap-1">
                    <input type="checkbox" checked={hideConflict} onChange={(e) => setHideConflict(e.target.checked)} />
                    隐藏教务冲突
                  </label>
                  <label className="flex cursor-pointer items-center gap-1">
                    <input type="checkbox" checked={hideTicketConflict} onChange={(e) => setHideTicketConflict(e.target.checked)} />
                    排除志愿冲突
                  </label>
                  <select
                    value={sortBy}
                    onChange={(e) => setSortBy(e.target.value as "relevance" | "seats" | "name")}
                    className="rounded border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-1.5 py-0.5 text-[11px]"
                  >
                    <option value="relevance">默认匹配</option>
                    <option value="seats">余量优先</option>
                    <option value="name">课程名</option>
                  </select>
                </div>
              </div>
            </Surface>

            {/* Course Cards */}
            <div className="max-h-[calc(100dvh-260px)] space-y-2 overflow-y-auto pr-1">
              {filteredCourses.length === 0 ? (
                <Surface>
                  <p className="py-8 text-center text-dense text-[var(--text-tertiary)]">
                    没有匹配的课程，试试放宽筛选或清空搜索词。
                  </p>
                </Surface>
              ) : (
                filteredCourses.slice(0, 120).map((c) => {
                  const picked = ticket.some((t) => t.classId === c.classId);
                  return (
                    <div
                      key={c.classId}
                      onMouseEnter={() => setHoveredCourse(c)}
                      onMouseLeave={() => setHoveredCourse(null)}
                      className={`rounded-lg border p-3 transition-all duration-150 ${
                        picked
                          ? "border-[var(--accent-ink)]/60 bg-[var(--accent-ink)]/5"
                          : "border-[var(--border-subtle)] bg-[var(--surface-base)] hover:border-[var(--text-tertiary)]/60"
                      }`}
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-body font-semibold">{c.courseName}</span>
                            <Badge tone={c.seats > 0 ? "ok" : "danger"}>
                              余 {c.seats}/{c.capacity}
                            </Badge>
                            <Badge tone="neutral">{c.category}</Badge>
                            {c.conflictText && <Badge tone="warn">冲突</Badge>}
                          </div>
                          <p className="mt-1 text-meta text-[var(--text-secondary)]">
                            {c.teacher} · {c.scheduleRaw.replaceAll("<br>", " / ")} · {c.room.replaceAll("<br>", " / ")}
                          </p>
                        </div>

                        <Button
                          variant={picked ? undefined : "primary"}
                          disabled={picked}
                          onClick={() => addToTicket(c)}
                        >
                          <span className="inline-flex items-center gap-1">
                            {picked ? <Check className="h-3.5 w-3.5" /> : <Plus className="h-3.5 w-3.5" />}
                            {picked ? "已加入" : "加入志愿"}
                          </span>
                        </Button>
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          </section>

          {/* Right: Drag-and-Drop Volunteer Workbench + Live Weekly Timetable */}
          <aside className="xl:col-span-5">
            <div className="sticky top-4 space-y-3">
              <div className="flex gap-2">
                <Button
                  variant={rightTab === "ticket" ? "primary" : undefined}
                  onClick={() => setRightTab("ticket")}
                  className="flex-1"
                >
                  <span className="inline-flex items-center gap-1.5">
                    <Layers className="h-3.5 w-3.5" /> 志愿编排 ({ticket.length})
                  </span>
                </Button>
                <Button
                  variant={rightTab === "timetable" ? "primary" : undefined}
                  onClick={() => setRightTab("timetable")}
                  className="flex-1"
                >
                  <span className="inline-flex items-center gap-1.5">
                    <CalendarDays className="h-3.5 w-3.5" /> 可视化周课表
                  </span>
                </Button>
              </div>

              {rightTab === "ticket" ? (
                <VolunteerWorkbench
                  ticket={ticket}
                  setTicket={setTicket}
                  conflicts={conflicts}
                  settings={settings}
                  jobName={jobName}
                  setJobName={setJobName}
                  mode={mode}
                  setMode={setMode}
                  watchIntervalMs={watchIntervalMs}
                  setWatchIntervalMs={setWatchIntervalMs}
                  busy={busy}
                  onSave={handleSave}
                />
              ) : (
                <Surface>
                  <WeeklyTimetable ticket={ticket} hoveredCourse={hoveredCourse} />
                </Surface>
              )}
            </div>
          </aside>
        </div>
      </main>
    </div>
  );
}
