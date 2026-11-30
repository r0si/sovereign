export interface LiveVideoSample {
  fps: number;
  bitrateKbps: number;
  lossPct: number;
  droppedFrames: number;
  jitterMs: number;
  rttMs: number;
  rttKnown?: boolean;
  width: number;
  height: number;
}

export type LiveStats = LiveVideoSample;

export interface QualityControllerState {
  bitrateKbps: number;
  fps: number;
  goodWindows: number;
  badWindows: number;
  lastChangeAt: number;
}
const MIN_BITRATE_KBPS = 500;
const QUALITY_COOLDOWN_MS = 3000;
const GOOD_WINDOWS_TO_RAISE_BITRATE = 5;
const GOOD_WINDOWS_TO_RESTORE_FPS = 8;
const RESTORED_FPS = 30;
const DEGRADED_FPS = 15;

export function nextVideoQuality(
  state: QualityControllerState,
  ceilingBitrateKbps: number,
  sample: LiveVideoSample,
  now: number,
): QualityControllerState {
  const next = { ...state };
  const goodWindow = sample.lossPct < 1 && sample.droppedFrames === 0 &&
    (sample.rttKnown === false || sample.rttMs < 150);
  const badWindow =
    sample.lossPct > 5 ||
    sample.droppedFrames > sample.fps * 2 ||
    (sample.rttKnown !== false && sample.rttMs > 250);

  if (badWindow) {
    next.goodWindows = 0;
    next.badWindows += 1;

    if (now - state.lastChangeAt >= QUALITY_COOLDOWN_MS) {
      const reducedBitrate = Math.max(
        MIN_BITRATE_KBPS,
        Math.floor((state.bitrateKbps * 0.75) / 100) * 100,
      );
      next.bitrateKbps = reducedBitrate;
      next.fps = DEGRADED_FPS;
      if (reducedBitrate !== state.bitrateKbps || next.fps !== state.fps) {
        next.lastChangeAt = now;
      }
    }

    return next;
  }

  if (!goodWindow) {
    return next;
  }

  next.goodWindows += 1;
  next.badWindows = 0;

  if (now - state.lastChangeAt < QUALITY_COOLDOWN_MS) {
    return next;
  }

  if (next.goodWindows >= GOOD_WINDOWS_TO_RAISE_BITRATE) {
    const raisedBitrate = Math.min(
      ceilingBitrateKbps,
      Math.ceil((state.bitrateKbps * 1.1) / 100) * 100,
    );
    if (raisedBitrate > state.bitrateKbps) {
      next.bitrateKbps = raisedBitrate;
      next.lastChangeAt = now;
      next.goodWindows = 0;
      return next;
    }
  }

  if (
    state.bitrateKbps >= ceilingBitrateKbps &&
    next.goodWindows >= GOOD_WINDOWS_TO_RESTORE_FPS &&
    state.fps !== RESTORED_FPS
  ) {
    next.fps = RESTORED_FPS;
    next.lastChangeAt = now;
    next.goodWindows = 0;
  }

  return next;
}
