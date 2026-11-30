import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { canAcceptRemoteInput, useRemoteDesktop } from "./useRemoteDesktop";
import type { RemoteInputEvent } from "./input-events";

const live = vi.hoisted(() => ({
  active: true,
  status: "connected",
  error: "",
  control: null as { holder: string; you: boolean } | null,
  inputCapabilities: { platform: "windows", pointer: true, heldInput: true },
  sendInput: vi.fn((event: RemoteInputEvent) => { void event; return true; }),
  videoSource: "screen",
  videoRef: { current: null },
  regionCanvasRef: { current: null },
  liveRegionOn: false,
  liveWidth: 1280,
  liveHeight: 720,
  tileFrame: null,
}));

vi.mock("./useWebRTCLive", () => ({
  useWebRTCLive: () => live,
  sourceAllowsInput: (source: string) => source === "screen",
}));
vi.mock("@/lib/wsContext", () => ({ useWS: () => ({ subscribe: () => () => {} }) }));
vi.mock("@/lib/hooks/useVisibleInterval", () => ({ useVisibleInterval: () => {} }));
vi.mock("@/lib/hooks/useErrorToast", () => ({ useErrorToast: () => ({ toastError: vi.fn() }) }));
vi.mock("@/lib/api", () => ({
  api: { get: vi.fn(async () => ({ agent: { version: "3.5.0" } })), post: vi.fn(), postJson: vi.fn() },
  formatThrownError: (err: unknown) => String(err),
}));
vi.mock("@/lib/i18n", () => {
  const t = (key: string) => key;
  return { getLocale: () => "en", useI18n: () => ({ t }) };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

function pointerTarget() {
  return {
    focus: vi.fn(),
    setPointerCapture: vi.fn(),
    hasPointerCapture: vi.fn(() => true),
    releasePointerCapture: vi.fn(),
  };
}

beforeEach(() => {
  vi.useFakeTimers();
  live.active = true;
  live.status = "connected";
  live.control = null;
  live.inputCapabilities = { platform: "windows", pointer: true, heldInput: true };
  live.videoSource = "screen";
  live.sendInput.mockClear();
  live.sendInput.mockReturnValue(true);
  vi.stubGlobal("requestAnimationFrame", (cb: FrameRequestCallback) => {
    cb(0);
    return 1;
  });
});

afterEach(() => {
  vi.useRealTimers();
  cleanup();
  vi.unstubAllGlobals();
});
describe("useRemoteDesktop held input", () => {
  it("supports drag and suppresses the legacy click path", async () => {
    const { result } = renderHook(() => useRemoteDesktop("agent-1"));
    await act(async () => { await Promise.resolve(); });
    const target = pointerTarget();
    const base = { pointerId: 7, button: 0, clientX: 10, clientY: 20, currentTarget: target, preventDefault: vi.fn() };

    act(() => result.current.handlePointerDown(base as unknown as React.PointerEvent<HTMLDivElement>));
    expect(live.sendInput).toHaveBeenLastCalledWith({ type: "mouse_down", x: 0, y: 0, button: "left" });
    act(() => result.current.handlePointerMove({ ...base, clientX: 80, clientY: 90 } as unknown as React.PointerEvent<HTMLDivElement>));
    act(() => vi.advanceTimersByTime(50));
    act(() => result.current.handlePointerUp({ ...base, clientX: 80, clientY: 90 } as unknown as React.PointerEvent<HTMLDivElement>));
    expect(live.sendInput).toHaveBeenLastCalledWith({ type: "mouse_up", x: 0, y: 0, button: "left" });
    const pointerCalls = live.sendInput.mock.calls.length;
    await act(async () => { await result.current.handleClick({ clientX: 80, clientY: 90 } as React.MouseEvent<HTMLDivElement>); });
    expect(live.sendInput).toHaveBeenCalledTimes(pointerCalls);
  });

  it("releases the mouse button when pointer capture is lost", async () => {
    vi.useRealTimers();
    const { result } = renderHook(() => useRemoteDesktop("agent-1"));
    await act(async () => { await Promise.resolve(); });
    const target = pointerTarget();
    const base = { pointerId: 7, button: 0, clientX: 10, clientY: 20, currentTarget: target, preventDefault: vi.fn() };
    act(() => result.current.handlePointerDown(base as unknown as React.PointerEvent<HTMLDivElement>));
    act(() => result.current.handlePointerMove({ ...base, clientX: 30, clientY: 40 } as unknown as React.PointerEvent<HTMLDivElement>));
    live.sendInput.mockClear();

    act(() => result.current.handleLostPointerCapture(base as unknown as React.PointerEvent<HTMLDivElement>));
    expect(live.sendInput).toHaveBeenCalledWith({ type: "mouse_up", x: 0, y: 0, button: "left" });
  });

  it("blocks new input and releases held state while reconnecting", async () => {
    vi.useRealTimers();
    live.status = "reconnecting";
    const { result } = renderHook(() => useRemoteDesktop("agent-1"));
    await act(async () => { await Promise.resolve(); });
    expect(result.current.inputEnabled).toBe(false);

    const target = pointerTarget();
    act(() => result.current.handlePointerDown({
      pointerId: 7, button: 0, clientX: 10, clientY: 20,
      currentTarget: target, preventDefault: vi.fn(),
    } as unknown as React.PointerEvent<HTMLDivElement>));
    expect(live.sendInput).not.toHaveBeenCalled();
  });

  it("releases held input when another operator takes control", async () => {
    vi.useRealTimers();
    const { result, rerender } = renderHook(() => useRemoteDesktop("agent-1"));
    await act(async () => { await Promise.resolve(); });
    live.control = { holder: "alice", you: true };
    rerender();
    expect(result.current.inputEnabled).toBe(true);
    const target = pointerTarget();
    act(() => result.current.handlePointerDown({
      pointerId: 7, button: 0, clientX: 10, clientY: 20,
      currentTarget: target, preventDefault: vi.fn(),
    } as unknown as React.PointerEvent<HTMLDivElement>));

    live.control = { holder: "bob", you: false };
    live.sendInput.mockClear();
    rerender();
    expect(result.current.inputEnabled).toBe(false);
    expect(live.sendInput).toHaveBeenCalledWith({ type: "input_release" });
  });

  it("tracks held keys only while the desktop surface is focused", async () => {
    vi.useRealTimers();
    const { result } = renderHook(() => useRemoteDesktop("agent-1"));
    await act(async () => { await Promise.resolve(); });
    const desktop = document.createElement("div");
    desktop.tabIndex = 0;
    document.body.appendChild(desktop);
    result.current.containerRef.current = desktop;
    act(() => desktop.focus());
    live.sendInput.mockClear();
    act(() => desktop.dispatchEvent(new KeyboardEvent("keydown", { key: "Control", bubbles: true })));
    act(() => desktop.dispatchEvent(new KeyboardEvent("keydown", { key: "c", bubbles: true })));
    act(() => desktop.dispatchEvent(new KeyboardEvent("keyup", { key: "c", bubbles: true })));
    act(() => desktop.dispatchEvent(new KeyboardEvent("keyup", { key: "Control", bubbles: true })));
    expect(live.sendInput.mock.calls.map(([event]) => event.type)).toEqual(["key_down", "key_down", "key_up", "key_up"]);

    live.sendInput.mockClear();
    act(() => desktop.dispatchEvent(new KeyboardEvent("keydown", { key: "d", bubbles: true })));
    act(() => window.dispatchEvent(new Event("blur")));
    expect(live.sendInput).toHaveBeenLastCalledWith({ type: "input_release" });
    desktop.remove();
  });

  it("does not send keys typed outside the desktop surface", async () => {
    vi.useRealTimers();
    const { result } = renderHook(() => useRemoteDesktop("agent-1"));
    await act(async () => { await Promise.resolve(); });
    const desktop = document.createElement("div");
    desktop.tabIndex = 0;
    const outside = document.createElement("input");
    document.body.append(desktop, outside);
    result.current.containerRef.current = desktop;
    act(() => outside.focus());
    live.sendInput.mockClear();

    act(() => outside.dispatchEvent(new KeyboardEvent("keydown", { key: "a", bubbles: true })));
    expect(live.sendInput).not.toHaveBeenCalled();
    desktop.remove();
    outside.remove();
  });

});
describe("canAcceptRemoteInput", () => {
  it("blocks live input when another operator holds control", () => {
    expect(canAcceptRemoteInput(true, true, "screen", { holder: "bob", you: false })).toBe(false);
    expect(canAcceptRemoteInput(true, true, "screen", { holder: "alice", you: true })).toBe(true);
    expect(canAcceptRemoteInput(true, true, "screen", null)).toBe(true);
    expect(canAcceptRemoteInput(true, true, "webcam", null)).toBe(false);
    expect(canAcceptRemoteInput(false, true, "screen", null)).toBe(false);
  });
});
