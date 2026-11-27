import { CheckCircle2, Circle, CircleDashed, CircleDot, Minus, Signal, SignalHigh, SignalLow, SignalMedium, XCircle, type LucideIcon } from "lucide-react";

import type { IssuePriority, IssueStatus } from "../../api/types";

/** The colours a status can be drawn in. */
type StatusColor = "muted" | "info" | "warning" | "success";

/** The columns, in the order the board reads. The server owns this list; the
 *  constant is the fallback so the board still renders before /issues/meta
 *  answers, and so the column order never depends on map iteration.
 *
 *  Keeping a copy means it can drift from the server's. `assertIssueMetaMatches`
 *  is what notices: it compares the copy with what the server says and says so
 *  in the console when they differ. */
export const ISSUE_STATUSES: IssueStatus[] = ["backlog", "todo", "in_progress", "done", "canceled"];

export const STATUS_LABELS: Record<IssueStatus, string> = {
  backlog: "Backlog",
  todo: "Todo",
  in_progress: "In Progress",
  done: "Done",
  canceled: "Canceled"
};

/** The glyph a status carries in the pickers, so a column is recognisable
 *  before its label is read -- and still labelled, never colour alone. */
export const STATUS_ICON: Record<IssueStatus, LucideIcon> = {
  backlog: CircleDashed,
  todo: Circle,
  in_progress: CircleDot,
  done: CheckCircle2,
  canceled: XCircle
};

/** The colour a status is drawn in.
 *
 *  One fact, stated once: the dot in a column header and the text beside it
 *  are the same colour, so the two presentations cannot drift apart. */
export const STATUS_COLOR: Record<IssueStatus, StatusColor> = {
  backlog: "muted",
  todo: "info",
  in_progress: "warning",
  done: "success",
  canceled: "muted"
};

/** How a colour is drawn: as the text of a label, or as the dot beside one.
 *  Status is never carried by colour alone -- every column and card shows the
 *  status in words next to it. */
const AS_TEXT: Record<StatusColor, string> = {
  muted: "text-muted",
  info: "text-info",
  warning: "text-warning",
  success: "text-success"
};

const AS_DOT: Record<StatusColor, string> = {
  muted: "bg-muted",
  info: "bg-info",
  warning: "bg-warning",
  success: "bg-success"
};

export const STATUS_TEXT: Record<IssueStatus, string> = Object.fromEntries(
  Object.entries(STATUS_COLOR).map(([status, color]) => [status, AS_TEXT[color]])
) as Record<IssueStatus, string>;

export const STATUS_DOT: Record<IssueStatus, string> = Object.fromEntries(
  Object.entries(STATUS_COLOR).map(([status, color]) => [status, AS_DOT[color]])
) as Record<IssueStatus, string>;

export const ISSUE_PRIORITIES: IssuePriority[] = ["urgent", "high", "medium", "low", "none"];

export const PRIORITY_LABELS: Record<IssuePriority, string> = {
  urgent: "Urgent",
  high: "High",
  medium: "Medium",
  low: "Low",
  none: "No priority"
};

export const PRIORITY_TEXT: Record<IssuePriority, string> = {
  urgent: "text-danger",
  high: "text-warning",
  medium: "text-info",
  low: "text-muted",
  none: "text-muted"
};

/** The glyph a priority carries, from the same lucide family as every other
 *  property icon, so priority reads as filled signal bars and never by colour
 *  alone: urgent through low are one to four bars, and an unset priority is a
 *  dash -- lucide's SignalZero is a single dot at the glyph's bottom corner,
 *  which at 14px is the invisible slot this icon set replaced. */
export const PRIORITY_ICON: Record<IssuePriority, LucideIcon> = {
  urgent: Signal,
  high: SignalHigh,
  medium: SignalMedium,
  low: SignalLow,
  none: Minus
};

export function isIssueStatus(value: string): value is IssueStatus {
  return (ISSUE_STATUSES as string[]).includes(value);
}

/** Compares the frontend's copy of the issue vocabulary with the server's.
 *
 *  The board's columns and the pickers are built from a constant, because they
 *  have to render before any request answers and their order must not depend
 *  on map iteration. The server also publishes what it accepts at
 *  /issues/meta. This compares the two once, in development, and says so in
 *  the console when they differ -- so a status added on the server shows up as
 *  a mismatch here rather than as a board that quietly cannot reach it.
 *
 *  It is not a runtime dependency: the board works without it, and the check
 *  never runs in a production build. */
export function assertIssueMetaMatches(meta: { statuses: string[]; priorities: string[] }) {
  const same = (a: string[], b: string[]) => a.length === b.length && a.every((value, index) => value === b[index]);
  if (!same(ISSUE_STATUSES, meta.statuses)) {
    console.warn(
      `[postdare] The issue statuses on the server (${meta.statuses.join(", ")}) do not match the frontend's (${ISSUE_STATUSES.join(", ")}). Update ISSUE_STATUSES in components/board/boardMeta.ts.`
    );
  }
  if (!same(ISSUE_PRIORITIES, meta.priorities)) {
    console.warn(
      `[postdare] The issue priorities on the server (${meta.priorities.join(", ")}) do not match the frontend's (${ISSUE_PRIORITIES.join(", ")}). Update ISSUE_PRIORITIES in components/board/boardMeta.ts.`
    );
  }
}
