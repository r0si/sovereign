import { describe, expect, it } from "vitest";
import { isRecoverableSessionEnd, shouldAutoReconnect } from "./reconnect";

describe("isRecoverableSessionEnd", () => {
  it.each(["peer_timeout", "agent_closed", "operator_closed"])(
    "allows reconnection after %s",
    (reason) => {
      expect(isRecoverableSessionEnd(reason)).toBe(true);
    },
  );

  it.each([
    "operator_stop",
    "agent_stop",
    "session_expired",
    "duplicate_agent_socket",
    "server_shutdown",
    "unknown",
    "",
    "PEER_TIMEOUT",
  ])("does not reconnect after %j", (reason) => {
    expect(isRecoverableSessionEnd(reason)).toBe(false);
  });
});

describe("shouldAutoReconnect", () => {
  it.each([
    { recoverable: true, attempted: false, stopping: false, expected: true },
    { recoverable: true, attempted: true, stopping: false, expected: false },
    { recoverable: true, attempted: false, stopping: true, expected: false },
    { recoverable: true, attempted: true, stopping: true, expected: false },
    { recoverable: false, attempted: false, stopping: false, expected: false },
    { recoverable: false, attempted: true, stopping: false, expected: false },
    { recoverable: false, attempted: false, stopping: true, expected: false },
    { recoverable: false, attempted: true, stopping: true, expected: false },
  ])(
    "returns $expected for recoverable=$recoverable attempted=$attempted stopping=$stopping",
    ({ recoverable, attempted, stopping, expected }) => {
      expect(shouldAutoReconnect({ recoverable, attempted, stopping })).toBe(expected);
    },
  );
});
