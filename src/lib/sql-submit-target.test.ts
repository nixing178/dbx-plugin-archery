import { describe, expect, it } from "vitest";
import i18nSource from "../i18n.ts?raw";
import submitSource from "../views/SqlSubmitView.vue?raw";

function targetBlock(): string {
  const start = submitSource.indexOf('t("workflow.groupTarget")');
  const end = submitSource.indexOf('t("workflow.groupExec")', start);
  expect(start, "未找到目标库区块起点").toBeGreaterThan(-1);
  expect(end, "未找到目标库区块终点").toBeGreaterThan(start);
  return submitSource.slice(start, end);
}

describe("SQL 上线目标库选择", () => {
  it("组、实例、库改用 PickerSelect，不再用原生 select", () => {
    const block = targetBlock();
    expect(block.match(/<PickerSelect\b/g) ?? []).toHaveLength(3);
    expect(block).not.toMatch(/<select\b/);
  });

  it("三个下拉都绑定选中回调，实例按类型分组", () => {
    const block = targetBlock();
    expect(block).toMatch(/@update:model-value="onGroupPick"/);
    expect(block).toMatch(/@update:model-value="onInstancePick"/);
    expect(block).toMatch(/@update:model-value="onDatabasePick"/);
    expect(block).toMatch(/:groups="instancePickerGroups"/);
  });

  it("库为空有提示，实例为空提示带出支持上线标签要求", () => {
    expect(targetBlock()).toMatch(/t\("workflow\.databaseEmpty"\)/);
    expect(i18nSource.match(/"workflow\.databaseEmpty":/g) ?? []).toHaveLength(2);
    expect(i18nSource).toMatch(/"workflow\.instanceEmpty":\s*"[^"]*(支持上线|release-enabled)/);
  });
});
