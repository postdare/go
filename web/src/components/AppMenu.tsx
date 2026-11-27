import * as Dialog from "@radix-ui/react-dialog";
import { GitBranch, LogOut, Moon, Sun, X } from "lucide-react";
import { NavLink, useNavigate } from "react-router-dom";

import { PWAInstall } from "./PWAInstall";
import { Button } from "./ui/button";
import { DialogOverlay } from "./ui/dialog";
import { navItems } from "../lib/nav";
import { cn } from "../lib/utils";
import { useAuthStore } from "../store/auth";

/**
 * The mobile app menu, a Linear-style bottom sheet built on Radix Dialog so it
 * gets focus trapping, Escape-to-close, overlay-click dismissal and body scroll
 * locking for free. Only the presentation is ours: rounded top, safe-area
 * padding, and a slide-up that respects prefers-reduced-motion.
 */
export function AppMenu({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const navigate = useNavigate();
  const { theme, toggleTheme, logout } = useAuthStore();

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <DialogOverlay className="sheet-overlay backdrop-blur-[2px]" />
        <Dialog.Content className="sheet-content fixed inset-x-0 bottom-0 z-50 rounded-t-2xl border-t border-border bg-surface pb-[env(safe-area-inset-bottom)] outline-none shadow-2xl">
          <Dialog.Title className="sr-only">Postdare menu</Dialog.Title>
          <Dialog.Description className="sr-only">Application navigation, theme and account</Dialog.Description>

          <div className="mx-auto mt-2 h-1 w-10 rounded-full bg-border" aria-hidden />
          <div className="flex items-center gap-3 px-4 pb-2 pt-3">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-primary text-primary-ink">
              <GitBranch className="h-4 w-4" />
            </div>
            <div className="min-w-0 flex-1">
              <div className="text-sm font-semibold leading-tight">Postdare</div>
              <div className="text-xs text-muted">Release console</div>
            </div>
            <Dialog.Close asChild>
              <Button variant="ghost" size="icon" aria-label="Close menu">
                <X className="h-4 w-4" />
              </Button>
            </Dialog.Close>
          </div>

          <nav className="px-2 pb-1">
            {navItems.map((item) => (
              <NavLink
                key={item.to}
                to={item.to}
                onClick={() => onOpenChange(false)}
                className={({ isActive }) =>
                  cn(
                    "flex h-11 items-center gap-3 rounded-lg px-3 text-sm transition-colors",
                    isActive ? "bg-surface-2 font-medium text-ink" : "text-ink/75 hover:bg-surface-2 hover:text-ink"
                  )
                }
              >
                <item.icon className="h-4 w-4" />
                {item.label}
              </NavLink>
            ))}
          </nav>

          <div className="mx-4 my-2 border-t border-border" aria-hidden />

          <div className="px-2 pb-3">
            <button
              type="button"
              onClick={toggleTheme}
              className="flex h-11 w-full items-center gap-3 rounded-lg px-3 text-sm text-ink/75 transition-colors hover:bg-surface-2 hover:text-ink"
            >
              {theme === "dark" ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
              <span className="flex-1 text-left">{theme === "dark" ? "Light mode" : "Dark mode"}</span>
              <span className="text-xs text-muted">Switch</span>
            </button>
            <PWAInstall variant="menu" />
            <button
              type="button"
              onClick={() => {
                logout();
                navigate("/login");
              }}
              className="flex h-11 w-full items-center gap-3 rounded-lg px-3 text-sm text-danger transition-colors hover:bg-surface-2"
            >
              <LogOut className="h-4 w-4" />
              Log out
            </button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
