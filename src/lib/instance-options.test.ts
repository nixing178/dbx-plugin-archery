import { describe, expect, it } from "vitest";
import type { InstanceItem } from "../types";
import {
  groupByDbType,
  groupedOptionWindow,
  groupInstances,
  groupInstancesByDbType,
  groupNamesByDbType,
} from "./instance-options";

function instance(id: number, name: string, dbType: string): InstanceItem {
  return { id, name, type: "master", dbType };
}

describe("groupInstancesByDbType", () => {
  it("groups by normalized db type, biggest group first, preserving instance order", () => {
    expect(
      groupInstancesByDbType([
        instance(1, "pg-a", " PostgreSQL "),
        instance(2, "my-b", "mysql"),
        instance(3, "my-a", "MySQL"),
        instance(4, "pg-b", "postgresql"),
        instance(5, "my-c", "mysql"),
      ]),
    ).toEqual([
      { label: "mysql", names: ["my-b", "my-a", "my-c"] },
      { label: "postgresql", names: ["pg-a", "pg-b"] },
    ]);
  });

  it("puts instances without a db type into an unknown group", () => {
    expect(
      groupInstancesByDbType([instance(1, "no-type", "  "), instance(2, "ok", "mysql")]),
    ).toEqual([
      { label: "mysql", names: ["ok"] },
      { label: "unknown", names: ["no-type"] },
    ]);
  });

  it("sorts same-sized groups by label", () => {
    expect(
      groupInstancesByDbType([instance(1, "z", "redis"), instance(2, "a", "doris")]),
    ).toEqual([
      { label: "doris", names: ["a"] },
      { label: "redis", names: ["z"] },
    ]);
  });
});

describe("groupInstances", () => {
  it("keeps the full instance objects and their ids while grouping by db type", () => {
    const items = [
      { id: 12, name: "pg-rw", dbType: "pgsql" },
      { id: 3, name: "my-ro", dbType: " MySQL " },
      { id: 7, name: "my-rw", dbType: "mysql" },
      { id: 9, name: "no-type", dbType: "" },
    ];
    expect(groupInstances(items)).toEqual([
      { label: "mysql", items: [items[1], items[2]] },
      { label: "pgsql", items: [items[0]] },
      { label: "unknown", items: [items[3]] },
    ]);
  });
});

describe("groupByDbType", () => {
  it("resolves the type from a lookup when candidates only carry id and name", () => {
    const items = [
      { id: 12, name: "pg" },
      { id: 7, name: "my" },
      { id: 9, name: "lost" },
    ];
    const types = new Map([
      ["pg", " PGSQL "],
      ["my", "mysql"],
    ]);
    expect(groupByDbType(items, (item) => types.get(item.name) ?? "")).toEqual([
      { label: "mysql", items: [items[1]] },
      { label: "pgsql", items: [items[0]] },
      { label: "unknown", items: [items[2]] },
    ]);
  });
});

describe("groupNamesByDbType", () => {
  it("groups name-only candidates through known instance types", () => {
    expect(
      groupNamesByDbType(
        ["pg", "my", "lost", "my2"],
        [
          instance(1, "pg", "pgsql"),
          instance(2, "my", "mysql"),
          instance(3, "my2", "MySQL"),
        ],
      ),
    ).toEqual([
      { label: "mysql", names: ["my", "my2"] },
      { label: "pgsql", names: ["pg"] },
      { label: "unknown", names: ["lost"] },
    ]);
  });
});

describe("groupedOptionWindow", () => {
  const groups = [
    { label: "mysql", names: ["db_b", "db_a"] },
    { label: "doris", names: ["db_c"] },
    { label: "redis", names: ["db_d"] },
  ];

  it("drops groups with no match and keeps the remaining group order", () => {
    expect(groupedOptionWindow(groups, "db_d")).toEqual({
      groups: [{ label: "redis", names: ["db_d"] }],
      hidden: 0,
    });
  });

  it("caps visible options across all groups and reports the rest", () => {
    expect(groupedOptionWindow(groups, "", 3)).toEqual({
      groups: [
        { label: "mysql", names: ["db_a", "db_b"] },
        { label: "doris", names: ["db_c"] },
      ],
      hidden: 1,
    });
  });

  it("returns nothing for an empty source", () => {
    expect(groupedOptionWindow([], "", 200)).toEqual({ groups: [], hidden: 0 });
  });
});
