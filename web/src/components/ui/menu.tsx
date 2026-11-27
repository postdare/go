import { cn } from "../../lib/utils";

/** The panel a menu drops down in. One class for every menu -- the board menu,
 *  the card's right-click menu, the property pickers -- so a menu opened from
 *  one place is the same object as a menu opened from another. */
export const menuContentClass =
  "z-50 min-w-[196px] overflow-hidden rounded-md border border-border bg-surface p-1 shadow-lg shadow-black/20";

/** A row inside a menu. The disabled state is carried by opacity rather than a
 *  separate colour, so a disabled row still reads as part of the menu. */
export const menuItemClass =
  "flex h-8 cursor-pointer select-none items-center gap-2 rounded px-2 text-sm text-ink outline-none data-[highlighted]:bg-surface-2 data-[disabled]:opacity-45";

/** A row that opens a submenu, which is highlighted while it is open. */
export function menuSubTriggerClass(extra?: string) {
  return cn(menuItemClass, "data-[state=open]:bg-surface-2", extra);
}

/** A rule between groups of rows. */
export const menuSeparatorClass = "my-1 h-px bg-border";
