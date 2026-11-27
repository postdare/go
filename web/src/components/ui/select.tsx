import * as React from "react";

import { cn } from "../../lib/utils";

/** A native dropdown.
 *
 *  Native rather than a styled listbox on purpose: a select is the one control
 *  the browser already makes keyboard- and screen-reader-correct, and every
 *  app of its own would be a worse copy of it. What it needed was one place to
 *  keep the styling -- the four copies that existed did not agree, and two of
 *  them left the text colour to the browser, which is unreadable in the dark
 *  theme. */
export const Select = React.forwardRef<HTMLSelectElement, React.SelectHTMLAttributes<HTMLSelectElement>>(
  function Select({ className, ...props }, ref) {
    return (
      <select
        ref={ref}
        className={cn(
          "h-9 w-full rounded-lg border border-border bg-background px-2 text-sm text-ink outline-none transition-colors focus-visible:border-primary focus-visible:ring-2 focus-visible:ring-primary/65",
          className
        )}
        {...props}
      />
    );
  }
);
