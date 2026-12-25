export type ParsedSlot = {
  day: number; // 1..7 (Mon..Sun)
  startPeriod: number; // 1..12
  endPeriod: number; // 1..12
  weekLabel: string;
  weekMask: number;
};

const DAY_MAP: Record<string, number> = {
  一: 1,
  二: 2,
  三: 3,
  四: 4,
  五: 5,
  六: 6,
  日: 7,
  天: 7,
};

export const DAY_LABELS = ["周一", "周二", "周三", "周四", "周五", "周六", "周日"] as const;

export function parseScheduleSlots(raw: string): ParsedSlot[] {
  if (!raw) return [];
  const norm = raw
    .replaceAll("<br/>", "<br>")
    .replaceAll("<br />", "<br>")
    .replaceAll("＋", "<br>")
    .replaceAll("+", "<br>");
  const parts = norm.split("<br>");
  const slots: ParsedSlot[] = [];

  for (const rawPart of parts) {
    const p = rawPart.trim();
    if (!p) continue;

    const dayMatch = p.match(/(?:星期|周)([一二三四五六日天])/);
    if (!dayMatch) continue;
    const day = DAY_MAP[dayMatch[1]] ?? 0;
    if (day === 0) continue;

    let weekMask = 0;
    let weekLabel = "1-20周";
    const wm = p.match(/(\d+)(?:-(\d+))?(单|双)?周/);
    if (wm) {
      const start = Number(wm[1]);
      const end = wm[2] ? Number(wm[2]) : start;
      const parity = wm[3] ?? "";
      weekLabel = wm[2] ? `${start}-${end}${parity}周` : `${start}${parity}周`;
      for (let w = start; w <= end && w <= 30; w++) {
        if (parity === "单" && w % 2 === 0) continue;
        if (parity === "双" && w % 2 === 1) continue;
        weekMask |= 1 << w;
      }
    } else {
      for (let w = 1; w <= 20; w++) weekMask |= 1 << w;
    }

    let startPeriod = 0;
    let endPeriod = 0;
    const pm = p.match(/(\d+)(?:-(\d+))?节/);
    if (pm) {
      startPeriod = Number(pm[1]);
      endPeriod = pm[2] ? Number(pm[2]) : startPeriod;
    } else {
      const sm = p.match(/(\d+)-(\d+)$/);
      if (sm) {
        startPeriod = Number(sm[1]);
        endPeriod = Number(sm[2]);
      }
    }
    if (startPeriod <= 0 || endPeriod <= 0) continue;

    slots.push({
      day,
      startPeriod: Math.max(1, Math.min(12, startPeriod)),
      endPeriod: Math.max(1, Math.min(12, Math.max(startPeriod, endPeriod))),
      weekLabel,
      weekMask,
    });
  }
  return slots;
}

export function slotsOverlap(a: ParsedSlot[], b: ParsedSlot[]): boolean {
  for (const sa of a) {
    for (const sb of b) {
      if (sa.day !== sb.day) continue;
      if ((sa.weekMask & sb.weekMask) === 0) continue;
      const periodOverlap = sa.startPeriod <= sb.endPeriod && sb.startPeriod <= sa.endPeriod;
      if (periodOverlap) return true;
    }
  }
  return false;
}
