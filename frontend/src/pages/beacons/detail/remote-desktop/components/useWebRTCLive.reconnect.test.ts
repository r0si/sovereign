import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useWebRTCLive } from "./useWebRTCLive";

const apiMock = vi.hoisted(() => ({
  postJson: vi.fn(),
  get: vi.fn(),
}));
const intervalMock = vi.hoisted(() => ({ cb: null as null | (() => void), delay: 0 }));

vi.mock("@/lib/api", () => ({
  api: apiMock,
  formatThrownError: (err: unknown) => err instanceof Error ? err.message : String(err),
}));
vi.mock("@/lib/hooks/useVisibleInterval", () => ({
  useVisibleInterval: (cb: () => void, delay: number) => {
    intervalMock.cb = cb;
    intervalMock.delay = delay;
  },
}));
vi.mock("@/lib/i18n", () => {
  const t = (key: string) => key;
  return { getLocale: () => "en", useI18n: () => ({ t }) };
});

class FakePeerConnection {
  static instances: FakePeerConnection[] = [];
  connectionState = "new";
  remoteDescription: RTCSessionDescription | null = null;
  localDescription: RTCSessionDescription | null = null;
  ontrack: ((event: RTCTrackEvent) => void) | null = null;
  onicecandidate: ((event: RTCPeerConnectionIceEvent) => void) | null = null;
  onconnectionstatechange: (() => void) | null = null;
  addTransceiver = vi.fn();
  close = vi.fn();

  constructor() {
    FakePeerConnection.instances.push(this);
  }

  async createOffer() {
    return { type: "offer", sdp: "v=0" } as RTCSessionDescriptionInit;
  }

  async setLocalDescription(desc: RTCSessionDescriptionInit) {
    this.localDescription = desc as RTCSessionDescription;
  }

  async setRemoteDescription(desc: RTCSessionDescriptionInit) {
    this.remoteDescription = desc as RTCSessionDescription;
  }

  async addIceCandidate() {}
}

class FakeWebSocket {
  static OPEN = 1;
  static instances: FakeWebSocket[] = [];
  readyState = 1;
  onopen: (() => void) | null = null;
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: (() => void) | null = null;
  onclose: (() => void) | null = null;
  send = vi.fn();
  close = vi.fn(() => { this.readyState = 3; });

  constructor() {
    FakeWebSocket.instances.push(this);
  }
}

function startCalls() {
  return apiMock.postJson.mock.calls.filter(([path]) => String(path).endsWith("/webrtc/start"));
}

function stopCalls() {
  return apiMock.postJson.mock.calls.filter(([path]) => String(path).endsWith("/webrtc/stop"));
}

async function flushMicrotasks() {
  for (let i = 0; i < 12; i++) await Promise.resolve();
}

beforeEach(() => {
  cleanup();
  vi.useFakeTimers();
  vi.clearAllTimers();
  vi.clearAllMocks();
  FakePeerConnection.instances = [];
  intervalMock.cb = null;
  intervalMock.delay = 0;
  apiMock.postJson.mockReset();
  apiMock.get.mockReset();
  let session = 0;
  apiMock.postJson.mockImplementation(async (path: string) => {
    if (String(path).endsWith("/webrtc/start")) return { session_id: `session-${++session}`, ice_servers: [] };
    return { success: true };
  });
  vi.stubGlobal("RTCPeerConnection", FakePeerConnection);
  vi.stubGlobal("WebSocket", FakeWebSocket);
});

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.unstubAllGlobals();
});

