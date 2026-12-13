import type { ReactNode } from "react";
import { Navigate } from "react-router";
import { productHomePaths, type AppProduct } from "@/lib/app-product";

export function ProductHome({ product, children }: { product: AppProduct; children: ReactNode }) {
    return product === "studio" ? children : <Navigate replace to={productHomePaths[product]} />;
}
