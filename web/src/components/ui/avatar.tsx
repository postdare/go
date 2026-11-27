import * as React from "react";

import { cn } from "../../lib/utils";

/** A person's initial in a circle.
 *
 *  There is no avatar image in the product -- nobody uploads a picture of
 *  themselves -- so the initial is the whole thing. "sm" sits inline in a card
 *  or a picker row; "md" is the size a comment is signed with. */
export function InitialAvatar({
  name,
  size = "sm",
  className
}: {
  name: string;
  size?: "sm" | "md";
  className?: string;
}) {
  return (
    <span
      aria-hidden
      className={cn(
        "inline-flex shrink-0 items-center justify-center rounded-full bg-surface-2 uppercase text-ink",
        size === "md" ? "h-6 w-6 text-[10px]" : "h-4 w-4 text-[9px]",
        className
      )}
    >
      {name.slice(0, 1)}
    </span>
  );
}
