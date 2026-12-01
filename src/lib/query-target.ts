/** 查询目标中与资源组联动的字段。 */
export interface GroupTargetState {
  groupName: string;
  instanceName: string;
  dbName: string;
}

export interface PrunedGroupTarget<T extends GroupTargetState> {
  tab: T;
  dropped: boolean;
}

/**
 * 切换资源组：组不变时保持原对象，组变化时清空实例与库。
 * 清空组也算一次切换，避免继续使用旧组下的实例。
 */
export function applyGroupChange<T extends GroupTargetState>(tab: T, groupName: string): T {
  const next = groupName.trim();
  if (next === tab.groupName) return tab;
  return { ...tab, groupName: next, instanceName: "", dbName: "" };
}

/** 未选组时候选源退回全量实例（内部兜底）；选组后只使用该组的可读实例，即使结果为空。 */
export function queryInstanceSource<T>(
  groupName: string,
  allInstances: T[],
  groupInstances: T[],
): T[] {
  return groupName.trim() ? groupInstances : allInstances;
}

/** 组列表加载后裁剪失效的已保存组；空组视为有效，不触发清空。 */
export function pruneGroupTarget<T extends GroupTargetState>(
  tab: T,
  availableGroupNames: string[],
): PrunedGroupTarget<T> {
  if (!tab.groupName) return { tab, dropped: false };
  const exists = availableGroupNames.some((name) => name.trim() === tab.groupName);
  if (exists) return { tab, dropped: false };
  return {
    tab: { ...tab, groupName: "", instanceName: "", dbName: "" },
    dropped: true,
  };
}

/** 恢复状态时执行先选组约束：组为空却残留实例 / 库的目标要清空。 */
export function requireGroupTarget<T extends GroupTargetState>(tab: T): T {
  if (tab.groupName.trim() || (!tab.instanceName && !tab.dbName)) return tab;
  return { ...tab, instanceName: "", dbName: "" };
}
