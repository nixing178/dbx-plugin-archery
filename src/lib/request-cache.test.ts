import { describe, expect, it, vi } from "vitest";
import { REQUEST_CACHE_TTL_MS, RequestCache } from "./request-cache";

describe("RequestCache", () => {
  it("TTL 内复用同一 key 的结果，不重复加载", async () => {
    let now = 1_000;
    const cache = new RequestCache(REQUEST_CACHE_TTL_MS, () => now);
    const load = vi.fn(async () => "value");

    expect(await cache.get("k", load)).toBe("value");
    now += REQUEST_CACHE_TTL_MS - 1;
    expect(await cache.get("k", load)).toBe("value");
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("到达 TTL 后重新加载", async () => {
    let now = 1_000;
    const cache = new RequestCache(REQUEST_CACHE_TTL_MS, () => now);
    const load = vi.fn(async () => `value-${load.mock.calls.length}`);

    expect(await cache.get("k", load)).toBe("value-1");
    now += REQUEST_CACHE_TTL_MS;
    expect(await cache.get("k", load)).toBe("value-2");
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("系统时钟回拨按过期处理，避免缓存永久不刷新", async () => {
    let now = 10_000;
    const cache = new RequestCache(REQUEST_CACHE_TTL_MS, () => now);
    const load = vi.fn(async () => `value-${load.mock.calls.length}`);

    await cache.get("k", load);
    now = 5_000;
    expect(await cache.get("k", load)).toBe("value-2");
  });

  it("force 穿透缓存并写入新结果", async () => {
    let now = 1_000;
    const cache = new RequestCache(REQUEST_CACHE_TTL_MS, () => now);
    const load = vi.fn(async () => `value-${load.mock.calls.length}`);

    expect(await cache.get("k", load)).toBe("value-1");
    expect(await cache.get("k", load, true)).toBe("value-2");
    expect(await cache.get("k", load)).toBe("value-2");
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("并发同 key 合并为一次加载", async () => {
    const cache = new RequestCache();
    let resolveLoad: (value: string) => void = () => {};
    const load = vi.fn(
      () =>
        new Promise<string>((resolve) => {
          resolveLoad = resolve;
        }),
    );

    const first = cache.get("k", load);
    const second = cache.get("k", load);
    resolveLoad("value");
    expect(await Promise.all([first, second])).toEqual(["value", "value"]);
    expect(load).toHaveBeenCalledTimes(1);
  });

  it("加载失败不写缓存，下次可重试", async () => {
    const cache = new RequestCache();
    const load = vi
      .fn<() => Promise<string>>()
      .mockRejectedValueOnce(new Error("boom"))
      .mockResolvedValueOnce("value");

    await expect(cache.get("k", load)).rejects.toThrow("boom");
    expect(await cache.get("k", load)).toBe("value");
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("clear 清空缓存，默认 TTL 为 60 秒", async () => {
    let now = 1_000;
    const cache = new RequestCache(REQUEST_CACHE_TTL_MS, () => now);
    const load = vi.fn(async () => `value-${load.mock.calls.length}`);

    await cache.get("k", load);
    cache.clear();
    expect(await cache.get("k", load)).toBe("value-2");
    expect(REQUEST_CACHE_TTL_MS).toBe(60_000);
  });
});
