import { http } from "./request";
import { modelCatalogCanvasID, modelCatalogParams } from "@/lib/model-catalog-context";
import type { PublicChannelModel } from "./logical-models";
import type { PlatformPrice } from "@/lib/platform-models";
import type { DramaModelOption } from "./drama";

type Kind = "image" | "video";
type DramaHints = Record<string, Omit<DramaModelOption, "choice" | "label" | "priceLabel"> & { reason?: string }>;
type Row = {
    id: number;
    model_name: string;
    model_type: Kind;
    model_series: string;
    logical_model: string;
    form_revision: string;
    display_name?: string;
    display_icon?: string;
    display_vendor?: string;
    is_default?: boolean;
    submission: "workbench" | "native_preview";
    price: PlatformPrice;
    capability_revision: string;
    connection_revision: number;
};
type Binding = { id: string; protocol: string; path: string; method: string; modes: string[]; parameter_rules: object; native_reference_inputs: object[] | null; choices?: { parameter_rules: object; native_reference_inputs: object[] | null }[] };
type Form = { editor: string; kind: Kind; default_variant: string; variants: { id: string; gateway_protocol: string; specifications_schema: { type: string; properties: object }; binding: Binding; defaults: object }[] };
type Packet = {
    version: string;
    scope_revision: string;
    revision: string;
    base?: string;
    reset?: boolean;
    unchanged?: boolean;
    order?: number[];
    item_count: number;
    form_count: number;
    forms?: Record<string, Form>;
    drama?: DramaHints;
    upsert?: Row[];
    removed?: number[];
    drop_forms?: string[];
};
type Stored = { scope: string; revision: string; rows: Row[]; forms: Record<string, Form>; drama?: DramaHints };
const key = "studio:personal-media-picker:v2";
const invalid = () => new Error("模型目录或表单版本不一致，请重新加载");
const digest = /^[0-9a-f]{64}$/;
async function sha(text: string) {
    return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(text))), (b) => b.toString(16).padStart(2, "0")).join("");
}

export async function applyStudioPicker(d: Packet, prior?: Stored): Promise<Stored> {
    if (d.version !== "picker-media.v2" || !digest.test(d.scope_revision) || !digest.test(d.revision) || !Number.isSafeInteger(d.item_count) || !Number.isSafeInteger(d.form_count) || d.form_count < 0 || d.form_count > d.item_count) throw invalid();
    if (d.reset ? d.base || d.unchanged || d.removed?.length || d.drop_forms?.length : !prior || prior.scope !== d.scope_revision || prior.revision !== d.base) throw invalid();
    if (d.unchanged) {
        if (
            !prior ||
            d.revision !== prior.revision ||
            prior.rows.length !== d.item_count ||
            Object.keys(prior.forms).length !== d.form_count ||
            d.upsert?.length ||
            d.order?.length ||
            d.removed?.length ||
            d.drop_forms?.length ||
            Object.keys(d.drama ?? {}).length ||
            Object.keys(d.forms ?? {}).length
        )
            throw invalid();
        return prior;
    }
    const old = d.reset ? undefined : prior,
        rows = new Map(old?.rows.map((r) => [r.id, r])),
        forms: Record<string, Form> = Object.assign(Object.create(null), old?.forms);
    const drama: DramaHints | undefined = old?.drama || d.drama ? Object.assign(Object.create(null), old?.drama) : undefined;
    for (const id of d.removed ?? []) if (!rows.delete(id)) throw invalid();
    for (const hash of d.drop_forms ?? []) {
        if (!Object.hasOwn(forms, hash)) throw invalid();
        delete forms[hash];
        if (drama) delete drama[hash];
    }
    await Promise.all(
        Object.entries(d.forms ?? {}).map(async ([hash, form]) => {
            const json = JSON.stringify(form).replace(/[<>&\u2028\u2029]/g, (c) => "\\u" + c.charCodeAt(0).toString(16).padStart(4, "0"));
            if (
                !digest.test(hash) ||
                (await sha(json)) !== hash ||
                form.editor !== "studio-native.v1" ||
                !form.variants?.length ||
                !form.variants.some((v) => v.id === form.default_variant) ||
                new Set(form.variants.map((v) => v.id)).size !== form.variants.length ||
                form.variants.some((v) => !v.id || v.gateway_protocol !== v.binding?.protocol || !v.binding?.parameter_rules || !v.binding?.id || !v.binding?.path || !v.binding?.modes?.length || v.specifications_schema?.type !== "object")
            )
                throw invalid();
            forms[hash] = form;
            if (drama) {
                const hint = d.drama?.[hash];
                if (!hint || hint.capability !== form.kind) throw invalid();
                drama[hash] = hint;
            }
        }),
    );
    const changed = new Set<number>();
    for (const r of d.upsert ?? []) {
        if (
            !Number.isSafeInteger(r.id) ||
            r.id <= 0 ||
            changed.has(r.id) ||
            !r.model_name ||
            !r.capability_revision ||
            !r.price?.version ||
            !Number.isSafeInteger(r.connection_revision) ||
            r.connection_revision < 1 ||
            !["available", "usage_dependent"].includes(r.price.status) ||
            !(r.submission === "workbench" || (r.submission === "native_preview" && r.model_type === "image"))
        )
            throw invalid();
        changed.add(r.id);
        rows.set(r.id, r);
    }
    const order = d.order ?? (rows.size ? (old?.rows.map((r) => r.id) ?? []) : []);
    if (rows.size !== d.item_count || Object.keys(forms).length !== d.form_count || order.length !== rows.size || new Set(order).size !== rows.size) throw invalid();
    const ordered = order.map((id) => {
        const r = rows.get(id);
        if (!r || !digest.test(r.form_revision) || forms[r.form_revision]?.kind !== r.model_type) throw invalid();
        return r;
    });
    if (new Set(ordered.map((r) => r.model_name)).size !== ordered.length || new Set(ordered.map((r) => r.form_revision)).size !== d.form_count) throw invalid();
    return { scope: d.scope_revision, revision: d.revision, rows: ordered, forms, drama };
}

