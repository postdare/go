import * as React from "react";

import { cn } from "../../lib/utils";

/** The tones a badge can carry.
 *
 *  The first six are the states of a deployment: a task is pending, running,
 *  successful, failed, cancelled or rolled back. The next three are the
 *  severities a report finding can carry, which are a different question --
 *  how bad, not what happened -- and are given their own names so that the two
 *  vocabularies cannot be mixed up. "skipped" is a stage or report that did not
 *  run, which is neither a success nor a failure. */
const variants = {
  success: "border-success/35 bg-success/15 text-success",
  failed: "border-danger/35 bg-danger/15 text-danger",
  running: "border-info/35 bg-info/15 text-info",
  pending: "border-warning/35 bg-warning/15 text-warning",
  canceled: "border-muted/35 bg-muted/10 text-muted",
  rollbacked: "border-accent/35 bg-accent/15 text-accent",
  skipped: "border-dashed border-muted/35 bg-muted/5 text-muted",
  high: "border-danger/35 bg-danger/15 text-danger",
  medium: "border-warning/35 bg-warning/15 text-warning",
  low: "border-info/35 bg-info/15 text-info",
  default: "border-border bg-surface-2 text-muted"
} as const;

export type BadgeTone = keyof typeof variants;

export function Badge({ className, tone = "default", ...props }: React.HTMLAttributes<HTMLSpanElement> & { tone?: BadgeTone }) {
  return (
    <span
      className={cn(
        "inline-flex h-6 items-center rounded-full border px-2 text-xs font-medium leading-none",
        variants[tone],
        className
      )}
      {...props}
    />
  );
}

/** The tone a deployment state is shown in.
 *
 *  A table rather than a chain of comparisons, so a state nobody thought of
 *  falls to the default instead of inheriting the one above it. */
const TONE_BY_STATUS: Record<string, BadgeTone> = {
  success: "success",
  failed: "failed",
  running: "running",
  pending: "pending",
  canceled: "canceled",
  rollbacked: "rollbacked",
  skipped: "skipped"
};

export function statusTone(status?: string): BadgeTone {
  if (!status) return "default";
  return TONE_BY_STATUS[status] ?? "default";
}

/** The tone a yes-or-no fact is shown in: green when it holds, and either quiet
 *  or red when it does not, depending on whether the failure matters. The
 *  wording belongs to the caller -- "enabled", "valid", "handled" -- but the
 *  colours are the same everywhere.
 *
 *  `off` says how a false fact reads: quiet for a switch that is simply off,
 *  red for a check that failed. */
export function booleanTone(value: boolean, off: BadgeTone = "default"): BadgeTone {
  return value ? "success" : off;
}
