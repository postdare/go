import * as React from "react";
import * as Dialog from "@radix-ui/react-dialog";

import { cn } from "../../lib/utils";

/** The dim behind a modal. One class for every dialog, so the one opened from
 *  the board reads as the same object as the one opened from the app menu. */
export const dialogOverlayClass = "fixed inset-0 z-40 bg-black/50";

/** The centred panel: the same padding, border and shadow everywhere a dialog
 *  is a centred panel. The two dialogs with a shape of their own -- the
 *  composer and the mobile sheet -- keep their own content class and only
 *  borrow the overlay. */
export const dialogContentClass =
  "fixed left-1/2 top-1/2 z-50 -translate-x-1/2 -translate-y-1/2 rounded-xl border border-border bg-surface p-4 shadow-xl focus:outline-none";

/** The panel's width. Kept separate from the rest of the content class so a
 *  wider dialog does not have to repeat every other rule. */
function dialogWidthClass(width?: number) {
  return `w-[min(${width ?? 420}px,calc(100vw-2rem))]`;
}

export function DialogOverlay({ className }: { className?: string }) {
  return <Dialog.Overlay className={cn(dialogOverlayClass, className)} />;
}

export function DialogContent({ className, ...props }: React.ComponentPropsWithoutRef<typeof Dialog.Content>) {
  return <Dialog.Content className={cn(dialogContentClass, dialogWidthClass(), className)} {...props} />;
}

/** A modal: a panel with a title, an optional explanation, a body and its
 *  buttons.
 *
 *  The dialog owns its open state and only ever asks to be closed -- the
 *  overlay, Escape and the browser's own dismissal all arrive the same way --
 *  so no caller has to reimplement Radix's close handling. */
export function DialogShell({
  open,
  onClose,
  title,
  description,
  children,
  footer,
  width,
  className
}: {
  open: boolean;
  onClose: () => void;
  title?: React.ReactNode;
  description?: React.ReactNode;
  children?: React.ReactNode;
  footer?: React.ReactNode;
  /** Panel width in pixels; the panel is still capped by the viewport. */
  width?: number;
  className?: string;
}) {
  return (
    <Dialog.Root open={open} onOpenChange={(next) => (next ? undefined : onClose())}>
      <Dialog.Portal>
        <DialogOverlay />
        <Dialog.Content className={cn(dialogContentClass, dialogWidthClass(width), className)}>
          {title ? <Dialog.Title className="text-sm font-semibold text-ink">{title}</Dialog.Title> : null}
          {description ? <Dialog.Description className="mt-2 text-sm text-muted">{description}</Dialog.Description> : null}
          {children ? <div className="mt-3 space-y-3">{children}</div> : null}
          {footer ? <div className="mt-4 flex justify-end gap-2">{footer}</div> : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
