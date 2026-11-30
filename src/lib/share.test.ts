import { describe, expect, it } from "vitest";
import {
  buildPrivilegeShareUrl,
  buildShareTooltip,
  buildTodoShareUrl,
  buildWorkflowShareUrl,
} from "./share";

describe("buildWorkflowShareUrl", () => {
  it("拼出子路径部署下的工单详情直链", () => {
    expect(buildWorkflowShareUrl("https://archery.example.com/archery", 5338)).toBe(
      "https://archery.example.com/archery/detail/5338/",
    );
  });

  it("规范化 baseURL 的尾部斜杠", () => {
    expect(buildWorkflowShareUrl("https://archery.example.com/archery///", 5338)).toBe(
      "https://archery.example.com/archery/detail/5338/",
    );
  });

  it("去掉 baseURL 首尾空白", () => {
    expect(buildWorkflowShareUrl("  https://archery.example.com/archery  ", 42)).toBe(
      "https://archery.example.com/archery/detail/42/",
    );
  });

  it("baseURL 为空时不生成相对链接", () => {
    expect(buildWorkflowShareUrl("   ", 42)).toBe("");
  });

  it("工单号非法时不生成链接", () => {
    expect(buildWorkflowShareUrl("https://archery.example.com/archery", 0)).toBe("");
  });
});

describe("buildPrivilegeShareUrl", () => {
  it("拼出权限申请单详情直链", () => {
    expect(buildPrivilegeShareUrl("https://archery.example.com/archery", 128)).toBe(
      "https://archery.example.com/archery/queryapplydetail/128/",
    );
  });

  it("规范化 baseURL 的尾部斜杠", () => {
    expect(buildPrivilegeShareUrl("https://archery.example.com/archery///", 128)).toBe(
      "https://archery.example.com/archery/queryapplydetail/128/",
    );
  });

  it("去掉 baseURL 首尾空白", () => {
    expect(buildPrivilegeShareUrl("  https://archery.example.com/archery  ", 7)).toBe(
      "https://archery.example.com/archery/queryapplydetail/7/",
    );
  });

  it("baseURL 为空时不生成相对链接", () => {
    expect(buildPrivilegeShareUrl("   ", 7)).toBe("");
  });

  it("申请单号非法时不生成链接", () => {
    expect(buildPrivilegeShareUrl("https://archery.example.com/archery", -1)).toBe("");
  });
});

describe("buildTodoShareUrl", () => {
  it("拼出待办审批入口直链", () => {
    expect(buildTodoShareUrl("https://archery.example.com/archery", 91)).toBe(
      "https://archery.example.com/archery/workflow/91/",
    );
  });

  it("规范化 baseURL 的尾部斜杠", () => {
    expect(buildTodoShareUrl("https://archery.example.com/archery///", 91)).toBe(
      "https://archery.example.com/archery/workflow/91/",
    );
  });

  it("去掉 baseURL 首尾空白", () => {
    expect(buildTodoShareUrl("  https://archery.example.com/archery  ", 7)).toBe(
      "https://archery.example.com/archery/workflow/7/",
    );
  });

  it("baseURL 为空时不生成相对链接", () => {
    expect(buildTodoShareUrl("   ", 7)).toBe("");
  });

  it("审批号非法时不生成链接", () => {
    expect(buildTodoShareUrl("https://archery.example.com/archery", 0)).toBe("");
  });
});

describe("buildShareTooltip", () => {
  it("保留标题并另起一行显示链接", () => {
    expect(buildShareTooltip("工单A", "https://archery.example.com/detail/5338/")).toBe(
      "工单A\nhttps://archery.example.com/detail/5338/",
    );
  });

  it("链接为空时只显示标题", () => {
    expect(buildShareTooltip("工单A", "")).toBe("工单A");
  });

  it("标题为空时只显示链接", () => {
    expect(buildShareTooltip("", "https://archery.example.com/detail/5338/")).toBe(
      "https://archery.example.com/detail/5338/",
    );
  });

  it("去掉标题首尾空白", () => {
    expect(buildShareTooltip("  工单A  ", "https://archery.example.com/detail/1/")).toBe(
      "工单A\nhttps://archery.example.com/detail/1/",
    );
  });

  it("标题与链接都为空时返回空串", () => {
    expect(buildShareTooltip("  ", "")).toBe("");
  });
});
