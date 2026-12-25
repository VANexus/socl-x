"use client";

import { useMemo } from "react";
import { DAY_LABELS, parseScheduleSlots, slotsOverlap } from "@/lib/schedule";
import type { Course } from "@/lib/types";

export type VolunteerItem = Course & { groupKey: string };

const GROUP_COLORS = [
  "border-blue-500/60 bg-blue-500/15 text-blue-200",
  "border-emerald-500/60 bg-emerald-500/15 text-emerald-200",
  "border-amber-500/60 bg-amber-500/15 text-amber-200",
  "border-violet-500/60 bg-violet-500/15 text-violet-200",
  "border-cyan-500/60 bg-cyan-500/15 text-cyan-200",
  "border-rose-500/60 bg-rose-500/15 text-rose-200",
];

export function WeeklyTimetable({
  ticket,
  hoveredCourse,
}: {
  ticket: VolunteerItem[];
  hoveredCourse: Course | null;
}) {
  const periods = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];

  const { blocks, groupColorMap } = useMemo(() => {
    const colorMap = new Map<string, string>();
    let idx = 0;
    const allBlocks: Array<{
      item: VolunteerItem;
      day: number;
      startPeriod: number;
      endPeriod: number;
      weekLabel: string;
      conflict: boolean;
      rank: number;
    }> = [];

    const groupCount = new Map<string, number>();
    const parsedTicket = ticket.map((item) => {
      if (!colorMap.has(item.groupKey)) {
        colorMap.set(item.groupKey, GROUP_COLORS[idx % GROUP_COLORS.length]);
        idx++;
      }
      const rank = (groupCount.get(item.groupKey) ?? 0) + 1;
      groupCount.set(item.groupKey, rank);
      return { item, rank, slots: parseScheduleSlots(item.scheduleRaw) };
    });

    for (let i = 0; i < parsedTicket.length; i++) {
      const a = parsedTicket[i];
      const conflict = parsedTicket.some(
        (b, j) => i !== j && b.item.groupKey !== a.item.groupKey && slotsOverlap(a.slots, b.slots),
      );
      for (const s of a.slots) {
        allBlocks.push({
          item: a.item,
          day: s.day,
          startPeriod: s.startPeriod,
          endPeriod: s.endPeriod,
          weekLabel: s.weekLabel,
          conflict,
          rank: a.rank,
        });
      }
    }
    return { blocks: allBlocks, groupColorMap: colorMap };
  }, [ticket]);

  const ghostSlots = useMemo(
    () => (hoveredCourse ? parseScheduleSlots(hoveredCourse.scheduleRaw) : []),
    [hoveredCourse],
  );

  return (
    <div className="overflow-x-auto">
      <div className="min-w-[540px]">
        <div className="grid grid-cols-[2.5rem_repeat(7,minmax(0,1fr))] gap-1 pb-1.5 text-center text-[11px] font-medium text-[var(--text-tertiary)]">
          <div />
          {DAY_LABELS.map((d) => (
            <div key={d}>{d}</div>
          ))}
        </div>

        <div className="relative grid grid-cols-[2.5rem_repeat(7,minmax(0,1fr))] gap-1">
          {periods.map((p) => (
            <div key={`row-${p}`} className="contents">
              <div className="flex h-8 items-center justify-center rounded bg-[var(--surface-sunken)] font-mono-code text-[10px] text-[var(--text-tertiary)]">
                {p}
              </div>
              {DAY_LABELS.map((_, dayIdx) => {
                const day = dayIdx + 1;
                const cellBlocks = blocks.filter(
                  (b) => b.day === day && b.startPeriod <= p && p <= b.endPeriod,
                );
                const hasGhost = ghostSlots.some(
                  (g) => g.day === day && g.startPeriod <= p && p <= g.endPeriod,
                );
                const isGhostStart = ghostSlots.some((g) => g.day === day && g.startPeriod === p);
                const firstBlock = cellBlocks[0];
                const isStart = firstBlock && firstBlock.startPeriod === p;

                return (
                  <div
                    key={`${day}-${p}`}
                    className={`relative h-8 rounded border transition-all duration-150 ${
                      firstBlock
                        ? firstBlock.conflict
                          ? "animate-pulse border-[var(--danger-ink)] bg-red-500/20 text-red-200"
                          : groupColorMap.get(firstBlock.item.groupKey) ?? "border-[var(--border-subtle)]"
                        : hasGhost
                          ? "border-dashed border-[var(--accent-ink)] bg-[var(--accent-ink)]/15"
                          : "border-[var(--border-subtle)]/40 bg-[var(--surface-sunken)]/50"
                    }`}
                  >
                    {isStart && firstBlock && (
                      <div className="truncate px-1 pt-0.5 text-[10px] font-medium leading-tight">
                        {firstBlock.rank > 1 ? `备${firstBlock.rank} ` : ""}
                        {firstBlock.item.courseName}
                      </div>
                    )}
                    {!firstBlock && isGhostStart && hoveredCourse && (
                      <div className="truncate px-1 pt-0.5 text-[10px] font-medium text-[var(--accent-ink)]">
                        预览: {hoveredCourse.courseName}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          ))}
        </div>
      </div>
      <p className="mt-2 text-[11px] text-[var(--text-tertiary)]">
        提示：鼠标悬停左侧课程卡片即可在课表上实时预览落位；同志愿组内课程互为替补，不计冲突。
      </p>
    </div>
  );
}
