import { describe, it, expect, vi, beforeEach, beforeAll } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { toast } from "sonner";
import { api } from "@/lib/api";
import { paths } from "@/lib/api-paths";
import TasksPageContent from "./TasksPageContent";
import { useAppStore } from "@/lib/store";

// jsdom lacks window.matchMedia (the page's narrow-viewport hook) and the
// virtual list can touch Element.prototype.scrollTo on mount.
beforeAll(() => {
  Object.defineProperty(Element.prototype, "scrollTo", { value: vi.fn(), writable: true, configurable: true });
  Object.defineProperty(window, "matchMedia", {
    value: vi.fn((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
    writable: true,
    configurable: true,
  });
});

vi.mock("@/lib/api", () => ({
  api: { get: vi.fn(), post: vi.fn(), postJson: vi.fn(), putJson: vi.fn(), del: vi.fn(), postFormData: vi.fn() },
  getRateLimitRetryAfter: vi.fn(() => null),
}));

vi.mock("@/lib/i18n", () => {
  const t = (key: string) => key;
  // Page modules register their dictionary fragment at module scope.
  return { getLocale: () => "en", useI18n: () => ({ t }), registerFragment: () => {} };
});

vi.mock("sonner", () => ({
  toast: Object.assign(vi.fn(), { success: vi.fn(), error: vi.fn(), info: vi.fn() }),
}));

const confirmMock = vi.hoisted(() => vi.fn(async () => true));
vi.mock("@/lib/hooks/useConfirm", () => ({
  useConfirm: () => ({ confirm: confirmMock, modal: null }),
}));

const wsMock = vi.hoisted(() => {
  const holder: { listener: null | ((msg: { type: string }) => void) } = { listener: null };
  return {
    subscribe: vi.fn((listener: (msg: { type: string }) => void) => { holder.listener = listener; return () => {}; }),
    connected: false,
    holder,
  };
});
vi.mock("@/lib/wsContext", () => ({ useWS: () => wsMock }));

vi.mock("@/lib/agents", () => ({
  fetchAgentListCached: vi.fn(async () => []),
  AGENTS_CACHE_KEY: "agents",
}));

vi.mock("@/components/SavedViewPicker", () => ({ default: () => null }));

const aiStatusMock = vi.hoisted(() => ({
  status: { enabled: false, hasApiKey: false, known: true },
  reload: vi.fn(),
}));
vi.mock("@/lib/hooks/useAIStatus", () => ({ useAIStatus: () => aiStatusMock }));

const getMock = vi.mocked(api.get);
const postMock = vi.mocked(api.post);
const errorToast = vi.mocked(toast.error);

const TASK = {
  id: 1,
  agent_id: "agent-1",
  type: "shell",
  command: "whoami",
  shell: "cmd",
  status: "pending",
  result: "",
  error: "",
  created_by: "admin",
  claimed_by: "",
  claimed_at: "",
  created_at: "2026-10-01T10:00:00.000Z",
  updated_at: "2026-10-01T10:00:00.000Z",
};

function mockMountReads() {
  getMock.mockImplementation(async (path: unknown) => {
    if (String(path).includes("pageSize=50")) return { tasks: [TASK], total: 1 };
    return {};
  });
}

function serverError(message = "boom") {
  return Object.assign(new Error(message), { status: 500 });
}

async function renderPage() {
  render(
    <MemoryRouter>
      <TasksPageContent />
    </MemoryRouter>,
  );
  await screen.findByRole("button", { name: "tasks.cancel" });
}

describe("TasksPageContent error surfaces", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    wsMock.holder.listener = null;
    mockMountReads();
    useAppStore.setState({ currentPermissions: ["agents.write"] });
  });

  it("refreshes immediately on the reconnect sync snapshot", async () => {
    await renderPage();
    getMock.mockClear();
    act(() => wsMock.holder.listener?.({ type: "sync" }));
    await waitFor(() => expect(getMock).toHaveBeenCalled(), { timeout: 2000 });
  });

  it("surfaces a background refresh failure without blanking the table", async () => {
    await renderPage();
    getMock.mockRejectedValueOnce(serverError());
    errorToast.mockClear();
    act(() => wsMock.holder.listener?.({ type: "task_update" }));
    await waitFor(() => expect(errorToast).toHaveBeenCalledWith("common.server_error"), { timeout: 2000 });
    expect(screen.getByRole("button", { name: "tasks.cancel" })).toBeTruthy();
  });

  it("marks a cancelled task whose result arrived later", async () => {
    getMock.mockImplementation(async (path: unknown) => {
      if (String(path).includes("pageSize=50")) {
        return {
          tasks: [{
            ...TASK,
            status: "cancelled",
            late_result: true,
            late_result_status: "completed",
            late_result_at: "2026-10-01T10:05:00.000Z",
          }],
          total: 1,
        };
      }
      return {};
    });
    render(
      <MemoryRouter>
        <TasksPageContent />
      </MemoryRouter>,
    );

    await screen.findByText("tasks.late_result_badge");
  });

  it("maps a failed task load onto the shared status copy instead of the raw message", async () => {
    getMock.mockImplementation(async () => { throw serverError(); });
    render(
      <MemoryRouter>
        <TasksPageContent />
      </MemoryRouter>,
    );

    await waitFor(() => expect(errorToast).toHaveBeenCalledWith("common.server_error"));
    await screen.findByText("common.server_error");
  });

  it("maps a failed cancel onto the shared status copy instead of the raw message", async () => {
    await renderPage();
    errorToast.mockClear();
    postMock.mockRejectedValueOnce(serverError());

    fireEvent.click(screen.getByRole("button", { name: "tasks.cancel" }));

    await waitFor(() => expect(errorToast).toHaveBeenCalledWith("common.server_error"));
    expect(postMock).toHaveBeenCalledWith(paths.agents.cancelTask("agent-1", 1));
  });

  it("keeps the backend conflict text for a locked task", async () => {
    await renderPage();
    errorToast.mockClear();
    postMock.mockRejectedValueOnce(Object.assign(new Error("locked by admin"), { status: 409 }));

    fireEvent.click(screen.getByRole("button", { name: "tasks.cancel" }));

    await waitFor(() => expect(errorToast).toHaveBeenCalledWith("locked by admin"));
  });
  it("shows the safe @cred reference and server label instead of a resolved secret", async () => {
    getMock.mockImplementation(async (path: unknown) => {
      if (String(path).includes("pageSize=50")) {
        return {
          tasks: [{
            ...TASK,
            type: "cred_check",
            command: "@cred:7",
            credential_id: 7,
            credential_label: "CORP\\alice",
          }],
          total: 1,
        };
      }
      return {};
    });
    render(
      <MemoryRouter>
        <TasksPageContent />
      </MemoryRouter>,
    );

    expect(await screen.findByText("@cred:7 · CORP\\alice")).toBeTruthy();
    expect(screen.queryByText(/P@ssw0rd/)).toBeNull();
  });
  it("passes the credential_id query filter from the vault row link to the task API", async () => {
    render(
      <MemoryRouter initialEntries={["/events?tab=tasks&credential_id=7"]}>
        <TasksPageContent />
      </MemoryRouter>,
    );

    await screen.findByRole("button", { name: "tasks.cancel" });
    const taskRequest = getMock.mock.calls.find(([path]) => String(path).includes("pageSize=50"))?.[0] as string;
    expect(taskRequest).toContain("credential_id=7");
  });
});

