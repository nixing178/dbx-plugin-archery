/** 只读元数据缓存有效期：与公告缓存一致，切页/切下拉复用，超时后重新拉取。 */
export const REQUEST_CACHE_TTL_MS = 60_000;

interface CacheEntry<T> {
  value: T;
  loadedAt: number;
}

/**
 * 按 key 缓存幂等请求，并合并同一 key 的并发调用。
 * 时钟回拨按过期处理，避免一次时间跳变让缓存永久失效不了。
 */
export class RequestCache {
  private readonly entries = new Map<string, CacheEntry<unknown>>();
  private readonly pending = new Map<string, Promise<unknown>>();

  constructor(
    private readonly ttlMs: number = REQUEST_CACHE_TTL_MS,
    private readonly now: () => number = Date.now,
  ) {}

  async get<T>(key: string, loader: () => Promise<T>, force = false): Promise<T> {
    if (!force) {
      const cached = this.entries.get(key) as CacheEntry<T> | undefined;
      if (cached && this.isFresh(cached.loadedAt)) return cached.value;
      const inFlight = this.pending.get(key) as Promise<T> | undefined;
      if (inFlight) return inFlight;
    }

    const request = loader().then((value) => {
      this.entries.set(key, { value, loadedAt: this.now() });
      return value;
    });
    this.pending.set(key, request);
    try {
      return await request;
    } finally {
      if (this.pending.get(key) === request) this.pending.delete(key);
    }
  }

  clear(): void {
    this.entries.clear();
    this.pending.clear();
  }

  private isFresh(loadedAt: number): boolean {
    const now = this.now();
    return loadedAt > 0 && now >= loadedAt && now - loadedAt < this.ttlMs;
  }
}
