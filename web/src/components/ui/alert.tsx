import type { ReactNode } from "react";

import { cn } from "../../lib/utils";

const toneClass = {
  danger: "border-danger/30 bg-danger/10 text-danger",
  success: "border-success/30 bg-success/10 text-success"
} as const;

export type AlertTone = keyof typeof toneClass;

/** A message about the state of the thing around it.
 *
 *  Inline rather than a toast, because the form that failed is still on screen
 *  and the user has to read it and then change something. It is one component
 *  so that "something went wrong" looks the same wherever it is said -- it used
 *  to come in three versions, one of which had no border and all but vanished
 *  against the dark background. */
export function Alert({ tone = "danger", className, children }: { tone?: AlertTone; className?: string; children: ReactNode }) {
  return <div className={cn("rounded-md border px-3 py-2 text-sm", toneClass[tone], className)}>{children}</div>;
}
