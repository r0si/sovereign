import { act, render, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { MemoryRouter } from "react-router-dom";
import BeaconsPageContent from "./BeaconsPageContent";
import { AGENT_SORT_KEYS, FAILURE_WINDOWS } from "./components/useAgentFilters";

const mocks = vi.hoisted(() => ({
  loadBeacons: vi.fn(),
  loadLocks: vi.fn(),
  noop: vi.fn(),
  subscribe: vi.fn(() => () => {}),
  picker: {
    current: null as null | {
      getState: () => Record<string, unknown>;
      applyState: (state: Record<string, unknown>) => void;
    },
    },
}));

vi.mock("@/lib/i18n", () => ({
  getLocale: () => "en",
  registerFragment: () => {},
  useI18n: () => ({ t: (key: string) => key }),
}));

vi.mock("@/lib/wsContext", () => ({
  useWS: () => ({ subscribe: mocks.subscribe, connected: false }),
}));

vi.mock("@/lib/store", () => ({
  useAppStore: (selector: (state: { isMobile: boolean }) => unknown) => selector({ isMobile: false }),
}));

vi.mock("@/lib/hooks/useVisibleInterval", () => ({ useVisibleInterval: () => {} }));

vi.mock("./components/useAgentData", () => ({
  useAgentData: () => ({
    beacons: [],
    setBeacons: mocks.noop,
    loading: false,
    total: 0,
    error: null,
    setError: mocks.noop,
    allTags: [],
    tagsListError: null,
    refreshTagsList: mocks.noop,
    tagsByAgent: {},
    tagsError: null,
    taskCountMap: {},
    agentLocks: {},
    setAgentLocks: mocks.noop,
    locksLoaded: true,
    locksError: null,
    locksUnread: 0,
    operatorPresence: {},
    setOperatorPresence: mocks.noop,
    loadBeacons: mocks.loadBeacons,
    loadLocks: mocks.loadLocks,
  }),
}));

vi.mock("./components/useAgentModals", () => ({
  useAgentModals: () => ({
    confirm: null,
    setConfirm: mocks.noop,
    cmdModalOpen: false,
    cmdType: "shell",
    cmdText: "",
    setCmdType: mocks.noop,
    setCmdText: mocks.noop,
    closeCmdModal: mocks.noop,
    openCmdModal: mocks.noop,
    quickSleepAgent: null,
    closeQuickSleep: mocks.noop,
    openQuickSleep: mocks.noop,
    sleepInterval: 5,
    sleepJitter: 10,
    setSleepInterval: mocks.noop,
    setSleepJitter: mocks.noop,
    editingNotesId: null,
    closeNotesEdit: mocks.noop,
    openNotesEdit: mocks.noop,
    editNotesText: "",
    setNotesText: mocks.noop,
    screenshotConfirmOpen: false,
    setScreenshotConfirm: mocks.noop,
    batchSleepOpen: false,
    closeBatchSleep: mocks.noop,
    openBatchSleep: mocks.noop,
    batchSleepInterval: 5,
    batchSleepJitter: 10,
    setBatchSleepInterval: mocks.noop,
    setBatchSleepJitter: mocks.noop,
  }),
}));

vi.mock("./components/useAgentBulkOps", () => ({
  useAgentBulkOps: () => ({
    exporting: false,
    batchScreenshot: mocks.noop,
    batchSleep: mocks.noop,
    killAgent: mocks.noop,
    deleteAgent: mocks.noop,
    uninstallAgent: mocks.noop,
    batchDelete: mocks.noop,
    bulkKill: mocks.noop,
    bulkUninstall: mocks.noop,
    bulkTask: mocks.noop,
    handleCmdSubmit: mocks.noop,
    submitQuickSleep: mocks.noop,
    submitNotes: mocks.noop,
    doBatchScreenshot: mocks.noop,
    doBatchSleep: mocks.noop,
    exportCSV: mocks.noop,
  }),
}));

vi.mock("./components/useAgentMenuAction", () => ({
  useAgentMenuAction: () => ({ handleMenuAction: mocks.noop, handleQuickNav: mocks.noop }),
}));

vi.mock("@/components/SavedViewPicker", () => ({
  default: (props: NonNullable<typeof mocks.picker.current>) => {
    mocks.picker.current = props;
    return null;
  },
}));

vi.mock("./components/AgentFilters", () => ({ AgentFilters: () => null }));
vi.mock("./components/AgentBulkBar", () => ({ AgentBulkBar: () => null }));
vi.mock("./components/AgentGrid", () => ({ AgentGrid: () => null }));
vi.mock("./components/AgentContextMenu", () => ({ AgentContextMenu: () => null }));
vi.mock("./components/AgentsTable", () => ({ default: () => null }));
vi.mock("./components/AgentsToolbar", () => ({ default: () => null }));
vi.mock("./components/AgentsConfirmDialogs", () => ({ default: () => null }));

const sortWindows = AGENT_SORT_KEYS.flatMap((sortKey) =>
  FAILURE_WINDOWS.map((failureWindow) => ({ sortKey, failureWindow })),
);

function currentPicker() {
  if (!mocks.picker.current) throw new Error("saved view picker was not rendered");
  return mocks.picker.current;
}

describe("BeaconsPageContent saved views", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.picker.current = null;
  });

  it.each(sortWindows)("round-trips $sortKey sorting with the $failureWindow failure window", async ({ sortKey, failureWindow }) => {
    render(<MemoryRouter><BeaconsPageContent /></MemoryRouter>);
    await waitFor(() => expect(mocks.loadBeacons).toHaveBeenCalled());

    act(() => currentPicker().applyState({ sortKey, sortDir: "asc", failureWindow }));
    await waitFor(() => expect(mocks.loadBeacons).toHaveBeenLastCalledWith(
      "", "", "", 1, 50, "", "", sortKey, "asc", failureWindow,
    ));

    const saved = currentPicker().getState();
    expect(saved).toMatchObject({ sortKey, sortDir: "asc", failureWindow });
    expect(saved).not.toHaveProperty("page_size_page");

    const alternate = sortKey === "status" && failureWindow === "24h"
      ? { sortKey: "hostname", sortDir: "desc", failureWindow: "7d" }
      : { sortKey: "status", sortDir: "desc", failureWindow: "24h" };
    act(() => currentPicker().applyState(alternate));
    await waitFor(() => expect(mocks.loadBeacons).toHaveBeenLastCalledWith(
      "", "", "", 1, 50, "", "", alternate.sortKey, alternate.sortDir, alternate.failureWindow,
    ));

    mocks.loadBeacons.mockClear();
    act(() => currentPicker().applyState(JSON.parse(JSON.stringify(saved)) as Record<string, unknown>));
    await waitFor(() => expect(mocks.loadBeacons).toHaveBeenLastCalledWith(
      "", "", "", 1, 50, "", "", sortKey, "asc", failureWindow,
    ));
  });

  it("ignores the obsolete page field from older saved views", async () => {
    render(<MemoryRouter><BeaconsPageContent /></MemoryRouter>);
    await waitFor(() => expect(mocks.loadBeacons).toHaveBeenCalled());

    act(() => currentPicker().applyState({ sortKey: "failures", sortDir: "desc", failureWindow: "30d", page_size_page: 4 }));

    await waitFor(() => expect(mocks.loadBeacons).toHaveBeenLastCalledWith(
      "", "", "", 1, 50, "", "", "failures", "desc", "30d",
    ));
  });
});
