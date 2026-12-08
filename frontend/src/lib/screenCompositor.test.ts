import { describe, expect, it } from "vitest";
import { parseRect } from "./screenCompositor";

// The agent's damage rectangle is a wire string ("x,y,w,h") carried next to the
// JPEG. A mis-parse shows up as a patch painted in the wrong place, so the
// accepted forms are pinned here.

describe("parseRect", () => {
  it("parses the agent format", () => {
    expect(parseRect("64,32,64,64")).toEqual({ x: 64, y: 32, w: 64, h: 64 });
  });

  it("tolerates surrounding spaces", () => {
    expect(parseRect(" 0, 0, 1920, 1080 ")).toEqual({ x: 0, y: 0, w: 1920, h: 1080 });
  });

  it("treats a missing value as a full frame", () => {
    expect(parseRect(undefined)).toBeNull();
    expect(parseRect(null)).toBeNull();
    expect(parseRect("")).toBeNull();
  });

  it("rejects malformed values instead of guessing", () => {
    for (const raw of ["1,2,3", "1,2,3,4,5", "a,b,c,d", "1,2,0,4", "1,2,-3,4", "-1,2,3,4"]) {
      expect(parseRect(raw)).toBeNull();
    }
  });
});
