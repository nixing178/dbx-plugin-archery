import type { DictTable } from "./dict";
import type { TodoFilterState } from "./todo";
export type { TodoFilterState } from "./todo";
import type {
  PrivilegeApplyRow,
  SqlCheckSummary,
  SqlSubmitPrefill,
  SqlWorkflowRow,
  WorkflowGridRow,
} from "../types";

/** prefill 路径下，只有缓存的 SQL 与工单 SQL 一致才允许恢复检测结论。 */
export function canRestoreCheckState(
  prefillSql: string | undefined | null,
  checkedSql: string,
  cachedSessionKey?: string,
  currentSessionKey?: string,
): boolean {
  if (cachedSessionKey !== undefined && cachedSessionKey !== currentSessionKey) return false;
  if (prefillSql === undefined || prefillSql === null) return true;
  return checkedSql === prefillSql.trim();
}

/** 同一工单的「查看提交信息」与「上线其他实例」是不同的检测会话。 */
export function submitSessionKey(prefill?: SqlSubmitPrefill | null): string {
  return prefill ? `${prefill.mode}:${prefill.workflowId}` : "draft";
}

/** 单次会话内的页内交互状态，按连接隔离；切换连接或插件重启后不保留。 */
export interface DictPageState {
  instanceName: string;
  dbName: string;
  keyword: string;
  scrollTop: number;
}

export interface SqlDraftState {
  title: string;
  demandUrl: string;
  groupId: number;
  instanceId: number;
  dbName: string;
  sql: string;
  backup: boolean;
  runDateStart: string;
  runDateEnd: string;
  fileName: string;
  importedSql: string;
  /** 提交会话标识：draft 或 <mode>:<workflowId>，防止不同入口串检测结论。 */
  sessionKey: string;
  checkSummary: SqlCheckSummary | null;
  checkRows: WorkflowGridRow[];
  checkedSql: string;
  checkKeyword: string;
  expandedCheck: number[];
  checkScrollTop: number;
  error: string;
  checkError: string;
  confirmPending: boolean;
}

export interface SubmitPageState {
  submitOpen: boolean;
  submitPrefill: SqlSubmitPrefill | null;
}

/** SQL上线详情页打开状态；row 只用于在列表尚未加载时渲染页头，详情数据按 id 重新拉取。 */
export interface AuditDetailState {
  workflowId: number;
  row: SqlWorkflowRow;
}

/** 各页面/子组件的“当前打开的是哪个”状态；筛选、搜索、滚动不在其中。 */
export interface OpenState {
  auditLog: { workflowId: number; row: SqlWorkflowRow };
  dictMeta: { tableName: string; row: DictTable };
  todoDetail: {
    kind: "sql" | "privilege";
    row: SqlWorkflowRow | PrivilegeApplyRow;
  };
  privileges: {
    tab: "mine" | "applies";
    detailRow: PrivilegeApplyRow | null;
    applyOpen: boolean;
    auditRow: PrivilegeApplyRow | null;
    logRow: PrivilegeApplyRow | null;
  };
  privilegeDetail: { rowId: number; auditOpen: boolean; logOpen: boolean };
  workflowDetail: {
    workflowId: number;
    tab: "detail" | "log";
    auditOpen: boolean;
    actionKind: "" | "execute" | "schedule" | "cancel" | "alterRunDate";
    rollbackOpen: boolean;
  };
  rollback: { workflowId: number; submitOpen: boolean };
}

interface PageState {
  dict?: DictPageState;
  sqlDraft?: SqlDraftState;
  submitPage?: SubmitPageState;
  auditDetail?: AuditDetailState;
  todoFilter?: TodoFilterState;
  open?: Partial<OpenState>;
}

const store = new Map<string, PageState>();

function read(connectionId: string): PageState {
  return store.get(connectionId) ?? {};
}

/** 读出副本，调用方修改不会污染缓存。 */
export function readDictState(connectionId: string): DictPageState | null {
  const state = read(connectionId).dict;
  return state ? { ...state } : null;
}

/** 待办筛选与页码按连接缓存：切页往返回显，重复点铃铛时清空。 */
export function readTodoFilterState(connectionId: string): TodoFilterState | null {
  const state = read(connectionId).todoFilter;
  return state ? { ...state } : null;
}

export function writeTodoFilterState(connectionId: string, state: TodoFilterState): void {
  store.set(connectionId, { ...read(connectionId), todoFilter: { ...state } });
}

export function clearTodoFilterState(connectionId: string): void {
  const current = read(connectionId);
  if (!current.todoFilter) return;
  const next = { ...current };
  delete next.todoFilter;
  store.set(connectionId, next);
}

function copyDraft(state: SqlDraftState): SqlDraftState {
  return {
    ...state,
    checkRows: state.checkRows.map((row) => ({ ...row })),
    expandedCheck: [...state.expandedCheck],
    checkSummary: state.checkSummary
      ? { ...state.checkSummary, rows: [...state.checkSummary.rows] }
      : null,
  };
}