describe("useWebRTCLive reconnect", () => {
  it("stops the old session and reconnects once with the same configuration", async () => {
    const { result } = renderHook(() => useWebRTCLive("agent-1"));
    await act(async () => { await result.current.start("1080p", 2, true, true, false, "screen"); });
    expect(startCalls()).toHaveLength(1);
    const firstSocket = FakeWebSocket.instances[0];

    act(() => firstSocket.onclose?.());
    expect(result.current.status).toBe("reconnecting");
    expect(stopCalls()).toHaveLength(1);
    expect(stopCalls()[0][1]).toEqual({ session_id: "session-1" });

    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
      await vi.advanceTimersByTimeAsync(0);
      await flushMicrotasks();
    });
    expect(startCalls()).toHaveLength(2);
    expect(startCalls()[1][1]).toMatchObject({
      width: 1920, height: 1080, display: 2, differential: true, audio: true, region: false, source: "screen",
    });

    const secondSocket = FakeWebSocket.instances[1];
    act(() => secondSocket.onclose?.());
    expect(result.current.status).toBe("error");
    expect(startCalls()).toHaveLength(2);
  });

  it("preserves audio and camera configuration across reconnect", async () => {
    const { result } = renderHook(() => useWebRTCLive("agent-1"));
    act(() => {
      result.current.selectAudioSource("speaker", 3);
      result.current.selectAudioQuality("high");
      result.current.setWebcamDevice(2);
    });
    await act(async () => { await result.current.start("1080p", 1, false, true, false, "screen"); });

    act(() => FakeWebSocket.instances[FakeWebSocket.instances.length - 1].onclose?.());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1000);
      await vi.advanceTimersByTimeAsync(0);
      await flushMicrotasks();
    });
    expect(startCalls()).toHaveLength(2);
    expect(startCalls()[1][1]).toMatchObject({
      display: 1,
      audio: true,
      audio_mode: "speaker",
      audio_device: 3,
      audio_quality: "high",
      webcam_device: 2,
      source: "screen",
    });
  });

  it("polls the control lease and applies takeover acknowledgements", async () => {
    apiMock.get.mockResolvedValue({ held: true, holder: "bob", you: false });
    const { result } = renderHook(() => useWebRTCLive("agent-1"));
    await act(async () => { await result.current.start("720p"); });
    expect(intervalMock.delay).toBe(5000);

    await act(async () => { await intervalMock.cb?.(); });
    expect(result.current.control).toEqual({ holder: "bob", you: false });

    const socket = FakeWebSocket.instances[FakeWebSocket.instances.length - 1];
    act(() => { result.current.takeControl(); });
    expect(socket.send).toHaveBeenCalledWith(JSON.stringify({ type: "control", action: "take" }));
    act(() => socket.onmessage?.(new MessageEvent("message", {
      data: JSON.stringify({ type: "control", holder: "alice", you: true }),
    })));
    expect(result.current.control).toEqual({ holder: "alice", you: true });

    apiMock.get.mockResolvedValue({ held: false });
    await act(async () => { await intervalMock.cb?.(); });
    expect(result.current.control).toBeNull();
  });

  it("does not reconnect after an explicit user stop", async () => {
    const { result } = renderHook(() => useWebRTCLive("agent-1"));
    await act(async () => { await result.current.start("720p"); });
    await act(async () => { await result.current.stop(); });
    await act(async () => { await vi.advanceTimersByTimeAsync(2000); });

    expect(result.current.status).toBe("idle");
    expect(startCalls()).toHaveLength(1);
    expect(stopCalls()).toHaveLength(1);
  });

  it("stops reconnecting when the old session cannot be stopped", async () => {
    const { result } = renderHook(() => useWebRTCLive("agent-1"));
    await act(async () => { await result.current.start("720p"); });
    apiMock.postJson.mockImplementation(async (path: string) => {
      if (String(path).endsWith("/webrtc/stop")) throw new Error("stop failed");
      return { session_id: "unexpected", ice_servers: [] };
    });

    act(() => FakeWebSocket.instances[FakeWebSocket.instances.length - 1].onclose?.());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(2000);
      await flushMicrotasks();
    });

    expect(result.current.status).toBe("error");
    expect(startCalls()).toHaveLength(1);
    expect(stopCalls()).toHaveLength(2);
  });

  it("does not reconnect after a protocol error", async () => {
    const { result } = renderHook(() => useWebRTCLive("agent-1"));
    await act(async () => { await result.current.start("720p"); });
    const socket = FakeWebSocket.instances[FakeWebSocket.instances.length - 1];
    act(() => socket.onmessage?.(new MessageEvent("message", {
      data: JSON.stringify({ type: "error", reason: "invalid SDP" }),
    })));
    expect(result.current.status).toBe("error");
    await act(async () => { await vi.advanceTimersByTimeAsync(2000); });
    expect(startCalls()).toHaveLength(1);
  });
});
