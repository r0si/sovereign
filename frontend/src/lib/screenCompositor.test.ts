import { describe, expect, it } from "vitest";
import { clampPatch, parseRect } from "./screenCompositor";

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

// A patch is painted into the accumulated frame. A rect that no longer fits the
// canvas (the target changed resolution mid-stream) must be clipped, never drawn
// past the edge.
describe("clampPatch", () => {
  it("keeps an in-bounds rect as it is", () => {
    expect(clampPatch({ x: 64, y: 32, w: 64, h: 64 }, 640, 480)).toEqual({ x: 64, y: 32, w: 64, h: 64 });
  });

  it("clips a rect that runs past the right and bottom edges", () => {
    expect(clampPatch({ x: 600, y: 440, w: 64, h: 64 }, 640, 480)).toEqual({ x: 600, y: 440, w: 40, h: 40 });
  });

  it("drops a rect that starts outside the frame", () => {
    expect(clampPatch({ x: 700, y: 32, w: 64, h: 64 }, 640, 480)).toBeNull();
  });

  it("drops a rect against a canvas with no extent", () => {
    expect(clampPatch({ x: 0, y: 0, w: 64, h: 64 }, 0, 480)).toBeNull();
    expect(clampPatch({ x: 0, y: 0, w: 64, h: 64 }, 640, 0)).toBeNull();
  });
});
