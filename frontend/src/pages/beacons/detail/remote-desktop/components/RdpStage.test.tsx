import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import RdpStage from "./RdpStage";

type Props = React.ComponentProps<typeof RdpStage>;

function makeProps(overrides: Partial<Props> = {}): Props {
  return {
    t: (key: string) => key,
    status: "connected",
    inputEnabled: true,
    live: true,
    liveMode: true,
    lastUpdate: "12:00",
    wsLive: false,
    screenData: null,
    liveError: "",
    liveInputError: "",
    qualityError: "",
    qualityNotice: "",
    stats: null,
    pointerUnavailable: false,
    isFullscreen: false,
    onExitFullscreen: vi.fn(),
    onStop: vi.fn(),
    nativeWidth: 1920,
    nativeHeight: 1080,
    mouseX: 0,
    mouseY: 0,
    showCursor: false,
    containerRef: { current: null },
    imgRef: { current: null },
    videoRef: { current: null },
    regionCanvasRef: { current: null },
    regionOn: false,
    regionError: "",
    cameraView: false,
    tileFrame: null,
    onImageLoad: vi.fn(),
    onVideoPlaying: vi.fn(),
    onClick: vi.fn(),
    onContextMenu: vi.fn(),
    onMouseDown: vi.fn(),
    onPointerDown: vi.fn(),
    onPointerMove: vi.fn(),
    onPointerUp: vi.fn(),
    onPointerCancel: vi.fn(),
    onLostPointerCapture: vi.fn(),
    onWheel: vi.fn(),
    onMouseLeave: vi.fn(),
    ...overrides,
  };
}

describe("RdpStage", () => {
  it("shows reconnect state instead of a connected overlay", () => {
    render(<RdpStage {...makeProps({ status: "reconnecting" })} />);
    expect(screen.getAllByText("agents.rdp_reconnecting")).toHaveLength(2);
    expect(screen.queryByText("agents.rdp_starting_session")).toBeNull();
  });

  it("renders live media statistics and placeholders", () => {
    const { rerender } = render(<RdpStage {...makeProps()} />);
    expect(screen.getAllByText("—").length).toBeGreaterThan(0);
    rerender(<RdpStage {...makeProps({ stats: {
      fps: 29.6, bitrateKbps: 2500, lossPct: 1.2, droppedFrames: 0,
      jitterMs: 4, rttMs: 42.4, rttKnown: true, width: 1920, height: 1080,
    } })} />);
    expect(screen.getByText("30")).toBeTruthy();
    expect(screen.getByText("2.5 Mbps")).toBeTruthy();
    expect(screen.getByText("1.2%")).toBeTruthy();
    expect(screen.getByText("42 ms")).toBeTruthy();
    expect(screen.getByText("1920×1080")).toBeTruthy();
  });

  it("keeps exit and stop controls available in fullscreen", () => {
    const props = makeProps({ isFullscreen: true });
    render(<RdpStage {...props} />);
    fireEvent.click(screen.getByRole("button", { name: "agents.rdp_exit_fullscreen" }));
    fireEvent.click(screen.getByRole("button", { name: "agents.rdp_stop" }));
    expect(props.onExitFullscreen).toHaveBeenCalledOnce();
    expect(props.onStop).toHaveBeenCalledOnce();
  });

  it("shows view-only and target pointer limitations", () => {
    const { rerender } = render(<RdpStage {...makeProps({ inputEnabled: false })} />);
    expect(screen.getByText("agents.rdp_view_only")).toBeTruthy();
    rerender(<RdpStage {...makeProps({ inputEnabled: false, pointerUnavailable: true })} />);
    expect(screen.getByText("agents.rdp_pointer_unavailable")).toBeTruthy();
  });
});
