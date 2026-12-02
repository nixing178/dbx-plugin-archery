import { beforeEach, describe, expect, it } from "vitest";
import {
  canRestoreCheckState,
  clearPageState,
  clearSqlDraft,
  clearSubmitPageState,
  readDictState,
  readSqlUiState,
  readSubmitPageState,
  submitSessionKey,
  writeDictState,
  writeSqlDraft,
  writeSubmitPageState,
  type DictPageState,
  type SqlDraftState,
  type SubmitPageState,
} from "./page-state";

const dictState: DictPageState = {
  instanceName: "demo-mysql",
  dbName: "demo_shop",
  keyword: "order",
  scrollTop: 320,
};

const draftState: SqlDraftState = {
  title: "草稿标题",
  demandUrl: "https://example.com/demand",
  groupId: 3,
  instanceId: 12,
  dbName: "demo_schedule",
  sql: "select 1;",
  backup: true,
  runDateStart: "2026-12-01 00:00",
  runDateEnd: "2026-12-02 00:00",
  fileName: "draft.sql",
  importedSql: "select 1;",
  sessionKey: "draft",
  checkSummary: { errorCount: 0, warningCount: 1, rows: [] },
  checkRows: [
    {
      id: 1,
      sql: "select 1;",
      errorLevel: 1,
      errorMessage: "建议补充 WHERE 条件",
      affectedRows: 1,
      executeTime: "0.001",
      backupTime: "0",
      stage: "Execute Successfully",
    },
  ],
  checkedSql: "select 1;",
  checkKeyword: "select",
  expandedCheck: [1],
  checkScrollTop: 48,
  error: "原错误",
  checkError: "原检测错误",
  confirmPending: true,
};

const submitState: SubmitPageState = {
  submitOpen: true,
  submitPrefill: {
    mode: "commit",
    workflowId: 5338,
    title: "原工单",
    groupName: "Test-Express",
    instanceName: "test-express-rw",
    dbName: "schedule-dev",
    sql: "select 1;",
    backup: true,
    runDateStart: "",
    runDateEnd: "",
  },
};

beforeEach(() => clearPageState());

describe("pageState", () => {
  it("首次读取返回 null", () => {
    expect(readDictState("c1")).toBeNull();
    expect(readSqlUiState("c1")).toBeNull();
  });

  it("字典页状态按连接隔离并可覆盖", () => {
    writeDictState("c1", dictState);
    writeDictState("c2", { ...dictState, dbName: "other" });
    expect(readDictState("c1")).toEqual(dictState);
    expect(readDictState("c2")?.dbName).toBe("other");
    writeDictState("c1", { ...dictState, keyword: "customer" });
    expect(readDictState("c1")?.keyword).toBe("customer");
  });

  it("SQL 草稿按连接隔离并可覆盖", () => {
    writeSqlDraft("c1", draftState);
    writeSqlDraft("c2", { ...draftState, title: "另一个草稿" });
    expect(readSqlUiState("c1")).toEqual(draftState);
    expect(readSqlUiState("c2")?.title).toBe("另一个草稿");
    writeSqlDraft("c1", { ...draftState, title: "改过的标题" });
    expect(readSqlUiState("c1")?.title).toBe("改过的标题");
  });

  it("读出的是副本，修改它不会污染缓存", () => {
    writeDictState("c1", dictState);
    writeSqlDraft("c1", draftState);
    const dict = readDictState("c1");
    const draft = readSqlUiState("c1");
    if (!dict || !draft) throw new Error("state missing");
    dict.keyword = "changed";
    draft.sql = "select 2;";
    expect(readDictState("c1")?.keyword).toBe("order");
    expect(readSqlUiState("c1")?.sql).toBe("select 1;");
  });

  it("clearSqlDraft 只清草稿，不动字典页状态", () => {
    writeDictState("c1", dictState);
    writeSqlDraft("c1", draftState);
    clearSqlDraft("c1");
    expect(readDictState("c1")).toEqual(dictState);
    expect(readSqlUiState("c1")).toBeNull();
  });

  it("clearPageState 可按连接清空或全清", () => {
    writeDictState("c1", dictState);
    writeSqlDraft("c1", draftState);
    writeDictState("c2", dictState);
    clearPageState("c1");
    expect(readDictState("c1")).toBeNull();
    expect(readSqlUiState("c1")).toBeNull();
    expect(readDictState("c2")).toEqual(dictState);
    clearPageState();
    expect(readDictState("c2")).toBeNull();
  });

  it("检测结果随草稿一直保留，不因时间过期", () => {
    writeSqlDraft("c1", draftState);
    const saved = readSqlUiState("c1");
    expect(saved?.title).toBe("草稿标题");
    expect(saved?.sql).toBe("select 1;");
    expect(saved?.checkSummary).toEqual(draftState.checkSummary);
    expect(saved?.checkRows).toEqual(draftState.checkRows);
    expect(saved?.checkedSql).toBe("select 1;");
    expect(saved?.checkKeyword).toBe("select");
    expect(saved?.expandedCheck).toEqual([1]);
    expect(saved?.checkScrollTop).toBe(48);
    expect(saved?.error).toBe("原错误");
    expect(saved?.checkError).toBe("原检测错误");
    expect(saved?.confirmPending).toBe(true);
  });

  it("prefill 路径只在 SQL 与会话都一致时恢复检测态", () => {
    expect(canRestoreCheckState(undefined, "select 1;", "draft", "draft")).toBe(true);
    expect(canRestoreCheckState("select 1;\n", "select 1;", "commit:1", "commit:1")).toBe(true);
    expect(canRestoreCheckState("select 2;", "select 1;", "draft", "draft")).toBe(false);
    expect(canRestoreCheckState("select 1;", "select 1;", "commit:5338", "other:5338")).toBe(false);
  });

  it("提交会话标识区分草稿与两种工单入口", () => {
    expect(submitSessionKey(null)).toBe("draft");
    expect(submitSessionKey(submitState.submitPrefill)).toBe("commit:5338");
    expect(submitSessionKey({ ...submitState.submitPrefill!, mode: "other" })).toBe("other:5338");
  });

  it("readSqlUiState 返回的数组是副本", () => {
    writeSqlDraft("c1", draftState);
    const saved = readSqlUiState("c1");
    saved?.checkRows.push({ ...draftState.checkRows[0], id: 99 });
    saved?.expandedCheck.push(99);
    expect(readSqlUiState("c1")?.checkRows).toHaveLength(1);
    expect(readSqlUiState("c1")?.expandedCheck).toEqual([1]);
  });

  it("提交页打开状态与 prefill 按连接隔离，可单独清空", () => {
    writeSubmitPageState("c1", submitState);
    writeSubmitPageState("c2", { submitOpen: false, submitPrefill: null });
    expect(readSubmitPageState("c1")).toEqual(submitState);
    expect(readSubmitPageState("c2")).toEqual({ submitOpen: false, submitPrefill: null });
    const copy = readSubmitPageState("c1");
    if (!copy?.submitPrefill) throw new Error("prefill missing");
    copy.submitPrefill.title = "改过的";
    expect(readSubmitPageState("c1")?.submitPrefill?.title).toBe("原工单");
    clearSubmitPageState("c1");
    expect(readSubmitPageState("c1")).toBeNull();
    expect(readSqlUiState("c1")).toBeNull();
  });
});
