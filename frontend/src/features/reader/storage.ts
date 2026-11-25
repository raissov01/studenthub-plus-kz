/* The reader's device storage: IndexedDB («siva-reader», one key-value store), falling back to memory when the
   browser refuses it (a private window). Keys: m:<file> the book's marks (with tombstones), p:<file> the position,
   q:<file> the offline queue (queue.ts), recent: «Менің кітаптарым» on this device. */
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

function idbKV(db: IDBDatabase): KV {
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
    keys: async p => (await run<IDBValidKey[]>('readonly', s => s.getAllKeys(IDBKeyRange.bound(p, p + '￿')))).map(String),
  };
}

let kv: Promise<KV> | null = null;
/** the device store (one per page) */
export function deviceKV(): Promise<KV> {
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
