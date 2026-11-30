// 项目未装 @types/node；测试在 Node 环境直接读 CSS 源文件，避免 ?raw/?inline 被 CSS 插件清空。
// @ts-expect-error node:fs 在 Vitest 运行时可用，仅缺类型声明。
import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import auditSource from "../views/AuditOnlineView.vue?raw";
import privilegeSource from "../views/PrivilegesView.vue?raw";
import todoSource from "../views/TodoView.vue?raw";

const styleSource = readFileSync(new URL("../style.css", import.meta.url), "utf8");

function tableOf(source: string, marker: string): string {
  const start = source.indexOf(marker);
  expect(start, `未找到表格：${marker}`).toBeGreaterThan(-1);
  const end = source.indexOf("</table>", start);
  expect(end).toBeGreaterThan(start);
  return source.slice(start, end);
}

function headerKeys(table: string): string[] {
  const start = table.indexOf("<thead>");
  const end = table.indexOf("</thead>", start);
  const head = table.slice(start, end);
  return [...head.matchAll(/<th[^>]*>\s*\{\{\s*t\("([^"]+)"\)\s*\}\}\s*<\/th>/g)].map(
    (match) => match[1],
  );
}

describe("工单列表的编号列", () => {
  it("SQL 上线工单表头：编号在工单名称左侧", () => {
    const table = tableOf(auditSource, 'class="data-table privilege-table workflow-table"');
    expect(headerKeys(table).slice(0, 2)).toEqual(["workflow.colWorkflowId", "workflow.colTitle"]);
  });

  it("SQL 上线工单行首格绑定工单号", () => {
    const table = tableOf(auditSource, 'class="data-table privilege-table workflow-table"');
    expect(table).toMatch(/<td[^>]*>\s*\{\{\s*item\.row\.id\s*\}\}\s*<\/td>/);
  });

  it("权限申请单表头：编号在工单名称左侧", () => {
    const table = tableOf(privilegeSource, 'class="data-table privilege-table privilege-apply-table"');
    expect(headerKeys(table).slice(0, 2)).toEqual(["privilege.colApplyId", "privilege.colTitle"]);
  });

  it("权限申请单行首格绑定申请单号", () => {
    const table = tableOf(privilegeSource, 'class="data-table privilege-table privilege-apply-table"');
    expect(table).toMatch(/<td[^>]*>\s*\{\{\s*row\.applyId\s*\}\}\s*<\/td>/);
  });

  it("待办表头：编号在申请标题左侧", () => {
    const table = tableOf(todoSource, 'class="data-table todo-table"');
    expect(headerKeys(table).slice(0, 2)).toEqual(["todo.colAuditId", "todo.colTitle"]);
  });

  it("待办行首格绑定审批编号", () => {
    const table = tableOf(todoSource, 'class="data-table todo-table"');
    expect(table).toMatch(/<td[^>]*>\s*\{\{\s*row\.auditId\s*\}\}\s*<\/td>/);
  });

  it("三张表的编号列固定 56px，标题列吸收剩余宽度", () => {
    for (const selector of [
      "\\.workflow-table th:nth-child\\(1\\)",
      "\\.privilege-table th:nth-child\\(1\\)",
      "\\.todo-table th:nth-child\\(1\\)",
    ]) {
      expect(styleSource).toMatch(new RegExp(`${selector}\\s*\\{\\s*width:\\s*56px;`));
    }
    for (const selector of [
      "\\.workflow-table th:nth-child\\(2\\)",
      "\\.privilege-table th:nth-child\\(2\\)",
      "\\.todo-table th:nth-child\\(2\\)",
    ]) {
      expect(styleSource).toMatch(new RegExp(`${selector}\\s*\\{\\s*width:\\s*auto;`));
    }
    expect(styleSource).toMatch(/\.privilege-table th:nth-child\(12\)/);
  });

  it("页面级列宽覆盖规则也按新列序生效", () => {
    expect(styleSource).toMatch(
      /\.workflow-page \.workflow-table th:nth-child\(1\)\s*\{\s*width:\s*56px;/,
    );
    expect(styleSource).toMatch(
      /\.workflow-page \.workflow-table th:nth-child\(2\)\s*\{\s*width:\s*auto;/,
    );
    expect(styleSource).toMatch(/\.workflow-page \.workflow-table th:nth-child\(11\)/);
    expect(styleSource).not.toMatch(
      /\.workflow-page \.workflow-table th:nth-child\(1\)\s*\{\s*width:\s*18%;/,
    );

    expect(styleSource).toMatch(
      /\.privilege-page \.privilege-apply-table th:nth-child\(1\)\s*\{\s*width:\s*56px;/,
    );
    expect(styleSource).toMatch(
      /\.privilege-page \.privilege-apply-table th:nth-child\(2\)\s*\{\s*width:\s*auto;/,
    );
    expect(styleSource).toMatch(/\.privilege-page \.privilege-apply-table th:nth-child\(12\)/);
    expect(styleSource).not.toMatch(
      /\.privilege-page \.privilege-apply-table th:nth-child\(1\)\s*\{\s*width:\s*14%;/,
    );

    // 窄窗口规则整体右移一列，仍压在状态/实例/库/组上。
    expect(styleSource).toMatch(
      /\.workflow-page \.workflow-table th:nth-child\(5\)\s*\{\s*width:\s*13%;/,
    );
    expect(styleSource).toMatch(
      /\.workflow-page \.workflow-table th:nth-child\(10\)\s*\{\s*width:\s*7%;/,
    );

    // 表头四个汉字与多位数字都要完整显示，首列左右内边距必须收紧。
    expect(styleSource).toMatch(
      /\.workflow-page \.workflow-table th:nth-child\(1\),\s*\.workflow-page \.workflow-table td:nth-child\(1\)[\s\S]{0,220}padding-left:\s*8px;/,
    );
  });
});

describe("待办列表的快捷分享按钮", () => {
  it("操作列在审核按钮旁提供分享入口并绑定 shareTodo(row)", () => {
    expect(todoSource).toMatch(
      /class="[^"]*todo-share[^"]*"[\s\S]{0,200}@click="shareTodo\(row\)"/,
    );
  });
});

describe("工单名称悬浮显示链接", () => {
  it("SQL 上线工单名称绑定标题与直链提示", () => {
    expect(auditSource).toMatch(
      /:title="titleTooltip\(item\.row\.workflowName, item\.row\.id\)"/,
    );
  });

  it("权限申请单名称绑定标题与直链提示", () => {
    expect(privilegeSource).toMatch(/:title="titleTooltip\(row\.title, row\.applyId\)"/);
  });

  it("待办名称绑定标题与直链提示", () => {
    expect(todoSource).toMatch(/:title="titleTooltip\(row\.title, row\.auditId\)"/);
  });
});
