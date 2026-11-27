import React, { useEffect } from "react";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider } from "react-router-dom";

import { router } from "./router/AppRouter";
import { useAuthStore } from "./store/auth";
import "./styles/index.css";

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      refetchOnWindowFocus: false,
      retry: 1
    }
  }
});

/** Theme colours that match the manifest, swapped with the theme so the browser
 *  chrome and the PWA title bar stay in sync. */
const THEME_COLOR = {
  dark: "#202023",
  light: "#fdfdfd"
} as const;

function ThemeSync() {
  const theme = useAuthStore((state) => state.theme);
  useEffect(() => {
    document.documentElement.classList.toggle("dark", theme === "dark");
    const meta = document.querySelector('meta[name="theme-color"]');
    meta?.setAttribute("content", THEME_COLOR[theme]);
  }, [theme]);
  return <RouterProvider router={router} />;
}

// Service worker: registered only in production so local development keeps the
// freshest code with no cache layer. The register call happens after load so it
// never competes with first paint, and a failure is logged, never fatal.
if (import.meta.env.PROD && "serviceWorker" in navigator) {
  window.addEventListener("load", () => {
    navigator.serviceWorker.register("/sw.js").catch((error) => {
      console.error("[PWA] Service worker registration failed:", error);
    });
  });
}

ReactDOM.createRoot(document.getElementById("root")!).render(
  <React.StrictMode>
    <QueryClientProvider client={queryClient}>
      <ThemeSync />
    </QueryClientProvider>
  </React.StrictMode>
);
