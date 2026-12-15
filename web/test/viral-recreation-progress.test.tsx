import { expect, test } from "bun:test";
import { renderToStaticMarkup } from "react-dom/server";
import { ProductionProgress, productionSteps } from "../src/pages/viral-recreation/production-progress";
import type { RecreationBuildStep, RecreationRun } from "../src/services/api/viral-recreations";

function runWith(steps: RecreationBuildStep[]): RecreationRun {
    return { builds: [{ id: "build-1", source: "film.svrun", state: "paused", final: true, steps }] } as RecreationRun;
}
const base: RecreationBuildStep = { id: "identity", label: "角色造型", producer: "@hypit/gpt-image@1#generate", state: "succeeded", dependsOn: [], inputs: [], outputs: [{ resourceId: "identity-resource" }], model: "gpt-image-2" };

test("production progress counts persisted media and exposes the actual failed step", () => {
    const run = runWith([base, { ...base, id: "scene", label: "转身镜头", producer: "@hypit/seedance@1#generate", state: "failed", error: "生成服务暂时不可用", dependsOn: [base.id], outputs: [] }]);
    const html = renderToStaticMarkup(<ProductionProgress run={run} />);
    expect(html).toContain("1 / 2 项完成");
    expect(html).toContain("转身镜头：生成服务暂时不可用");
    expect(html).toContain("查看制作步骤");
    expect(html).not.toContain("identity-resource");
});

test("compilation helpers do not inflate visible production counts", () => {
    const html = renderToStaticMarkup(
        <ProductionProgress
            run={runWith([
                base,
                { ...base, id: "prompt", label: "Value", producer: "@hypit/text@1#Value", model: undefined },
                { ...base, id: "binding", label: "bind-request-gpt-image-2-images", producer: "@hypit/gpt-image@1#bind-request-gpt-image-2-images", model: undefined },
            ])}
        />,
    );
    expect(html).toContain("1 / 1 项完成");
    expect(html).not.toContain("Value");
    expect(html).not.toContain("bind-request");
});

test("technical producer names are presented as readable production work", () => {
    const html = renderToStaticMarkup(<ProductionProgress run={runWith([{ ...base, label: "look", model: undefined, producer: "@hypit/gpt-image@1#request-gpt-image-2" }])} />);
    expect(html).toContain("生成参考图 1");
    expect(html).not.toContain("look");
});

test("analysis does not invent a fixed step count before a build exists", () => {
    expect(renderToStaticMarkup(<ProductionProgress run={runWith([])} />)).toBe("");
});

test("production order follows inputs through hidden compiler steps", () => {
    const steps = productionSteps(
        runWith([
            { ...base, id: "film", label: "成片", model: undefined, producer: "@hypit/media@1#request-media-mux", dependsOn: ["binding"] },
            { ...base, id: "binding", label: "bind", model: undefined, producer: "@hypit/media@1#bind", dependsOn: ["scene"] },
            { ...base, id: "scene", label: "转身镜头", producer: "@hypit/seedance@1#generate", dependsOn: [base.id] },
            base,
        ]),
    );
    expect(steps.map((step) => step.id)).toEqual(["identity", "scene", "film"]);
});
