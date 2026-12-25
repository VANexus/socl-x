"use client";

import {
  closestCenter,
  DndContext,
  type DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { Badge, Button, Surface } from "@cbr-maw/design-system";
import { AlertTriangle, Clock, GripVertical, ShieldCheck, Trash2, Zap } from "lucide-react";
import type { ConflictPair, GlobalSettings } from "@/lib/types";
import type { VolunteerItem } from "./WeeklyTimetable";

function SortableCard({
  item,
  rank,
  onRemove,
  onGroupChange,
}: {
  item: VolunteerItem;
  rank: number;
  onRemove: (classId: string) => void;
  onGroupChange: (classId: string, groupKey: string) => void;
}) {
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: item.classId,
  });

  const style = {
    transform: CSS.Transform.toString(transform),
    transition,
  };

  return (
    <div
      ref={setNodeRef}
      style={style}
      className={`group rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-sunken)] p-2.5 transition-shadow ${
        isDragging ? "z-20 scale-[1.02] border-[var(--accent-ink)] shadow-lg" : "hover:border-[var(--text-tertiary)]/50"
      }`}
    >
      <div className="flex items-start gap-2">
        <button
          type="button"
          {...attributes}
          {...listeners}
          className="mt-0.5 cursor-grab touch-none rounded p-0.5 text-[var(--text-tertiary)] hover:bg-[var(--surface-base)] hover:text-[var(--text-primary)] active:cursor-grabbing"
          aria-label="拖拽排序"
        >
          <GripVertical className="h-4 w-4" />
        </button>

        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge tone={rank === 1 ? "accent" : "neutral"}>
              {rank === 1 ? "首选 #1" : `备选 #${rank}`}
            </Badge>
            <span className="truncate text-dense font-semibold">{item.courseName}</span>
            <span className="text-meta text-[var(--text-tertiary)]">{item.teacher}</span>
          </div>
          <p className="mt-1 truncate text-[11px] text-[var(--text-secondary)]">
            {item.scheduleRaw.replaceAll("<br>", " / ")}
          </p>
          <div className="mt-1.5 flex items-center gap-2">
            <span className="text-[10px] text-[var(--text-tertiary)]">志愿组:</span>
            <input
              value={item.groupKey}
              onChange={(e) => onGroupChange(item.classId, e.target.value)}
              className="min-w-0 flex-1 rounded border border-[var(--border-subtle)] bg-[var(--surface-base)] px-1.5 py-0.5 text-[11px] outline-none focus:border-[var(--accent-ink)]"
              placeholder="同组课程满员自动替补"
            />
          </div>
        </div>

        <button
          type="button"
          onClick={() => onRemove(item.classId)}
          className="rounded p-1 text-[var(--text-tertiary)] transition-colors hover:bg-red-500/10 hover:text-[var(--danger-ink)]"
          aria-label="移除课程"
        >
          <Trash2 className="h-3.5 w-3.5" />
        </button>
      </div>
    </div>
  );
}

