import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { ScreenStage, ZOOM_MAX, ZOOM_MIN, type ScreenZoom } from "./screen-stage";

const t = (k: string) => k;

function renderStage(opts: {
  zoom?: ScreenZoom;
  scale?: number;
  onZoomChange?: (z: ScreenZoom) => void;
  onScaleChange?: (s: number) => void;
  onFullscreen?: () => void;
} = {}) {
  return render(
    <ScreenStage
      src="data:image/png;base64,AAAA"
      alt="capture"
      t={t}
      resolution={{ width: 1920, height: 1080 }}
      zoom={opts.zoom ?? "fit"}
      scale={opts.scale ?? 1}
      onZoomChange={opts.onZoomChange ?? vi.fn()}
      onScaleChange={opts.onScaleChange ?? vi.fn()}
      controls
      onFullscreen={opts.onFullscreen}
    />,
  );
}

describe("ScreenStage", () => {
  it("offers fit and fill", () => {
    const onZoomChange = vi.fn();
    renderStage({ onZoomChange });
    expect(screen.getByTestId("zoom-fit").getAttribute("aria-pressed")).toBe("true");
    expect(screen.getByTestId("zoom-fill").getAttribute("aria-pressed")).toBe("false");
    fireEvent.click(screen.getByTestId("zoom-fill"));
    expect(onZoomChange).toHaveBeenCalledWith("fill");
  });

  it("zooms in and out by quarter steps on the custom scale", () => {
    const onScaleChange = vi.fn();
    const onZoomChange = vi.fn();
    renderStage({ zoom: "fit", onScaleChange, onZoomChange });

    fireEvent.click(screen.getByTestId("zoom-in"));
    // From fit the first press starts at 1.0 and steps to 1.25.
    expect(onScaleChange).toHaveBeenLastCalledWith(1.25);
    expect(onZoomChange).toHaveBeenLastCalledWith("custom");

    fireEvent.click(screen.getByTestId("zoom-out"));
    expect(onScaleChange).toHaveBeenLastCalledWith(0.75);
  });

  it("clamps to the supported range and disables the end stops", () => {
    const onScaleChange = vi.fn();
    const { rerender } = renderStage({ zoom: "custom", scale: ZOOM_MAX, onScaleChange });
    expect(screen.getByTestId("zoom-in").hasAttribute("disabled")).toBe(true);

    rerender(
      <ScreenStage src="data:image/png;base64,AAAA" alt="c" t={t} zoom="custom" scale={ZOOM_MAX} onZoomChange={vi.fn()} onScaleChange={onScaleChange} controls />,
    );
    expect((screen.getByTestId("zoom-in") as HTMLButtonElement).disabled).toBe(true);

    rerender(
      <ScreenStage src="data:image/png;base64,AAAA" alt="c" t={t} zoom="custom" scale={ZOOM_MIN} onZoomChange={vi.fn()} onScaleChange={onScaleChange} controls />,
    );
    expect((screen.getByTestId("zoom-out") as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows the active percentage and marks the mode for the layout", () => {
    renderStage({ zoom: "custom", scale: 2.5 });
    expect(screen.getByTestId("zoom-readout").textContent).toBe("250%");
    expect(screen.getByTestId("screen-stage").getAttribute("data-zoom")).toBe("custom");
    expect(screen.getByTestId("screen-stage").getAttribute("data-scale")).toBe("2.5");
  });

  it("only scrolls when the content exceeds the frame", () => {
    const { rerender } = renderStage({ zoom: "fit" });
    expect(screen.getByTestId("screen-stage").className).toContain("overflow-hidden");

    for (const [zoom, scale, expected] of [
      ["fill", 1, "overflow-auto"],
      ["custom", 2, "overflow-auto"],
      ["custom", 1, "overflow-hidden"],
    ] as const) {
      rerender(
        <ScreenStage src="data:image/png;base64,AAAA" alt="c" t={t} zoom={zoom} scale={scale} onZoomChange={vi.fn()} onScaleChange={vi.fn()} controls />,
      );
      expect(screen.getByTestId("screen-stage").className).toContain(expected);
    }
  });

  it("resets to fit and hides fullscreen when the parent has no handler", () => {
    const onZoomChange = vi.fn();
    const { unmount } = renderStage({ zoom: "custom", scale: 2, onZoomChange });
    fireEvent.click(screen.getByTestId("zoom-reset"));
    expect(onZoomChange).toHaveBeenCalledWith("fit");
    expect(screen.queryByTestId("stage-fullscreen")).toBeNull();
    unmount();

    const onFullscreen = vi.fn();
    renderStage({ onFullscreen });
    fireEvent.click(screen.getByTestId("stage-fullscreen"));
    expect(onFullscreen).toHaveBeenCalledTimes(1);
  });
});
