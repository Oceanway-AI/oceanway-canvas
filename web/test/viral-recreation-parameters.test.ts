import { expect, test } from "bun:test";
import type { NativeMediaVariant } from "../src/lib/platform-native-media";
import { recreationParameterEdits, recreationReferenceParameters } from "../src/lib/viral-recreation/parameters";

const variant = {
    specifications_schema: {
        properties: {
            "/ratio": { enum: ["16:9", "1:1", "9:16"] },
            "/duration": { type: "integer", enum: [4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15] },
            "/resolution": { enum: ["720p"] },
        },
    },
} as unknown as NativeMediaVariant;

test("changing quality does not freeze automatic framing for the next reference", () => {
    const previous = { "/resolution": "720p" };
    const displayed = { ...previous, "/ratio": "9:16", "/duration": 5 };
    expect(recreationParameterEdits(previous, displayed, { ...displayed, "/resolution": "1080p" })).toEqual({ "/resolution": "1080p" });
    expect(recreationParameterEdits(previous, displayed, { ...displayed, "/ratio": "1:1" })).toEqual({ ...previous, "/ratio": "1:1" });
    expect(recreationParameterEdits(previous, displayed, {})).toEqual({});
});

test("portrait reference enters the request with portrait framing and selected duration", () => {
    expect(recreationReferenceParameters({ "/resolution": "720p" }, variant, { width: 720, height: 1280, durationMs: 5000 })).toEqual({ "/resolution": "720p", "/ratio": "9:16", "/duration": 5 });
});
test("explicit output settings win while template dimensions remain a reference", () => {
    expect(recreationReferenceParameters({ "/ratio": "1:1", "/duration": 10 }, variant, { width: 720, height: 1280, durationMs: 5000 })).toEqual({ "/ratio": "1:1", "/duration": 10 });
});
test("container audio padding does not choose an unsupported duration", () => {
    expect(recreationReferenceParameters({}, variant, { width: 1920, height: 1080, durationMs: 15020 })).toEqual({ "/ratio": "16:9", "/duration": 15 });
});
test("automatic framing is used only when published", () => {
    const automatic = { specifications_schema: { properties: { "/aspect_ratio": { enum: ["auto", "9:16"] } } } } as unknown as NativeMediaVariant;
    expect(recreationReferenceParameters({}, automatic, { width: 720, height: 1280, durationMs: 5000 })).toEqual({ "/aspect_ratio": "auto" });
});

test("nullable model fields keep automatic framing and integer duration", () => {
    const nullable = { specifications_schema: { properties: { "/metadata": { type: ["object", "null"] }, "/ratio": { enum: ["16:9", "9:16"] }, "/duration": { type: ["integer", "null"], minimum: 2, maximum: 15 } } } } as unknown as NativeMediaVariant;
    expect(recreationReferenceParameters({}, nullable, { width: 720, height: 1280, durationMs: 8050 })).toEqual({ "/ratio": "9:16", "/duration": 8 });
});
