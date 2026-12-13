import { createContext, type ReactNode } from "react";

// Domain actions occupy the native canvas toolbar without adding a page header.
export const DramaWorkspaceTools = createContext<ReactNode>(null);
