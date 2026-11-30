import { act, cleanup, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { mergeMessages, useChatWorkspace, type ChatMessageView } from "./useChatWorkspace";
import { api } from "@/lib/api";

vi.mock("@/lib/i18n", () => ({
  useI18n: () => ({ t: (key: string) => key }),
}));
vi.mock("@/lib/useWebSocket", () => ({
  useWebSocket: () => ({ connected: false, reconnectFailed: false, reconnect: vi.fn() }),
}));
vi.mock("@/lib/typed-ws", () => ({ useTypedWS: vi.fn() }));
vi.mock("@/lib/api", () => ({
  api: { get: vi.fn(), postJson: vi.fn(), post: vi.fn() },
}));

const mockedGet = vi.mocked(api.get);
const mockedPostJson = vi.mocked(api.postJson);

const channels = [
  { id: 1, name: "general", slug: "general", kind: "system", archived: false, muted: false, unread_count: 0 },
  { id: 2, name: "other", slug: "other", kind: "custom", archived: false, muted: false, unread_count: 0 },
];

function history(channelID: number) {
  const id = channelID === 1 ? 10 : 20;
  return {
    messages: [{
      id, engagement_id: 1, channel_id: channelID, user_id: 1, username: "alice",
      message: `room-${channelID}`, kind: "user", task_id: null, metadata: "",
      created_at: "2026-01-01T00:00:00Z",
    }],
    next_before_id: null,
  };
}

async function flush(times = 5) {
  for (let i = 0; i < times; i++) await act(async () => { await Promise.resolve(); });
}

beforeEach(() => {
  vi.clearAllMocks();
  mockedGet.mockImplementation(async (url: string) => {
    if (url === "/api/engagements") return { engagements: [{ id: 1, name: "engagement", state: "active" }] };
    if (url.startsWith("/chat/channels")) return { channels };
    if (url.startsWith("/chat/history")) {
      const channelID = Number(new URL(url, "https://test.invalid").searchParams.get("channel_id"));
      return history(channelID);
    }
    return {};
  });
  mockedPostJson.mockResolvedValue({ id: 123 });
});

afterEach(cleanup);

describe("useChatWorkspace reliability", () => {
  it("bounds the retained transcript", () => {
    const rows: ChatMessageView[] = Array.from({ length: 600 }, (_, index) => ({
      id: index + 1, engagement_id: 1, channel_id: 1, user_id: 1, username: "alice",
      message: String(index + 1), kind: "user", task_id: null, metadata: "",
      created_at: new Date(index * 1000).toISOString(),
    }));
    const merged = mergeMessages([], rows, true);
    expect(merged).toHaveLength(500);
    expect(merged[0]?.id).toBe(101);
    expect(merged.at(-1)?.id).toBe(600);
  });

  it("single-flights identical history reloads", async () => {
    const { result } = renderHook(() => useChatWorkspace());
    await flush();
    mockedGet.mockClear();
    await act(async () => {
      void result.current.reload();
      void result.current.reload();
    });
    await flush();
    const historyCalls = mockedGet.mock.calls.filter(([url]) => String(url).startsWith("/chat/history"));
    expect(historyCalls).toHaveLength(1);
  });

  it("single-flights rapid send clicks", async () => {
    let resolveSend!: (value: unknown) => void;
    mockedPostJson.mockImplementation((url: string) =>
      url === "/chat/send"
        ? new Promise((resolve) => { resolveSend = resolve; }) as never
        : Promise.resolve({}) as never);
    const { result } = renderHook(() => useChatWorkspace());
    await flush();
    act(() => result.current.setDraft("hello"));
    let first!: Promise<void>;
    let second!: Promise<void>;
    act(() => {
      first = result.current.send();
      second = result.current.send();
    });
    const sendCalls = mockedPostJson.mock.calls.filter(([url]) => url === "/chat/send");
    expect(sendCalls).toHaveLength(1);
    await act(async () => { resolveSend({ id: 123 }); await Promise.all([first, second]); });
    await flush();
  });

  it("does not apply a send confirmation after switching rooms", async () => {
    let resolveSend!: (value: unknown) => void;
    mockedPostJson.mockImplementation((url: string) =>
      url === "/chat/send"
        ? new Promise((resolve) => { resolveSend = resolve; }) as never
        : Promise.resolve({}) as never);
    const { result } = renderHook(() => useChatWorkspace());
    await flush();
    expect(result.current.messages[0]?.id).toBe(10);
    act(() => result.current.setDraft("for-room-one"));
    let sending!: Promise<void>;
    act(() => { sending = result.current.send(); });
    act(() => result.current.selectChannel(2));
    await flush();
    expect(result.current.messages[0]?.id).toBe(20);
    await act(async () => { resolveSend({ id: 123 }); await sending; });
    await flush();
    expect(result.current.messages.map((row) => row.id)).toEqual([20]);
  });
});
