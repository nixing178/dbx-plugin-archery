import { describe, expect, it } from "vitest";
import {
  applyGroupChange,
  pruneGroupTarget,
  queryInstanceSource,
  requireGroupTarget,
  type GroupTargetState,
} from "./query-target";

function tab(patch: Partial<GroupTargetState> = {}): GroupTargetState {
  return { groupName: "", instanceName: "", dbName: "", ...patch };
}

describe("applyGroupChange", () => {
  it("returns the same tab when the group does not change", () => {
    const current = tab({ groupName: "Demo-Group-C", instanceName: "prod-mysql", dbName: "shop" });
    expect(applyGroupChange(current, "Demo-Group-C")).toBe(current);
  });

  it("trims the selected group and clears instance and database on change", () => {
    const current = tab({ groupName: "Demo-Group-A", instanceName: "prod-mysql", dbName: "shop" });
    expect(applyGroupChange(current, "  Demo-Group-C  ")).toEqual({
      groupName: "Demo-Group-C",
      instanceName: "",
      dbName: "",
    });
  });

  it("clears instance and database when the group is cleared", () => {
    const current = tab({ groupName: "Demo-Group-A", instanceName: "prod-mysql", dbName: "shop" });
    expect(applyGroupChange(current, "  ")).toEqual({
      groupName: "",
      instanceName: "",
      dbName: "",
    });
  });
});

describe("queryInstanceSource", () => {
  const all = [{ name: "a" }, { name: "b" }];
  const grouped = [{ name: "b" }];

  it("uses all instances when no group is selected", () => {
    expect(queryInstanceSource("", all, grouped)).toBe(all);
  });

  it("uses group instances as soon as a group is selected", () => {
    expect(queryInstanceSource("Demo-Group-C", all, grouped)).toBe(grouped);
  });

  it("keeps the empty group result instead of falling back to all instances", () => {
    expect(queryInstanceSource("Demo-Group-C", all, [])).toEqual([]);
  });
});

describe("pruneGroupTarget", () => {
  it("keeps a selected group that still exists", () => {
    const current = tab({ groupName: "Demo-Group-C", instanceName: "prod-mysql", dbName: "shop" });
    const result = pruneGroupTarget(current, ["Demo-Group-A", "Demo-Group-C"]);
    expect(result).toEqual({ tab: current, dropped: false });
  });

  it("clears a saved group that no longer exists and reports it", () => {
    const current = tab({ groupName: "Old-Group", instanceName: "prod-mysql", dbName: "shop" });
    const result = pruneGroupTarget(current, ["Demo-Group-A", "Demo-Group-C"]);
    expect(result).toEqual({
      tab: { groupName: "", instanceName: "", dbName: "" },
      dropped: true,
    });
  });

  it("does not treat an empty group as invalid", () => {
    const current = tab({ instanceName: "prod-mysql", dbName: "shop" });
    const result = pruneGroupTarget(current, []);
    expect(result).toEqual({ tab: current, dropped: false });
  });
});

describe("requireGroupTarget", () => {
  it("keeps the target when a group is selected", () => {
    const current = tab({ groupName: "Demo-Group-C", instanceName: "prod-mysql", dbName: "shop" });
    expect(requireGroupTarget(current)).toBe(current);
  });

  it("clears a stale instance and database when the group is empty", () => {
    const current = tab({ instanceName: "prod-mysql", dbName: "shop" });
    expect(requireGroupTarget(current)).toEqual({
      groupName: "",
      instanceName: "",
      dbName: "",
    });
  });

  it("keeps the same object when the target is already empty", () => {
    const current = tab();
    expect(requireGroupTarget(current)).toBe(current);
  });
});