export function VolunteerWorkbench({
  ticket,
  setTicket,
  conflicts,
  settings,
  jobName,
  setJobName,
  mode,
  setMode,
  watchIntervalMs,
  setWatchIntervalMs,
  busy,
  onSave,
}: {
  ticket: VolunteerItem[];
  setTicket: React.Dispatch<React.SetStateAction<VolunteerItem[]>>;
  conflicts: ConflictPair[];
  settings: GlobalSettings | null;
  jobName: string;
  setJobName: (v: string) => void;
  mode: "scheduled" | "watch";
  setMode: (m: "scheduled" | "watch") => void;
  watchIntervalMs: number;
  setWatchIntervalMs: (v: number) => void;
  busy: boolean;
  onSave: (armNow: boolean) => void;
}) {
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 4 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );

  const handleDragEnd = (event: DragEndEvent) => {
    const { active, over } = event;
    if (!over || active.id === over.id) return;
    setTicket((items) => {
      const oldIndex = items.findIndex((i) => i.classId === active.id);
      const newIndex = items.findIndex((i) => i.classId === over.id);
      return arrayMove(items, oldIndex, newIndex);
    });
  };

  // Compute rank inside each groupKey
  const rankMap = new Map<string, number>();
  const itemRanks = ticket.map((item) => {
    const r = (rankMap.get(item.groupKey) ?? 0) + 1;
    rankMap.set(item.groupKey, r);
    return r;
  });

  const groupCount = new Set(ticket.map((t) => t.groupKey)).size;

  return (
    <Surface className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-subtitle font-semibold">志愿组编排台</h2>
          <p className="text-meta text-[var(--text-tertiary)]">
            {groupCount} 个志愿组 · 共 {ticket.length} 个教学班 · 拖拽卡片调整优先级
          </p>
        </div>
        {ticket.length > 0 && (
          <button
            type="button"
            onClick={() => setTicket([])}
            className="text-meta text-[var(--text-tertiary)] hover:text-[var(--danger-ink)]"
          >
            清空
          </button>
        )}
      </div>

      {/* Unified Admin Fire Schedule Card */}
      <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-sunken)] p-3">
        <div className="flex items-center gap-2 text-meta font-medium text-[var(--text-secondary)]">
          <Clock className="h-3.5 w-3.5 text-[var(--accent-ink)]" />
          管理员统一开抢时间
        </div>
        <p className="mt-1 font-mono-code text-body font-semibold tabular-nums">
          {settings?.fireAt
            ? new Date(settings.fireAt).toLocaleString("zh-CN", { hour12: false })
            : "加载中..."}
        </p>
        <p className="mt-0.5 text-[11px] text-[var(--text-tertiary)]">
          所有用户共享同一开抢时间，无需手动设置；管理员自动优先发射。
        </p>
      </div>

      {/* Mode Switch & Name */}
      <div className="space-y-2">
        <input
          value={jobName}
          onChange={(e) => setJobName(e.target.value)}
          className="w-full rounded-md border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-3 py-1.5 text-dense outline-none focus:border-[var(--accent-ink)]"
          placeholder="任务名称（如：期末核心课）"
        />
        <div className="grid grid-cols-2 gap-2">
          <Button
            variant={mode === "scheduled" ? "primary" : undefined}
            onClick={() => setMode("scheduled")}
          >
            <span className="inline-flex items-center gap-1">
              <Zap className="h-3.5 w-3.5" /> 定时开抢
            </span>
          </Button>
          <Button
            variant={mode === "watch" ? "primary" : undefined}
            onClick={() => setMode("watch")}
          >
            余量捡漏
          </Button>
        </div>
        {mode === "watch" && (
          <label className="block text-meta text-[var(--text-secondary)]">
            余量轮询间隔 (ms)
            <input
              type="number"
              min={500}
              value={watchIntervalMs}
              onChange={(e) => setWatchIntervalMs(Number(e.target.value))}
              className="mt-1 w-full rounded border border-[var(--border-subtle)] bg-[var(--surface-sunken)] px-2.5 py-1 font-mono-code text-dense"
            />
          </label>
        )}
      </div>

      {/* Conflict Radar */}
      {conflicts.length > 0 ? (
        <div className="rounded-lg border border-[var(--warn-ink)]/60 bg-amber-500/10 p-2.5 text-meta text-[var(--warn-ink)]">
          <div className="flex items-center gap-1.5 font-semibold">
            <AlertTriangle className="h-3.5 w-3.5" />
            检测到 {conflicts.length} 处跨组时间冲突
          </div>
          <div className="mt-1 space-y-0.5 text-[11px]">
            {conflicts.slice(0, 4).map((cp, i) => (
              <div key={i}>
                · {cp.aName} ⇄ {cp.bName}（{cp.reason}）
              </div>
            ))}
          </div>
        </div>
      ) : ticket.length > 0 ? (
        <div className="flex items-center gap-1.5 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-2.5 py-1.5 text-[11px] text-emerald-300">
          <ShieldCheck className="h-3.5 w-3.5" /> 当前志愿单无时间冲突
        </div>
      ) : null}

      {/* Drag and Drop List */}
      {ticket.length === 0 ? (
        <div className="rounded-lg border border-dashed border-[var(--border-subtle)] p-6 text-center text-dense text-[var(--text-tertiary)]">
          从左侧点击「加入志愿」开始编排，支持拖拽调整优先级
        </div>
      ) : (
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={handleDragEnd}>
          <SortableContext
            items={ticket.map((t) => t.classId)}
            strategy={verticalListSortingStrategy}
          >
            <div className="max-h-[380px] space-y-2 overflow-y-auto pr-1">
              {ticket.map((item, idx) => (
                <SortableCard
                  key={item.classId}
                  item={item}
                  rank={itemRanks[idx]}
                  onRemove={(id) => setTicket((prev) => prev.filter((it) => it.classId !== id))}
                  onGroupChange={(id, groupKey) =>
                    setTicket((prev) => prev.map((it) => (it.classId === id ? { ...it, groupKey } : it)))
                  }
                />
              ))}
            </div>
          </SortableContext>
        </DndContext>
      )}

      {/* Actions */}
      <div className="flex flex-col gap-2 pt-1">
        <Button variant="primary" disabled={busy || ticket.length === 0} onClick={() => onSave(true)}>
          锁定志愿并武装开抢
        </Button>
        <Button disabled={busy || ticket.length === 0} onClick={() => onSave(false)}>
          仅存为草稿
        </Button>
      </div>
    </Surface>
  );
}
