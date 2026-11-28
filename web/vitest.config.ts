import { defineConfig } from "vitest/config";

/** The test configuration, kept out of vite.config.ts on purpose.
 *
 *  vite.config.ts belongs to the dev server: its port and its /api proxy are
 *  what a developer talks to. The tests want neither -- they run in Node,
 *  with no server and no proxy -- so they get a configuration of their own.
 *  A separate file also means a change to the dev proxy cannot quietly
 *  change what the tests do, and the tests cannot quietly break the dev
 *  server. */
export default defineConfig({
  test: {
    /** Node, not a browser.
     *
     *  The three things the tests lock down -- the time formatting, the
     *  status-to-tone mapping, and the API client's error branches -- are
     *  decided by plain functions and by the platform's own Intl and fetch.
     *  Node has both. A DOM would only add a dependency and a second set of
     *  answers (jsdom's Intl is the host's Intl, but its location object
     *  behaves differently enough to need its own workarounds) without
     *  making any of these assertions truer. */
    environment: "node",

    /** Runs before every test file is imported.
     *
     *  The auth store resolves its storage when it is created, which is
     *  when it is first imported -- so the storage has to exist before the
     *  imports run, and a setup file is the only thing early enough. */
    setupFiles: ["./src/test/setup.ts"],

    /** Only the test files. A pattern that matched the whole tree would
     *  pick up nothing today, and would quietly start picking up source
     *  files the day someone adds a name that fits. */
    include: ["src/**/*.{test,spec}.{ts,tsx}"],

    /** The rules are worth more than the speed, but a fast loop is what
     *  keeps people running them. */
    reporters: ["default"],

    /** Fail the run when a test file throws at import time, rather than
     *  letting the file be reported as an empty suite. */
    passWithNoTests: false
  }
});
