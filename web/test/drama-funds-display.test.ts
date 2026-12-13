import { expect, test } from "bun:test";
import { dramaSettledPoints, dramaFundsState } from "../src/lib/drama/funds-display";
test("authoritative decimal amounts keep precision and distinguish zero from missing", () => {
    expect(dramaSettledPoints("0")).toBe("0 积分");
    expect(dramaSettledPoints("123.000001")).toBe("123.000001 积分");
    expect(dramaSettledPoints(undefined)).toBe("费用明细待同步");
    for (const bad of ["", "NaN", "-3", "1e5", " 0", "01"]) expect(dramaSettledPoints(bad)).toBe("费用明细待同步");
});
test("missing funds state is not treated as settled", () => {
    expect(dramaFundsState("settled")).toBe("已结算");
    expect(dramaFundsState("released")).toBe("预占已释放");
    expect(dramaFundsState(undefined)).toBe("费用明细待同步");
});
test("released failures are uncharged while reserved and settled receipts remain distinct", () => {
    expect(dramaSettledPoints(undefined, "released")).toBe("未计费");
    expect(dramaSettledPoints("0", "released")).toBe("未计费");
    expect(dramaSettledPoints(undefined, "not_applicable")).toBe("未计费");
    expect(dramaSettledPoints("0", "reserved")).toBe("待结算");
    expect(dramaSettledPoints(undefined, "pending")).toBe("待结算");
    expect(dramaSettledPoints("25.000001", "settled")).toBe("25.000001 积分");
});
