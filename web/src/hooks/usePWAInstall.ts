import { useCallback, useEffect, useState } from "react";

/** The Chromium beforeinstallprompt event, as much of it as we use. */
interface BeforeInstallPromptEvent extends Event {
  prompt: () => Promise<void>;
  userChoice: Promise<{ outcome: "accepted" | "dismissed"; platform: string }>;
}

function isStandalone(): boolean {
  const standalone = window.matchMedia("(display-mode: standalone)");
  const iosStandalone = (navigator as Navigator & { standalone?: boolean }).standalone === true;
  return standalone.matches || iosStandalone;
}

function isIOS(): boolean {
  return /iPad|iPhone|iPod/.test(navigator.userAgent) && !("MSStream" in window);
}

/**
 * Tracks install availability without ever prompting on its own.
 *  - beforeinstallprompt is captured and stashed (deferred) so a user gesture can
 *    later call promptInstall() -- the install is never offered automatically.
 *  - On iOS there is no beforeinstallprompt, so we expose isIOS so the UI can
 *    explain the Share -> Add to Home Screen flow instead.
 *  - Once installed (appinstalled or running standalone) we report installed so
 *    callers can hide the entry.
 */
export function usePWAInstall() {
  const [deferred, setDeferred] = useState<BeforeInstallPromptEvent | null>(null);
  const [installed, setInstalled] = useState(false);
  const [ios, setIOS] = useState(false);

  useEffect(() => {
    setInstalled(isStandalone());
    setIOS(isIOS());

    const onPrompt = (event: Event) => {
      event.preventDefault();
      setDeferred(event as BeforeInstallPromptEvent);
    };
    const onInstalled = () => {
      setInstalled(true);
      setDeferred(null);
    };
    const onModeChange = () => setInstalled(isStandalone());

    window.addEventListener("beforeinstallprompt", onPrompt);
    window.addEventListener("appinstalled", onInstalled);
    window.matchMedia("(display-mode: standalone)").addEventListener("change", onModeChange);
    return () => {
      window.removeEventListener("beforeinstallprompt", onPrompt);
      window.removeEventListener("appinstalled", onInstalled);
      window.matchMedia("(display-mode: standalone)").removeEventListener("change", onModeChange);
    };
  }, []);

  const promptInstall = useCallback(async (): Promise<boolean> => {
    if (!deferred) return false;
    await deferred.prompt();
    const choice = await deferred.userChoice;
    if (choice.outcome === "accepted") {
      setDeferred(null);
      setInstalled(true);
    }
    return choice.outcome === "accepted";
  }, [deferred]);

  return { canInstall: deferred !== null, installed, ios, promptInstall };
}
