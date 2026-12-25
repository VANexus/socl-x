#!/usr/bin/env python3
"""Import the real reconnaissance snapshot into SQLite for audit and reuse."""

import json
import sqlite3
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DB = ROOT / "recon" / "observations.db"

SCHEMA = """
CREATE TABLE IF NOT EXISTS course_observations (
  id INTEGER PRIMARY KEY,
  category TEXT NOT NULL,
  course_code TEXT NOT NULL,
  course_name TEXT NOT NULL,
  teacher TEXT,
  class_id TEXT NOT NULL,
  schedule TEXT,
  room TEXT,
  capacity INTEGER,
  seats INTEGER,
  conflict TEXT,
  observed_at TEXT NOT NULL,
  UNIQUE(category, class_id, observed_at)
);
CREATE TABLE IF NOT EXISTS jobs (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  fire_at TEXT NOT NULL,
  status TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS job_targets (
  id INTEGER PRIMARY KEY,
  job_id INTEGER NOT NULL,
  priority INTEGER NOT NULL,
  group_key TEXT NOT NULL,
  class_id TEXT NOT NULL,
  endpoint TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  UNIQUE(job_id, group_key)
);
CREATE TABLE IF NOT EXISTS attempts (
  id INTEGER PRIMARY KEY,
  job_id INTEGER NOT NULL,
  target_id TEXT NOT NULL,
  requested_at TEXT NOT NULL,
  success INTEGER NOT NULL,
  message TEXT
);
"""

categories = {
    "bxxk": "学科基础/专业必修",
    "xxxk": "专业选修",
    "ggxxkxk": "通识课",
    "bxqjhxk": "专业内计划",
    "knjxk": "专业内跨年级",
}

conn = sqlite3.connect(DB)
conn.executescript(SCHEMA)

count = 0
for stem, category in categories.items():
    payload = json.loads((ROOT / "recon" / "api" / f"{stem}.json").read_text())
    observed_at = payload["observedAt"]
    for row in payload["rows"]:
        conn.execute(
            """INSERT OR IGNORE INTO course_observations
               (category, course_code, course_name, teacher, class_id, schedule, room,
                capacity, seats, conflict, observed_at)
               VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)""",
            (
                category,
                row.get("kch"),
                row.get("kcmc"),
                row.get("skls"),
                row.get("jx0404id"),
                row.get("sksj"),
                row.get("skdd"),
                int(row["xxrs"]) if str(row.get("xxrs", "")).isdigit() else None,
                int(row["syrs"]) if str(row.get("syrs", "")).isdigit() else None,
                row.get("ctsm"),
                observed_at,
            ),
        )
        count += 1

status = json.loads((ROOT / "recon" / "api" / "deployed-status.json").read_text())
now = datetime.now(timezone.utc).isoformat()
conn.execute(
    "INSERT OR REPLACE INTO jobs (id, name, fire_at, status, created_at) VALUES (1, ?, ?, ?, ?)",
    ("2026-12-24 第二轮选课", status["fireAt"], "armed" if status["armed"] else status.get("fired") and "fired" or "unknown", now),
)
for priority, target in enumerate(status["targets"], start=1):
    conn.execute(
        """INSERT OR IGNORE INTO job_targets
           (job_id, priority, group_key, class_id, endpoint, status)
           VALUES (1, ?, ?, ?, ?, 'pending')""",
        (priority, target["group"], target["id"], target["endpoint"]),
    )

conn.commit()
actual = conn.execute("SELECT COUNT(*) FROM course_observations").fetchone()[0]
assert actual >= count, (actual, count)
print(f"database={DB} observations={actual} targets={len(status['targets'])}")
