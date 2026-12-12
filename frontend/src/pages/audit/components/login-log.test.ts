import { describe, it, expect } from "vitest";
import { loginFilterParams } from "./login-log";

describe("loginFilterParams", () => {
  it("sends the time range as since and omits it for all time", () => {
    expect(loginFilterParams({ user: "alice", result: "failed", range: "7d" }).toString()).toBe(
      "user=alice&result=failed&since=7d",
    );
    expect(loginFilterParams({ user: "", result: "", range: "all" }).toString()).toBe("");
  });
});
