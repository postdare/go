import { describe, expect, it } from "vitest";

import { type BadgeTone, booleanTone, statusTone } from "./badge";

/** The states a deployment can be in, and the tone each one is shown in.
 *
 *  This table is the rule. The code next to it is the rule too, and this
 *  file is the check that they still agree -- so the expected values are
 *  written out here on purpose, rather than read back out of the source.
 *  A test that recomputes the answer from the same table proves nothing. */
const DEPLOYMENT_TONES: Record<string, BadgeTone> = {
  success: "success",
  failed: "failed",
  running: "running",
  pending: "pending",
  canceled: "canceled",
  rollbacked: "rollbacked",
  skipped: "skipped"
};

describe("statusTone", () => {
  it("gives every deployment state its own tone", () => {
    for (const [status, tone] of Object.entries(DEPLOYMENT_TONES)) {
      expect(statusTone(status), `status ${status}`).toBe(tone);
    }
  });

  it("covers the states the server can produce", () => {
    // The server's vocabulary, from internal/model/models.go: a task is
    // pending, running, successful, failed, cancelled or rolled back; a
    // stage and a report may also be skipped. A state the server can produce
    // and the badge does not know about would be drawn in the default grey,
    // which reads as "nothing to see here" for a state that does matter.
    const serverStates = [
      "pending",
      "running",
      "success",
      "failed",
      "canceled",
      "rollbacked",
      "skipped"
    ];

    for (const status of serverStates) {
      expect(statusTone(status), `status ${status}`).not.toBe("default");
    }
  });

  it("does not give two deployment states the same tone", () => {
    // Each state has to be told apart from the others by colour alone.
    // The tones are read out of the *implementation* here, not out of the
    // expected table above -- a table checked against itself would pass
    // even when the code has copied one state's tone onto another.
    const tones = Object.keys(DEPLOYMENT_TONES).map((status) => statusTone(status));

    expect(new Set(tones).size).toBe(tones.length);
  });

  it("keeps skipped apart from a failure", () => {
    // A skipped stage did not run. It is neither a success nor a failure,
    // and it must not be drawn as either.
    expect(statusTone("skipped")).not.toBe(statusTone("failed"));
    expect(statusTone("skipped")).not.toBe(statusTone("success"));
  });

  it("falls back to the default for a state nobody thought of", () => {
    // The point of the table over a chain of comparisons: an unknown state
    // lands on the default rather than inheriting the one above it.
    expect(statusTone("something-new")).toBe("default");
    expect(statusTone("SUCCESS")).toBe("default");
    expect(statusTone("")).toBe("default");
  });

  it("falls back to the default when there is no state at all", () => {
    expect(statusTone(undefined)).toBe("default");
    expect(statusTone("")).toBe("default");
  });
});

describe("booleanTone", () => {
  it("is green when the fact holds", () => {
    expect(booleanTone(true)).toBe("success");
  });

  it("is quiet by default when the fact does not hold", () => {
    expect(booleanTone(false)).toBe("default");
  });

  it("is red when the caller says the failure matters", () => {
    expect(booleanTone(false, "failed")).toBe("failed");
    expect(booleanTone(true, "failed")).toBe("success");
  });
});
