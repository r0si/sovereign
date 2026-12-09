import { describe, it, expect, vi, beforeEach } from "vitest";
import { act, renderHook } from "@testing-library/react";
import { useScreenMonitor } from "./useScreenMonitor";
import { api } from "@/lib/api";

const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
const wsMock = vi.hoisted(() => ({ handler: null as null | ((msg: Record<string, unknown>) => void) }));
const compositorMock = vi.hoisted(() => ({
  draw: vi.fn(async (src: string, rect: unknown) => (rect ? src : src)),
  reset: vi.fn(),
}));

vi.mock("@/lib/screenCompositor", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/screenCompositor")>();
  return { ...actual, useFrameCompositor: () => compositorMock };
});

vi.mock("@/lib/hooks/useVisibleInterval", () => ({
  useVisibleInterval: () => {},
}));

vi.mock("@/lib/wsContext", () => ({
  useWS: () => ({
    subscribe: (handler: (msg: Record<string, unknown>) => void) => {
      wsMock.handler = handler;
      return () => {
        wsMock.handler = null;
      };
    },
  }),
}));

vi.mock("@/lib/api", () => ({
  api: { get: vi.fn(), post: vi.fn() },
  getRateLimitRetryAfter: vi.fn(() => null),
}));

vi.mock("@/lib/screenImage", () => ({
  dataUrlToBlob: vi.fn(),
  dataUrlToBlobUrl: vi.fn(() => "blob:test"),
  revokeBlobUrl: vi.fn(),
}));

vi.mock("@/lib/i18n", () => {
  // `t` must be referentially stable: mutation callbacks carry it.
  const t = (key: string) => key;
  return { getLocale: () => "en", useI18n: () => ({ t }) };
});

vi.mock("sonner", () => ({
  toast: { success: toastMock.success, error: toastMock.error },
}));

const t = (key: string) => key;

function mount(agentId = "agent-1") {
  return renderHook(() =>
    useScreenMonitor(agentId, { interval: 5, quality: "medium", autoRefresh: false, t }),
  );
}

async function settle() {
  await act(async () => {
    await Promise.resolve();
  });
}

beforeEach(() => {
  vi.clearAllMocks();
  wsMock.handler = null;
  compositorMock.draw.mockImplementation(async (src: string) => src);
  vi.mocked(api.get).mockResolvedValue({});
  vi.mocked(api.post).mockResolvedValue({});
});

/** flushFrames waits past the next animation frame so the queued batch runs. */
async function flushFrames() {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 40));
  });
}

function deliver(message: Record<string, unknown>) {
  act(() => {
    wsMock.handler?.({ agent_id: "agent-1", ...message });
  });
}

describe("useScreenMonitor damage patches", () => {
  it("applies every patch that arrives in one animation frame", async () => {
    const { result } = mount();
    await settle();
    act(() => {
      void result.current.startMonitoring();
    });
    await settle();

    // Two patches land inside the same frame. Coalescing them like full frames
    // (newest wins) left the first region stale until the next keyframe.
    deliver({ type: "screenshot", data: "AAAA", mime: "image/jpeg", rect: "0,0,64,64" });
    deliver({ type: "screenshot", data: "BBBB", mime: "image/jpeg", rect: "64,0,64,64" });
    await flushFrames();

    expect(compositorMock.draw).toHaveBeenCalledTimes(2);
    expect(compositorMock.draw.mock.calls.map((call) => call[0])).toEqual([
      "data:image/jpeg;base64,AAAA",
      "data:image/jpeg;base64,BBBB",
    ]);
    // Both rects reached the compositor: the second patch was not swallowed by
    // the first one's pending slot.
    expect(compositorMock.draw.mock.calls.map((call) => call[1])).toEqual([
      { x: 0, y: 0, w: 64, h: 64 },
      { x: 64, y: 0, w: 64, h: 64 },
    ]);
  });

  it("keeps only the newest full frame when several queue up", async () => {
    const { result } = mount();
    await settle();
    act(() => {
      void result.current.startMonitoring();
    });
    await settle();

    deliver({ type: "screenshot", data: "FULL-1", mime: "image/jpeg" });
    deliver({ type: "screenshot", data: "FULL-2", mime: "image/jpeg" });
    await flushFrames();

    expect(compositorMock.draw).not.toHaveBeenCalled();
    expect(result.current.screenshot).toBeTruthy();
  });

  it("does not fill the gallery with patch fragments", async () => {
    const { result } = mount();
    await settle();
    act(() => {
      void result.current.startMonitoring();
    });
    await settle();

    deliver({ type: "screenshot", data: "FULL", mime: "image/jpeg" });
    await flushFrames();
    const afterFull = result.current.screenshotGallery.length;

    for (const rect of ["0,0,64,64", "64,0,64,64", "128,0,64,64"]) {
      deliver({ type: "screenshot", data: `P-${rect}`, mime: "image/jpeg", rect });
    }
    await flushFrames();

    expect(result.current.screenshotGallery.length).toBe(afterFull);
  });
});

describe("useScreenMonitor error routing", () => {
  it("normalizes a rejected monitor start", async () => {
    vi.mocked(api.post).mockRejectedValue({ status: 400, message: "interval must be between 1 and 60 seconds" });
    const { result } = mount();
    await settle();

    await act(async () => {
      await result.current.startMonitoring();
    });

    expect(toastMock.error).toHaveBeenCalledWith("interval must be between 1 and 60 seconds");
    expect(result.current.status).toBe("error");
  });

  it("normalizes a rejected monitor stop through the mapped status", async () => {
    vi.mocked(api.post).mockRejectedValue({ status: 500, message: "boom" });
    const { result } = mount();
    await settle();

    await act(async () => {
      await result.current.stopMonitoring();
    });

    expect(toastMock.error).toHaveBeenCalledWith("common.server_error");
  });

  it("normalizes a rejected on-demand capture", async () => {
    vi.mocked(api.post).mockRejectedValue({ status: 400, message: "no window matches" });
    const { result } = mount();
    await settle();

    await act(async () => {
      await result.current.requestFreshCapture("window");
    });

    expect(toastMock.error).toHaveBeenCalledWith("no window matches");
  });

  it("falls back to the trigger key when the rejection carries no message", async () => {
    vi.mocked(api.post).mockRejectedValue(new Error(""));
    const { result } = mount();
    await settle();

    await act(async () => {
      await result.current.startTitleTrigger("notepad");
    });

    expect(toastMock.error).toHaveBeenCalledWith("agents.trigger_failed");
  });
});
