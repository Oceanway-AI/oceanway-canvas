import { expect, test } from "bun:test";
import { loopbackPreviewLogin, platformLoginNext } from "../src/lib/platform-login";

test("Platform callback returns only to a local non-auth page", () => {
    expect(platformLoginNext("/canvas/123?tab=details")).toBe("/canvas/123?tab=details");
    for (const value of [undefined, "https://evil.test", "//evil.test", "/\\evil.test", "/\nevil.test", "/login", "/platform/login/complete?next=/canvas"]) {
        expect(platformLoginNext(value)).toBe("/");
    }
});

test("only loopback HTTP can hand off to an explicitly configured HTTPS preview", () => {
    const local = { protocol: "http:", hostname: "127.0.0.1" };
    const base = "https://test.example/dev/studio/local/";
    expect(loopbackPreviewLogin(local, base, "/projects")).toBe("https://test.example/dev/studio/local/login?next=%2Fprojects");
    expect(loopbackPreviewLogin(local, base, "//elsewhere.test", true)).toBe("https://test.example/dev/studio/local/forgot-password?next=%2F");
    for (const invalid of [undefined, "/relative", "http://host", "https://user@host", base + "?next=evil"]) expect(loopbackPreviewLogin(local, invalid, "/")).toBeUndefined();
    expect(loopbackPreviewLogin({ ...local, hostname: "studio.example" }, base, "/")).toBeUndefined();
    expect(loopbackPreviewLogin({ ...local, protocol: "https:" }, base, "/")).toBeUndefined();
});
