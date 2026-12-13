import { expect, test } from "bun:test";
import { Window } from "happy-dom";
import { createRoot } from "react-dom/client";
import { act } from "react";
import { MemoryRouter, Route, Routes } from "react-router";
import { ProductHome } from "../src/components/layout/product-home";

test("fixed product root opens its professional home without creating a Studio draft", async () => {
    const dom = new Window({ url: "https://test.oceanway.tech/" });
    const previous = { window: globalThis.window, document: globalThis.document };
    Object.assign(globalThis, { window: dom, document: dom.document, IS_REACT_ACT_ENVIRONMENT: true });
    try {
        for (const product of ["studio", "drama", "commerce"] as const) {
            const el = dom.document.createElement("div");
            dom.document.body.append(el);
            const root = createRoot(el as unknown as HTMLElement);
            let studioMounted = 0;
            function Studio() {
                studioMounted++;
                return <span>Studio home</span>;
            }
            await act(async () =>
                root.render(
                    <MemoryRouter initialEntries={["/"]}>
                        <Routes>
                            <Route
                                path="/"
                                element={
                                    <ProductHome product={product}>
                                        <Studio />
                                    </ProductHome>
                                }
                            />
                            <Route path="/drama" element={<span>Drama home</span>} />
                            <Route path="/ecommerce" element={<span>Commerce home</span>} />
                        </Routes>
                    </MemoryRouter>,
                ),
            );
            expect(el.textContent).toBe(`${product === "studio" ? "Studio" : product === "drama" ? "Drama" : "Commerce"} home`);
            expect(studioMounted).toBe(product === "studio" ? 1 : 0);
            await act(async () => root.unmount());
            el.remove();
        }
    } finally {
        Object.assign(globalThis, previous);
        await dom.happyDOM.abort();
    }
});
