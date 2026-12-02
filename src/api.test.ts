import { beforeEach, describe, expect, it, vi } from "vitest";
import { archeryApi, clearRequestCache, setConnectionId } from "./api";

type HostInvoke = ReturnType<typeof vi.fn>;

function stubHost(): HostInvoke {
  const invoke = vi.fn(async (method: string) => {
    switch (method) {
      case "archery/resources":
        return { resources: [{ name: "db" }] };
      case "archery/dictTables":
        return { tables: [{ name: "t", comment: "" }], commentAvailable: true };
      case "archery/sqlSubmitOptions":
        return { groups: [{ id: 1, name: "g" }], backupEnabled: true };
      case "archery/sqlWorkflowTargets":
        return { instances: [{ id: 2, name: "i" }] };
      case "archery/sqlWorkflowAuditors":
        return { auditors: "a", auditorsDisplay: "审批人" };
      case "archery/tableMeta":
        return { meta: { columns: [] } };
      case "archery/sqlWorkflowCheck":
        return { safe: true, messages: [] };
      default:
        throw new Error(`unexpected method: ${method}`);
    }
  });
  vi.stubGlobal("window", { dbxPlugin: { ready: Promise.resolve(), invoke } });
  return invoke;
}

/** 返回宿主桥收到的调用次数，按方法名过滤。 */
function callCount(invoke: HostInvoke, method: string): number {
  return invoke.mock.calls.filter(([name]) => name === method).length;
}

beforeEach(() => {
  clearRequestCache();
  setConnectionId("");
  vi.unstubAllGlobals();
});

describe("archeryApi 只读接口缓存", () => {
  it("SQL上线：同连接重复打开只拉一次组/审批人/实例/库", async () => {
    const invoke = stubHost();
    setConnectionId("c1");
    const params = {
      instanceName: "i",
      instanceId: 2,
      resourceType: "database" as const,
    };

    await archeryApi.sqlSubmitOptions();
    await archeryApi.sqlSubmitOptions();
    await archeryApi.sqlWorkflowAuditors({ groupName: "g" });
    await archeryApi.sqlWorkflowAuditors({ groupName: "g" });
    await archeryApi.sqlWorkflowTargets({ groupName: "g" });
    await archeryApi.sqlWorkflowTargets({ groupName: "g" });
    await archeryApi.resources(params);
    await archeryApi.resources({ ...params });

    expect(callCount(invoke, "archery/sqlSubmitOptions")).toBe(1);
    expect(callCount(invoke, "archery/sqlWorkflowAuditors")).toBe(1);
    expect(callCount(invoke, "archery/sqlWorkflowTargets")).toBe(1);
    expect(callCount(invoke, "archery/resources")).toBe(1);
  });

  it("数据字典：表清单命中缓存，force 刷新时穿透并更新缓存", async () => {
    const invoke = stubHost();
    setConnectionId("c1");
    const params = { instanceName: "i", dbName: "db", dbType: "mysql" };

    expect((await archeryApi.dictTables(params)).tables).toHaveLength(1);
    await archeryApi.dictTables(params);
    expect(callCount(invoke, "archery/dictTables")).toBe(1);

    await archeryApi.dictTables(params, { force: true });
    await archeryApi.dictTables(params);
    expect(callCount(invoke, "archery/dictTables")).toBe(2);
  });

  it("表元数据命中缓存；刷新资源时 force 只穿透对应参数", async () => {
    const invoke = stubHost();
    setConnectionId("c1");
    const metaParams = { instanceName: "i", dbName: "db", tbName: "t" };
    const resourceParams = {
      instanceName: "i",
      resourceType: "database" as const,
    };

    await archeryApi.tableMeta(metaParams);
    await archeryApi.tableMeta(metaParams);
    await archeryApi.resources(resourceParams);
    await archeryApi.resources(resourceParams, { force: true });
    await archeryApi.resources(resourceParams);

    expect(callCount(invoke, "archery/tableMeta")).toBe(1);
    expect(callCount(invoke, "archery/resources")).toBe(2);
  });

  it("切换连接后清空缓存，避免不同环境串数据", async () => {
    const invoke = stubHost();
    setConnectionId("c1");
    await archeryApi.sqlSubmitOptions();
    setConnectionId("c2");
    await archeryApi.sqlSubmitOptions();
    expect(callCount(invoke, "archery/sqlSubmitOptions")).toBe(2);
  });

  it("SQL 检测有实时语义，不做缓存", async () => {
    const invoke = stubHost();
    setConnectionId("c1");
    const params = { instanceId: 2, dbName: "db", sql: "select 1" };
    await archeryApi.sqlWorkflowCheck(params);
    await archeryApi.sqlWorkflowCheck(params);
    expect(callCount(invoke, "archery/sqlWorkflowCheck")).toBe(2);
  });
});
