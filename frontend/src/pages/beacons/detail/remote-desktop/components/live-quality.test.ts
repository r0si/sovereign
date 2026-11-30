import { describe, expect, it } from "vitest";
import {
  nextVideoQuality,
  type LiveVideoSample,
  type QualityControllerState,
} from "./live-quality";

const goodSample: LiveVideoSample = {
  fps: 30,
  bitrateKbps: 2000,
  lossPct: 0,
  droppedFrames: 0,
  jitterMs: 5,
  rttMs: 50,
  width: 1920,
  height: 1080,
};

function state(overrides: Partial<QualityControllerState> = {}): QualityControllerState {
  return {
    bitrateKbps: 8000,
    fps: 30,
    goodWindows: 0,
    badWindows: 0,
    lastChangeAt: 0,
    ...overrides,
  };
}

describe("nextVideoQuality", () => {
  it.each([
    { reason: "packet loss", sample: { lossPct: 6 } },
    { reason: "dropped frames", sample: { droppedFrames: 61 } },
    { reason: "round-trip time", sample: { rttMs: 251 } },
  ])("immediately degrades bitrate and FPS for a bad $reason window", ({ sample }) => {
    const previous = state({ goodWindows: 4, badWindows: 2 });

    const next = nextVideoQuality(previous, 8000, { ...goodSample, ...sample }, 10_000);

    expect(next).toEqual({
      bitrateKbps: 6000,
      fps: 15,
      goodWindows: 0,
      badWindows: 3,
      lastChangeAt: 10_000,
    });
  });

  it("rounds a 25 percent reduction down to a multiple of 100", () => {
    const next = nextVideoQuality(state({ bitrateKbps: 2500 }), 8000, { ...goodSample, lossPct: 10 }, 10_000);

    expect(next.bitrateKbps).toBe(1800);
  });

  it("raises bitrate by 10 percent after five consecutive good windows", () => {
    const previous = state({ bitrateKbps: 2000, fps: 15, goodWindows: 4 });

    const next = nextVideoQuality(previous, 8000, goodSample, 10_000);

    expect(next).toEqual({
      bitrateKbps: 2200,
      fps: 15,
      goodWindows: 0,
      badWindows: 0,
      lastChangeAt: 10_000,
    });
  });

  it("rounds a 10 percent increase up to a multiple of 100", () => {
    const previous = state({ bitrateKbps: 2500, fps: 15, goodWindows: 4 });

    const next = nextVideoQuality(previous, 8000, goodSample, 10_000);

    expect(next.bitrateKbps).toBe(2800);
  });

  it("keeps accumulating good windows at the ceiling before restoring 30 FPS", () => {
    const atFive = nextVideoQuality(
      state({ fps: 15, goodWindows: 4 }),
      8000,
      goodSample,
      10_000,
    );

    expect(atFive).toEqual(state({ fps: 15, goodWindows: 5 }));

    let atEight = atFive;
    for (let i = 0; i < 3; i++) {
      atEight = nextVideoQuality(atEight, 8000, goodSample, 20_000);
    }
    expect(atEight).toEqual(state({ lastChangeAt: 20_000 }));
  });

  it("restores 30 FPS after eight good windows at the bitrate ceiling", () => {
    const previous = state({ fps: 15, goodWindows: 7 });

    const next = nextVideoQuality(previous, 8000, goodSample, 10_000);

    expect(next).toEqual(state({ lastChangeAt: 10_000 }));
  });

  it("does not reset the FPS recovery window when the ceiling prevents a bitrate increase", () => {
    const previous = state({ fps: 15, goodWindows: 6 });

    const next = nextVideoQuality(previous, 8000, goodSample, 10_000);

    expect(next.goodWindows).toBe(7);
    expect(next.lastChangeAt).toBe(0);
  });

  it("holds quality changes during the three-second cooldown but still counts good windows", () => {
    const previous = state({
      bitrateKbps: 2000,
      fps: 15,
      goodWindows: 4,
      lastChangeAt: 10_000,
    });

    const duringCooldown = nextVideoQuality(previous, 8000, goodSample, 12_999);

    expect(duringCooldown).toEqual({ ...previous, goodWindows: 5 });

    const afterCooldown = nextVideoQuality(duringCooldown, 8000, goodSample, 13_000);

    expect(afterCooldown.bitrateKbps).toBe(2200);
    expect(afterCooldown.goodWindows).toBe(0);
    expect(afterCooldown.lastChangeAt).toBe(13_000);
  });

  it("counts bad windows during cooldown without repeating a quality change", () => {
    const previous = state({ goodWindows: 4, badWindows: 1, lastChangeAt: 10_000 });

    const duringCooldown = nextVideoQuality(
      previous,
      8000,
      { ...goodSample, lossPct: 6 },
      12_000,
    );

    expect(duringCooldown).toEqual({ ...previous, goodWindows: 0, badWindows: 2 });

    const afterCooldown = nextVideoQuality(
      duringCooldown,
      8000,
      { ...goodSample, lossPct: 6 },
      13_000,
    );

    expect(afterCooldown.bitrateKbps).toBe(6000);
    expect(afterCooldown.fps).toBe(15);
    expect(afterCooldown.lastChangeAt).toBe(13_000);
  });

  it("never reduces bitrate below 500 kbps", () => {
    const next = nextVideoQuality(
      state({ bitrateKbps: 500, fps: 15 }),
      8000,
      { ...goodSample, lossPct: 6 },
      10_000,
    );

    expect(next.bitrateKbps).toBe(500);
    expect(next.fps).toBe(15);
    expect(next.lastChangeAt).toBe(0);
  });

  it("never raises bitrate above the preset ceiling", () => {
    const next = nextVideoQuality(
      state({ bitrateKbps: 3900, fps: 15, goodWindows: 4 }),
      4000,
      goodSample,
      10_000,
    );

    expect(next.bitrateKbps).toBe(4000);
    expect(next.lastChangeAt).toBe(10_000);
  });

  it("does not reset a good-window streak for an ordinary window", () => {
    const previous = state({ fps: 15, goodWindows: 3, badWindows: 2 });

    const next = nextVideoQuality(
      previous,
      8000,
      { ...goodSample, lossPct: 2 },
      10_000,
    );

    expect(next).toEqual(previous);
  });

  it("uses strict thresholds for good and bad windows", () => {
    const previous = state({ fps: 15, goodWindows: 3, badWindows: 1 });

    expect(nextVideoQuality(previous, 8000, { ...goodSample, lossPct: 1 }, 10_000)).toEqual(
      previous,
    );
    expect(nextVideoQuality(previous, 8000, { ...goodSample, rttMs: 150 }, 10_000)).toEqual(
      previous,
    );
    expect(nextVideoQuality(previous, 8000, { ...goodSample, lossPct: 5 }, 10_000)).toEqual(
      previous,
    );
    expect(nextVideoQuality(previous, 8000, { ...goodSample, rttMs: 250 }, 10_000)).toEqual(
      previous,
    );
  });
});
