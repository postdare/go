import { Download, Share } from "lucide-react";

import { Button } from "./ui/button";
import { usePWAInstall } from "../hooks/usePWAInstall";

/**
 * The install entry point for the app. Renders nothing once the app is running
 * standalone (or installed), a prompt button when Chromium has deferred a
 * beforeinstallprompt event, and an explanatory hint on iOS where the browser
 * owns the flow. It never prompts on its own -- only on a user click.
 */
export function PWAInstall({ variant = "menu" }: { variant?: "menu" | "card" }) {
  const { canInstall, installed, ios, promptInstall } = usePWAInstall();

  if (installed) return null;

  if (canInstall) {
    return (
      <Button
        variant="ghost"
        className={variant === "card" ? "w-full justify-start" : "h-10 w-full justify-start rounded-md px-2.5"}
        onClick={() => void promptInstall()}
      >
        <Download className="h-4 w-4" />
        Install app
      </Button>
    );
  }

  if (ios) {
    return (
      <div className={variant === "card" ? "flex items-start gap-2 text-sm text-muted" : "flex items-start gap-2.5 px-2.5 py-2 text-sm text-muted"}>
        <Share className="mt-0.5 h-4 w-4 shrink-0" />
        <span>
          To install, tap <span className="font-medium text-ink">Share</span> then{" "}
          <span className="font-medium text-ink">Add to Home Screen</span>.
        </span>
      </div>
    );
  }

  return null;
}
