import { useEffect, useState } from "react";
import { NavLink, Outlet, useNavigate } from "react-router-dom";
import { GitBranch, LogOut, Moon, MoreHorizontal, Sun } from "lucide-react";

import { issueMetadata } from "../api/postdareGo";
import { AppMenu } from "../components/AppMenu";
import { assertIssueMetaMatches } from "../components/board/boardMeta";
import { Button } from "../components/ui/button";
import { Toaster } from "../components/ui/toast";
import { bottomNavItems, navItems } from "../lib/nav";
import { cn } from "../lib/utils";
import { useAuthStore } from "../store/auth";

export function AppShell() {
  const navigate = useNavigate();
  const [menuOpen, setMenuOpen] = useState(false);
  const { user, logout, theme, toggleTheme } = useAuthStore();

  // The frontend keeps its own copy of the issue statuses so the board's
  // columns can render before anything answers. This is where that copy is
  // checked against the server's -- in development only, and once, because the
  // shell is mounted for the whole signed-in app.
  useEffect(() => {
    if (!import.meta.env.DEV) return;
    let cancelled = false;
    issueMetadata()
      .then((response) => {
        if (!cancelled) assertIssueMetaMatches(response.data);
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  return (
    <div className="flex h-dvh flex-col bg-background text-ink">
      <aside className="fixed inset-y-0 left-0 z-20 hidden w-64 border-r border-border bg-surface md:block">
        <div className="flex h-14 items-center gap-2 border-b border-border px-4">
          <div className="flex h-8 w-8 items-center justify-center rounded-md bg-primary text-primary-ink">
            <GitBranch className="h-4 w-4" />
          </div>
          <div>
            <div className="text-sm font-semibold">Postdare Go</div>
            <div className="text-xs text-muted">Release console</div>
          </div>
        </div>
        <nav className="space-y-1 px-2 py-3">
          {navItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              className={({ isActive }) =>
                cn(
                  "flex h-9 items-center gap-2 rounded-md px-2.5 text-sm transition-colors",
                  // One colour utility per state rather than a base colour plus an
                  // override: which of two same-specificity utilities wins is the
                  // order they happen to have in the generated stylesheet.
                  isActive ? "bg-surface-2 text-ink" : "text-ink/70 hover:bg-surface-2 hover:text-ink"
                )
              }
            >
              <item.icon className="h-4 w-4" />
              {item.label}
            </NavLink>
          ))}
        </nav>
      </aside>

      <div className="flex min-h-0 flex-1 flex-col md:pl-64">
        <header className="z-10 flex min-h-14 shrink-0 items-center justify-between border-b border-border bg-background/95 px-4 pt-[env(safe-area-inset-top)] backdrop-blur md:min-h-14 md:px-6 md:pt-0">
          {/* Mobile: brand doubles as the app-menu trigger. */}
          <button
            type="button"
            onClick={() => setMenuOpen(true)}
            aria-label="Open menu"
            className="-mx-1 flex items-center gap-2 rounded-md px-1 py-1 transition-colors hover:bg-surface-2 md:hidden"
          >
            <span className="flex h-7 w-7 items-center justify-center rounded-md bg-primary text-primary-ink">
              <GitBranch className="h-4 w-4" />
            </span>
            <span className="font-semibold">Postdare</span>
          </button>
          <div className="hidden text-sm text-muted md:block">{user?.username ?? "admin"}</div>
          <div className="flex items-center gap-2">
            <Button variant="ghost" size="icon" onClick={toggleTheme} aria-label="Toggle theme">
              {theme === "dark" ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </Button>
            <Button
              variant="ghost"
              size="icon"
              onClick={() => {
                logout();
                navigate("/login");
              }}
              aria-label="Log out"
              className="hidden md:inline-flex"
            >
              <LogOut className="h-4 w-4" />
            </Button>
          </div>
        </header>

        <main className="mx-auto w-full min-h-0 max-w-[1680px] scrollbar-subtle flex-1 overflow-y-auto overflow-x-clip px-4 pt-5 pb-[calc(4.5rem+env(safe-area-inset-bottom))] md:px-6 md:pb-5">
          <Outlet />
        </main>

        <Toaster />

        {/* Mobile bottom navigation: four primary destinations + More. */}
        <nav className="fixed inset-x-0 bottom-0 z-20 grid grid-cols-5 border-t border-border bg-surface pb-[env(safe-area-inset-bottom)] md:hidden">
          {bottomNavItems.map((item) => (
            <NavLink
              key={item.to}
              to={item.to}
              className={({ isActive }) =>
                cn(
                  "flex h-14 flex-col items-center justify-center gap-1 text-[11px] text-muted transition-colors",
                  isActive && "text-primary"
                )
              }
            >
              <item.icon className="h-4 w-4" />
              {item.label}
            </NavLink>
          ))}
          <button
            type="button"
            onClick={() => setMenuOpen(true)}
            aria-label="More"
            className="flex h-14 flex-col items-center justify-center gap-1 text-[11px] text-muted transition-colors hover:text-ink"
          >
            <MoreHorizontal className="h-4 w-4" />
            More
          </button>
        </nav>

        <AppMenu open={menuOpen} onOpenChange={setMenuOpen} />
      </div>
    </div>
  );
}
