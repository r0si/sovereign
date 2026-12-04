import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ScreenStage, type ScreenZoom } from "./screen-stage";

const t = (k: string) => k;

function renderStage(zoom: ScreenZoom, onZoomChange = vi.fn(), onFullscreen?: () => void) {
  const utils = render(
    <ScreenStage
      src="data:image/png;base64,AAAA"
      alt="capture"
      t={t}
      resolution={{ width: 1920, height: 1080 }}
      zoom={zoom}
      onZoomChange={onZoomChange}
      controls
      onFullscreen={onFullscreen}
    />,
  );
  return { ...utils, onZoomChange };
}

describe("ScreenStage", () => {
  it("offers fit, fill and 1:1 and reports the chosen mode", () => {
    const { onZoomChange } = renderStage("fit");
    expect(screen.getByTestId("zoom-fit").getAttribute("aria-pressed")).toBe("true");
    fireEvent.click(screen.getByTestId("zoom-fill"));
    expect(onZoomChange).toHaveBeenCalledWith("fill");
    fireEvent.click(screen.getByTestId("zoom-actual"));
    expect(onZoomChange).toHaveBeenCalledWith("actual");
  });

  it("marks the stage mode so the layout can react", () => {
    const { rerender } = renderStage("fit");
    expect(screen.getByTestId("screen-stage").getAttribute("data-zoom")).toBe("fit");
    rerender(
      <ScreenStage src="data:image/png;base64,AAAA" alt="capture" t={t} zoom="actual" onZoomChange={vi.fn()} controls />,
    );
    expect(screen.getByTestId("screen-stage").getAttribute("data-zoom")).toBe("actual");
  });

  it("only lets 1:1 scroll, since that is the mode larger than the panel", () => {
    const { rerender } = renderStage("fit");
    expect(screen.getByTestId("screen-stage").className).toContain("overflow-hidden");
    rerender(
      <ScreenStage src="data:image/png;base64,AAAA" alt="capture" t={t} zoom="actual" onZoomChange={vi.fn()} controls />,
    );
    expect(screen.getByTestId("screen-stage").className).toContain("overflow-auto");
  });

  it("calls onFullscreen and hides the control when the parent has no handler", () => {
    const onFullscreen = vi.fn();
    const { unmount } = renderStage("fit", vi.fn(), onFullscreen);
    fireEvent.click(screen.getByTestId("stage-fullscreen"));
    expect(onFullscreen).toHaveBeenCalledTimes(1);
    unmount();

    renderStage("fit");
    expect(screen.queryByTestId("stage-fullscreen")).toBeNull();
  });
});
