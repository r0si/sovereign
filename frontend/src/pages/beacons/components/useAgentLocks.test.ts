import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { useAppStore } from "@/lib/store";
import { useAgentLocks } from "./useAgentLocks";

const { postMock, toastMock, toastErrorMock } = vi.hoisted(() => ({
  postMock: vi.fn(),
  toastMock: { success: vi.fn(), error: vi.fn(), warning: vi.fn() },
  toastErrorMock: vi.fn(),
}));

vi.mock("@/lib/api", () => ({ api: { post: (...a: unknown[]) => postMock(...a) } }));
vi.mock("sonner", () => ({ toast: toastMock }));
vi.mock("@/lib/hooks/useErrorToast", () => ({ useErrorToast: () => ({ toastError: toastErrorMock, warnError: vi.fn() }) }));
vi.mock("@/lib/i18n", () => ({ useI18n: () => ({ t: (k: string) => k }) }));

function setup(locks: Record<string, string> = {}) {
  let map = { ...locks };
  const setLocks = vi.fn((updater) => {
    map = typeof updater === "function" ? updater(map) : updater;
  });
  const view = renderHook(({ l }) => useAgentLocks({ locks: l, setLocks }) as ReturnType<typeof useAgentLocks>, {
    initialProps: { l: map },
  });
  return { ...view, setLocks, current: () => map };
}

beforeEach(() => {
  postMock.mockReset();
  toastErrorMock.mockReset();
  useAppStore.setState({ currentUsername: "alice", currentUserRole: "operator" });
});

describe("useAgentLocks", () => {
  it("locks an agent via the collab endpoint and records me as holder", async () => {
    postMock.mockResolvedValue({});
    const { result, current } = setup();
    let ok: boolean | undefined;
    await act(async () => {
      ok = await result.current.lock("a1");
    });
    expect(ok).toBe(true);
    expect(postMock).toHaveBeenCalledWith("/collab/agents/a1/lock");
    expect(current()["a1"]).toBe("alice");
  });

  it("unlocks via the collab endpoint and drops the holder", async () => {
    postMock.mockResolvedValue({});
    const { result, current } = setup({ a1: "alice" });
    await act(async () => {
      await result.current.unlock("a1");
    });
    expect(postMock).toHaveBeenCalledWith("/collab/agents/a1/unlock");
    expect(current()["a1"]).toBeUndefined();
  });

  it("force lock passes force=true", async () => {
    postMock.mockResolvedValue({});
    const { result } = setup({ a1: "bob" });
    await act(async () => {
      await result.current.lock("a1", true);
    });
    expect(postMock).toHaveBeenCalledWith("/collab/agents/a1/lock?force=true");
  });

  it("surfaces a 409 conflict (held by another) via toastError and reports failure", async () => {
    postMock.mockRejectedValue(new Error("agent is locked by bob"));
    const { result, current } = setup({ a1: "bob" });
    let ok: boolean | undefined;
    await act(async () => {
      ok = await result.current.lock("a1");
    });
    expect(ok).toBe(false);
    expect(toastErrorMock).toHaveBeenCalled();
    // The holder is not overwritten by a failed lock.
    expect(current()["a1"]).toBe("bob");
  });

  it("exposes isAdmin from the store role", () => {
    useAppStore.setState({ currentUserRole: "admin" });
    const { result } = setup();
    expect(result.current.isAdmin).toBe(true);
    expect(result.current.me).toBe("alice");
  });
});
