import { create } from "zustand";

// The embedded editor owns its Agent. Keep the host's existing panel mounted
// (and its draft intact), but hide it until the host route is left.
export const useSuiteCanvasHostStore = create<{ canvasId: string }>(() => ({ canvasId: "" }));
