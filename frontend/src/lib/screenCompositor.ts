import { useCallback, useEffect, useRef } from "react";

/**
 * Composites damage-rectangle patches onto the last full frame.
 *
 * The agent sends a full JPEG whenever anything is uncertain (first frame,
 * periodic refresh, resize) and small JPEGs of only the changed region in
 * between. Rendering a patch as-is would show a fragment, so every patch is
 * drawn into a canvas that still holds the last full frame, and the canvas is
 * what the viewer displays.
 *
 * The patch is decoded through the same blob/data URL the caller already has,
 * so nothing here re-implements image decoding.
 */
export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

/** parseRect reads the agent's "x,y,w,h" metadata; malformed input means "full frame". */
export function parseRect(raw?: string | null): Rect | null {
  if (!raw) return null;
  const parts = raw.split(",").map((p) => Number.parseInt(p.trim(), 10));
  if (parts.length !== 4 || parts.some((n) => !Number.isFinite(n))) return null;
  const [x, y, w, h] = parts;
  if (x < 0 || y < 0 || w <= 0 || h <= 0) return null;
  return { x, y, w, h };
}

/**
 * clampPatch clips a damage rectangle to the canvas it will be painted into.
 * It returns null when nothing of the patch lands inside: a stale rect from a
 * previous resolution would otherwise draw a fragment over the wrong pixels.
 */
export function clampPatch(rect: Rect, width: number, height: number): Rect | null {
  if (width <= 0 || height <= 0) return null;
  // The patch's own origin must land inside the frame. Clamping a fully
  // out-of-frame origin onto the last column would paint a one-pixel sliver
  // instead of reporting that the rect does not belong to this canvas.
  if (rect.x < 0 || rect.y < 0 || rect.x >= width || rect.y >= height) return null;
  const w = Math.min(rect.w, width - rect.x);
  const h = Math.min(rect.h, height - rect.y);
  if (w <= 0 || h <= 0) return null;
  return { x: rect.x, y: rect.y, w, h };
}

export interface FrameCompositor {
  /**
   * Draw one frame; rect null means "this is a full frame". Returns the
   * displayable URL, or null when the input cannot be displayed: a patch that
   * arrives before any full frame has no base to composite onto, and showing the
   * fragment alone would replace the viewer with a 64 px corner.
   */
  draw: (src: string, rect: Rect | null) => Promise<string | null>;
  /** Forget the accumulated frame (agent switch, stream stop). */
  reset: () => void;
}

export function useFrameCompositor(): FrameCompositor {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const ownedUrlRef = useRef<string | null>(null);
  const generationRef = useRef(0);

  const release = useCallback(() => {
    if (ownedUrlRef.current) {
      URL.revokeObjectURL(ownedUrlRef.current);
      ownedUrlRef.current = null;
    }
  }, []);

  const reset = useCallback(() => {
    generationRef.current += 1;
    canvasRef.current = null;
    release();
  }, [release]);

  useEffect(() => () => { release(); }, [release]);

  const draw = useCallback(async (src: string, rect: Rect | null): Promise<string | null> => {
    const gen = generationRef.current;
    const img = new Image();
    img.src = src;
    try {
      await img.decode();
    } catch {
      // A frame that will not decode is not a frame: keep showing the last one.
      return src;
    }
    if (gen !== generationRef.current) return src;

    let canvas = canvasRef.current;
    if (rect && !canvas) {
      // No base frame to composite onto yet: the stream just started, the
      // operator switched agents, or the console was opened mid-stream. Creating
      // a canvas here would size it to the PATCH, so the viewer would show one
      // damage rectangle blown up to full size. Drop it and let the agent's next
      // keyframe establish the baseline.
      return null;
    }
    if (!canvas || !rect) {
      canvas = document.createElement("canvas");
      canvas.width = img.naturalWidth;
      canvas.height = img.naturalHeight;
      canvasRef.current = canvas;
    }
    const ctx = canvas.getContext("2d");
    if (!ctx) return rect ? null : src;
    if (rect) {
      // Clamp so a stale rect from a previous resolution cannot paint outside.
      const target = clampPatch(rect, canvas.width, canvas.height);
      if (!target) return null;
      ctx.drawImage(img, 0, 0, img.naturalWidth, img.naturalHeight, target.x, target.y, target.w, target.h);
    } else {
      ctx.drawImage(img, 0, 0);
    }

    const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/jpeg", 0.85));
    // A patch that could not be re-encoded is not displayable on its own; a full
    // frame still is.
    if (!blob || gen !== generationRef.current) return rect ? null : src;
    release();
    const url = URL.createObjectURL(blob);
    ownedUrlRef.current = url;
    return url;
  }, [release]);

  return { draw, reset };
}