export function studioPickerRows(snapshot: Stored): PublicChannelModel[] {
    return snapshot.rows.map((r) => {
        const f = snapshot.forms[r.form_revision];
        const variants = f.variants.map(({ binding, ...v }) => {
            const { parameter_rules, choices, ...native } = binding;
            return {
                ...v,
                media_generation_v1: r.submission === "workbench",
                native_request_variant: {
                    ...native,
                    native_reference_inputs: native.native_reference_inputs ?? [],
                    request_schema: parameter_rules,
                    ...(choices && { supply_alternatives: choices.map(({ parameter_rules, ...s }) => ({ ...s, native_reference_inputs: s.native_reference_inputs ?? [], request_schema: parameter_rules })) }),
                },
            };
        });
        return {
            id: String(r.id),
            modelKey: r.model_name,
            displayName: r.display_name || r.model_name,
            icon: r.display_icon || "",
            channelLabel: r.display_vendor,
            capability: r.model_type,
            available: true,
            pricingMode: "platform",
            priceLabel: "",
            protocol: r.model_type === "video" ? "newapi" : r.submission === "native_preview" ? "gemini" : "openai-image",
            platform: {
                ...r,
                state: "detail",
                price_version: r.price.version,
                invocation_status: "available",
                content: { display_name: r.display_name || r.model_name },
                media_generation_profile: { contract_version: "media-generation.v1", default_variant: f.default_variant, revision: r.capability_revision, connection_revision: r.connection_revision, price_version: r.price.version, variants },
            },
        };
    });
}
export function clearStudioPicker() {
    try {
        sessionStorage.removeItem(key);
    } catch {
        /* optional storage */
    }
}
export async function readStudioPicker(user: string, session: string, current: () => boolean, drama = false) {
    if (!user || !session || !current()) throw invalid();
    const owner = JSON.stringify([user, session, modelCatalogCanvasID(), ...(drama ? ["drama"] : [])]);
    let prior: Stored | undefined;
    try {
        const saved = JSON.parse(sessionStorage.getItem(key) ?? "null");
        if (saved?.owner === owner && (await sha(saved.payload)) === saved.checksum) prior = JSON.parse(saved.payload);
    } catch {
        /* cold read */
    }
    try {
        const d = await http.get<Packet>("/model-catalog/media-snapshot", { params: { ...modelCatalogParams(), ...(prior ? { base_revision: prior.revision } : {}) } });
        const next = await applyStudioPicker(d, prior);
        if (drama && next.rows.some((row) => row.submission !== "workbench" || !next.drama?.[row.form_revision])) throw invalid();
        if (!current()) throw invalid();
        if (next !== prior) {
            const payload = JSON.stringify(next),
                checksum = await sha(payload);
            if (!current()) throw invalid();
            try {
                sessionStorage.setItem(key, JSON.stringify({ owner, payload, checksum }));
            } catch {
                /* quota is not an authorization result */
            }
        }
        return { models: studioPickerRows(next), revision: next.revision, drama: next.drama && Object.fromEntries(next.rows.map((row) => [row.model_name, next.drama![row.form_revision]])) };
    } catch (error) {
        const status = (error as { status?: number }).status;
        if (current() && (status === 401 || status === 403 || (error instanceof Error && error.message === invalid().message))) clearStudioPicker();
        throw error;
    }
}
