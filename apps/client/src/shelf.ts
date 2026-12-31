/** A place of the browser that keeps large things after the page closes. Each one has an ID. */
export function shelf<V extends { id: string }>(database: string, store: string) {
  let opened: Promise<IDBDatabase> | undefined;
  const open = () => {
    opened ??= new Promise((resolve, reject) => {
      const r = indexedDB.open(database, 1);
      r.onupgradeneeded = () => r.result.createObjectStore(store, { keyPath: "id" });
      r.onsuccess = () => resolve(r.result);
      r.onerror = () => reject(r.error);
    });
    return opened;
  };
  async function use<T>(mode: IDBTransactionMode, act: (s: IDBObjectStore) => IDBRequest<T>) {
    if (typeof indexedDB === "undefined") return undefined;
    const r = act((await open()).transaction(store, mode).objectStore(store));
    return new Promise<T>((resolve, reject) => {
      r.onsuccess = () => resolve(r.result);
      r.onerror = () => reject(r.error);
    });
  }
  return {
    get: (id: string) => use<V | undefined>("readonly", (s) => s.get(id)),
    all: async () => (await use<V[]>("readonly", (s) => s.getAll())) ?? [],
    put: (value: V) => use("readwrite", (s) => s.put(value)),
    remove: (id: string) => use("readwrite", (s) => s.delete(id)),
    clear: () => use("readwrite", (s) => s.clear()),
  };
}