describe("TasksPageContent sorting and mobile keyboard", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    wsMock.holder.listener = null;
    mockMountReads();
    useAppStore.setState({ currentPermissions: ["agents.write"] });
  });

  it("sends sort controls to the server and resets the page", async () => {
    await renderPage();
    const initial = getMock.mock.calls.find(([path]) => String(path).includes("pageSize=50"))?.[0] as string;
    expect(initial).toContain("sort=created_at");
    expect(initial).toContain("dir=desc");
    getMock.mockClear();

    fireEvent.keyDown(screen.getByRole("columnheader", { name: /tasks\.col_type/ }), { key: "Enter" });
    await waitFor(() => {
      const request = getMock.mock.calls.find(([path]) => String(path).includes("pageSize=50"))?.[0] as string;
      expect(request).toContain("sort=type");
      expect(request).toContain("dir=asc");
      expect(request).toContain("page=1");
    });
  });

  it("does not open task details when activating a mobile card action", async () => {
    vi.mocked(window.matchMedia).mockImplementation((query: string) => ({
      matches: query.includes("639"),
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    }));
    render(
      <MemoryRouter>
        <TasksPageContent />
      </MemoryRouter>,
    );
    const card = await screen.findByTestId("task-card");
    const cancel = screen.getByRole("button", { name: "tasks.cancel" });
    fireEvent.keyDown(cancel, { key: "Enter" });
    expect(screen.queryByRole("dialog")).toBeNull();

    fireEvent.keyDown(card, { key: "Enter" });
    expect(await screen.findByRole("dialog")).toBeTruthy();
  });

  it("hides task mutations from read-only operators", async () => {
    useAppStore.setState({ currentPermissions: ["tasks.read"] });
    render(
      <MemoryRouter>
        <TasksPageContent />
      </MemoryRouter>,
    );
    expect(await screen.findByText("whoami")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "tasks.cancel" })).toBeNull();
  });
});