/** 草稿与检测/交互状态作为一个整体读取，检测结果随草稿一直保留。 */
export function readSqlUiState(connectionId: string): SqlDraftState | null {
  const state = read(connectionId).sqlDraft;
  return state ? copyDraft(state) : null;
}

export function writeDictState(connectionId: string, state: DictPageState): void {
  const next = { ...read(connectionId), dict: { ...state } };
  store.set(connectionId, next);
}

export function writeSqlDraft(connectionId: string, state: SqlDraftState): void {
  const next = { ...read(connectionId), sqlDraft: copyDraft(state) };
  store.set(connectionId, next);
}

/** 提交成功后丢弃草稿；字典页状态保留。 */
export function clearSqlDraft(connectionId: string): void {
  const current = read(connectionId);
  if (!current.sqlDraft) return;
  const next = { ...current };
  delete next.sqlDraft;
  store.set(connectionId, next);
}

export function readSubmitPageState(connectionId: string): SubmitPageState | null {
  const state = read(connectionId).submitPage;
  if (!state) return null;
  return {
    submitOpen: state.submitOpen,
    submitPrefill: state.submitPrefill ? { ...state.submitPrefill } : null,
  };
}

export function writeSubmitPageState(connectionId: string, state: SubmitPageState): void {
  const next = {
    ...read(connectionId),
    submitPage: {
      submitOpen: state.submitOpen,
      submitPrefill: state.submitPrefill ? { ...state.submitPrefill } : null,
    },
  };
  store.set(connectionId, next);
}

export function clearSubmitPageState(connectionId: string): void {
  const current = read(connectionId);
  if (!current.submitPage) return;
  const next = { ...current };
  delete next.submitPage;
  store.set(connectionId, next);
}

export function readAuditDetailState(connectionId: string): AuditDetailState | null {
  const state = read(connectionId).auditDetail;
  return state ? { workflowId: state.workflowId, row: { ...state.row } } : null;
}

export function writeAuditDetailState(connectionId: string, state: AuditDetailState): void {
  const next = {
    ...read(connectionId),
    auditDetail: { workflowId: state.row.id, row: { ...state.row } },
  };
  store.set(connectionId, next);
}

export function clearAuditDetailState(connectionId: string): void {
  const current = read(connectionId);
  if (!current.auditDetail) return;
  const next = { ...current };
  delete next.auditDetail;
  store.set(connectionId, next);
}

function cloneOpen<T>(value: T): T {
  if (!value || typeof value !== "object") return value;
  return { ...(value as object) } as T;
}

/**
 * 弹窗打开状态的 watch 必须同步落盘：审核成功路径在置位后会同步 emit，
 * 令父组件立即卸载详情组件；pre/post flush 的 watcher 会被 effectScope.stop()
 * 丢弃，导致下次打开同一单据时弹窗残留。
 */
export const openStateWatchOptions = { flush: "sync" } as const;

export function readOpenState<K extends keyof OpenState>(
  connectionId: string,
  key: K,
): OpenState[K] | null {
  const value = read(connectionId).open?.[key];
  return value === undefined ? null : cloneOpen(value);
}

export function writeOpenState<K extends keyof OpenState>(
  connectionId: string,
  key: K,
  value: OpenState[K],
): void {
  const current = read(connectionId);
  store.set(connectionId, {
    ...current,
    open: { ...(current.open ?? {}), [key]: cloneOpen(value) },
  });
}

export function clearOpenState(connectionId: string, key: keyof OpenState): void {
  const current = read(connectionId);
  if (!current.open || current.open[key] === undefined) return;
  const open = { ...current.open };
  delete open[key];
  store.set(connectionId, { ...current, open });
}

/** 重复点击当前菜单时按页面清空缓存，其余页面状态不受影响。 */
export function resetPageState(connectionId: string, pageKey: string): void {
  const next = { ...read(connectionId) };
  const clearOpenKeys = (keys: (keyof OpenState)[]): void => {
    if (!next.open) return;
    const open = { ...next.open };
    for (const key of keys) delete open[key];
    next.open = Object.keys(open).length > 0 ? open : undefined;
  };

  switch (pageKey) {
    case "audit:online":
      delete next.sqlDraft;
      delete next.submitPage;
      delete next.auditDetail;
      clearOpenKeys(["auditLog", "workflowDetail", "rollback"]);
      break;
    case "dict":
      delete next.dict;
      clearOpenKeys(["dictMeta"]);
      break;
    case "grant":
      clearOpenKeys(["privileges", "privilegeDetail"]);
      break;
    case "todo":
      delete next.todoFilter;
      clearOpenKeys(["todoDetail", "privilegeDetail"]);
      break;
    default:
      return;
  }
  store.set(connectionId, next);
}

/** 不传 connectionId 时清空全部连接的状态。 */
export function clearPageState(connectionId?: string): void {
  if (connectionId === undefined) {
    store.clear();
    return;
  }
  store.delete(connectionId);
}
