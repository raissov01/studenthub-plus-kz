/* The reader's device storage: IndexedDB («siva-reader», one key-value store), falling back to memory when the
   browser refuses it (a private window). Each reader owns its marks, progress, offline queue and recent books. */
import { memoryKV, type KV } from './queue';

const DB = 'siva-reader', STORE = 'kv';

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open(DB, 1);
    req.onupgradeneeded = () => { req.result.createObjectStore(STORE); };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

type DeviceKV = KV & { clear(): Promise<void> };

function idbKV(db: IDBDatabase): DeviceKV {
  const run = <T,>(mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest) => new Promise<T>((resolve, reject) => {
    const tx = db.transaction(STORE, mode);
    const req = fn(tx.objectStore(STORE));
    tx.oncomplete = () => resolve(req.result as T);
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error);
  });
  return {
    get: <T,>(k: string) => run<T | undefined>('readonly', s => s.get(k)),
    set: async (k, v) => { await run('readwrite', s => s.put(v, k)); },
    del: async k => { await run('readwrite', s => s.delete(k)); },
    update: <T,>(key: string, change: (old: T | undefined) => T | undefined) => new Promise<T | undefined>((resolve, reject) => {
      const tx = db.transaction(STORE, 'readwrite');
      const store = tx.objectStore(STORE);
      const read = store.get(key);
      let value: T | undefined;
      read.onsuccess = () => {
        value = change(read.result);
        if (value === undefined) store.delete(key); else store.put(value, key);
      };
      tx.oncomplete = () => resolve(value);
      tx.onabort = tx.onerror = () => reject(tx.error);
    }),
    clear: async () => { await run('readwrite', s => s.clear()); },
    keys: async p => (await run<IDBValidKey[]>('readonly', s => s.getAllKeys(IDBKeyRange.bound(p, p + '￿')))).map(String),
  };
}

let kv: Promise<DeviceKV> | null = null;
/** the device store (one per page) */
export function deviceKV(): Promise<DeviceKV> {
  kv ??= (async () => {
    try {
      if (typeof indexedDB === 'undefined') throw new Error('no idb');
      return idbKV(await open());
    } catch {
      return memoryKV();
    }
  })();
  return kv;
}
