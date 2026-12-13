// Display configuration only. The API independently fixes and verifies its product identity.
export type AppProduct = "studio" | "drama" | "commerce";
const configured = import.meta.env.VITE_APP_PRODUCT || "studio";
if (!["studio", "drama", "commerce"].includes(configured)) throw new Error("Invalid VITE_APP_PRODUCT");
export const appProduct = configured as AppProduct;
export const productHomePaths: Record<AppProduct, string> = { studio: "/", drama: "/drama", commerce: "/ecommerce" };
