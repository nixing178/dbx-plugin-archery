import type { InstanceItem } from "../types";
import { filterTables } from "./table-picker";

/** 实例下拉的一个分组：数据库类型 + 该类型下的实例名。 */
export interface PickerOptionGroup {
  label: string;
  names: string[];
}

/** 保留原始实例对象的分组，供按 id 取值的原生 select（SQL 上线）使用。 */
export interface InstanceGroup<T> {
  label: string;
  items: T[];
}

const UNKNOWN_TYPE = "unknown";

function normalizeType(value: string): string {
  const text = value.trim().toLowerCase();
  return text === "" ? UNKNOWN_TYPE : text;
}

function compareLabel(left: string, right: string): number {
  if (left === right) return 0;
  return left < right ? -1 : 1;
}

/**
 * 按 dbType 分组：类型按实例数降序、同数按名称升序，组内保持接口返回顺序。
 * 候选不带 dbType 字段时（筛选类下拉只有 id/name），由 dbTypeOf 回调解析类型。
 */
export function groupByDbType<T extends { name: string }>(
  items: T[],
  dbTypeOf: (item: T) => string,
): Array<InstanceGroup<T>> {
  const itemsByType = new Map<string, T[]>();
  for (const item of items) {
    const key = normalizeType(dbTypeOf(item));
    const bucket = itemsByType.get(key);
    if (bucket) bucket.push(item);
    else itemsByType.set(key, [item]);
  }
  return [...itemsByType.entries()]
    .map(([label, items]) => ({ label, items }))
    .sort(
      (left, right) =>
        right.items.length - left.items.length || compareLabel(left.label, right.label),
    );
}

/** 候选自带 dbType 的常规用法：实例清单、按资源组拉取的可上线实例等。 */
export function groupInstances<T extends { name: string; dbType: string }>(
  instances: T[],
): Array<InstanceGroup<T>> {
  return groupByDbType(instances, (item) => item.dbType);
}

/** 只有名字的筛选项：用已知实例的类型表反查，未收录的归 unknown。 */
export function groupNamesByDbType(
  names: string[],
  known: Array<{ name: string; dbType: string }>,
): PickerOptionGroup[] {
  const types = new Map(known.map((item) => [item.name, item.dbType]));
  return groupByDbType(
    names.map((name) => ({ name })),
    (item) => types.get(item.name) ?? "",
  ).map((group) => ({ label: group.label, names: group.items.map((item) => item.name) }));
}

/** 在线查询下拉只需要实例名，分组规则与按 id 取值的下拉完全一致。 */
export function groupInstancesByDbType(instances: InstanceItem[]): PickerOptionGroup[] {
  return groupInstances(instances).map((group) => ({
    label: group.label,
    names: group.items.map((item) => item.name),
  }));
}

/**
 * 分组候选的关键字过滤与窗口化：空组不渲染，上限按所有组的总条数计算。
 * 过滤规则复用扁平下拉的 filterTables，两种下拉的输入手感保持一致。
 */
export function groupedOptionWindow(
  groups: PickerOptionGroup[],
  keyword: string,
  limit = 200,
): { groups: PickerOptionGroup[]; hidden: number } {
  const matched = groups
    .map((group) => ({
      label: group.label,
      names: filterTables(group.names, keyword, Number.MAX_SAFE_INTEGER),
    }))
    .filter((group) => group.names.length > 0);

  let remaining = Math.max(0, limit);
  const visible: PickerOptionGroup[] = [];
  let hidden = 0;
  for (const group of matched) {
    const names = group.names.slice(0, remaining);
    if (names.length > 0) visible.push({ label: group.label, names });
    remaining -= names.length;
    hidden += group.names.length - names.length;
  }
  return { groups: visible, hidden };
}
