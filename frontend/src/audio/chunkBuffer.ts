export interface PendingChunkMeta {
  sessionId: string;
  actorId: string;
  seqNo: number;
  sampleRate: number;
  channels: number;
  exactSampleOffset: number;
  mediaPositionAtChunkMs: number;
  serverUtcEstimatedMs: number;
  deviceLatencyMs: number;
  ctxTimeSec: number;
  sampleCount: number;
}

export interface StoredChunk {
  key: string;
  meta: PendingChunkMeta;
  pcm: ArrayBuffer;
}

export interface StoredChunkMeta {
  key: string;
  meta: PendingChunkMeta;
}

export interface ChunkStorageDriver {
  save(chunk: StoredChunk): Promise<void>;
  remove(key: string): Promise<void>;
  count(): Promise<number>;
  listMeta(): Promise<StoredChunkMeta[]>;
  readPCM(key: string): Promise<ArrayBuffer | null>;
  list(): Promise<StoredChunk[]>;
}

const IDB_NAME = 'dubdesk-chunk-buffer';
const IDB_STORE = 'chunks';
const IDB_META_STORE = 'chunk_meta';
const IDB_VERSION = 2;

function chunkKey(meta: PendingChunkMeta): string {
  return `${meta.sessionId}__${meta.actorId}__${String(meta.seqNo).padStart(8, '0')}`;
}

/**
 * OPFS persistent store (with IndexedDB fallback for browsers or test environments without OPFS).
 */
export class PersistentChunkStorage implements ChunkStorageDriver {
  private opfsDirPromise: Promise<FileSystemDirectoryHandle> | null = null;
  private idbPromise: Promise<IDBDatabase> | null = null;

  private async hasOPFS(): Promise<boolean> {
    return typeof navigator !== 'undefined' && Boolean(navigator.storage && 'getDirectory' in navigator.storage);
  }

  private getOpfsDir(): Promise<FileSystemDirectoryHandle> {
    if (!this.opfsDirPromise) {
      this.opfsDirPromise = navigator.storage
        .getDirectory()
        .then((root) => root.getDirectoryHandle('dubdesk-chunks', { create: true }))
        .catch((err) => {
          this.opfsDirPromise = null;
          throw err;
        });
    }
    return this.opfsDirPromise;
  }

  private getIDB(): Promise<IDBDatabase> {
    if (!this.idbPromise) {
      this.idbPromise = new Promise<IDBDatabase>((resolve, reject) => {
        const req = indexedDB.open(IDB_NAME, IDB_VERSION);
        req.onupgradeneeded = (ev) => {
          const db = req.result;
          if (!db.objectStoreNames.contains(IDB_STORE)) {
            db.createObjectStore(IDB_STORE, { keyPath: 'key' });
          }
          if (!db.objectStoreNames.contains(IDB_META_STORE)) {
            db.createObjectStore(IDB_META_STORE, { keyPath: 'key' });
          }
          if (ev.oldVersion > 0 && ev.oldVersion < 2 && req.transaction) {
            const chunksStore = req.transaction.objectStore(IDB_STORE);
            const metaStore = req.transaction.objectStore(IDB_META_STORE);
            const migrateReq = chunksStore.getAll();
            migrateReq.onsuccess = () => {
              const rows = (migrateReq.result as StoredChunk[]) || [];
              for (const row of rows) {
                metaStore.put({ key: row.key, meta: row.meta });
              }
            };
          }
        };
        req.onsuccess = () => {
          const db = req.result;
          db.onclose = () => {
            this.idbPromise = null;
          };
          db.onversionchange = () => {
            db.close();
            this.idbPromise = null;
          };
          resolve(db);
        };
        req.onerror = () => {
          this.idbPromise = null;
          reject(req.error);
        };
      });
    }
    return this.idbPromise;
  }

  async save(chunk: StoredChunk): Promise<void> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      const metaHandle = await dir.getFileHandle(`${chunk.key}.json`, { create: true });
      const metaWritable = await metaHandle.createWritable();
      await metaWritable.write(JSON.stringify(chunk.meta));
      await metaWritable.close();

      const pcmHandle = await dir.getFileHandle(`${chunk.key}.pcm`, { create: true });
      const pcmWritable = await pcmHandle.createWritable();
      await pcmWritable.write(chunk.pcm);
      await pcmWritable.close();
      return;
    }

    const db = await this.getIDB();
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction([IDB_STORE, IDB_META_STORE], 'readwrite');
      tx.objectStore(IDB_STORE).put(chunk);
      tx.objectStore(IDB_META_STORE).put({ key: chunk.key, meta: chunk.meta });
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
  }

  async remove(key: string): Promise<void> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      await dir.removeEntry(`${key}.json`).catch(() => {});
      await dir.removeEntry(`${key}.pcm`).catch(() => {});
      return;
    }

    const db = await this.getIDB();
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction([IDB_STORE, IDB_META_STORE], 'readwrite');
      tx.objectStore(IDB_STORE).delete(key);
      tx.objectStore(IDB_META_STORE).delete(key);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
  }

  async count(): Promise<number> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      let total = 0;
      // @ts-expect-error FileSystemDirectoryHandle async iterator in modern browsers
      for await (const [name, handle] of dir.entries()) {
        if (name.endsWith('.json') && handle.kind === 'file') {
          total += 1;
        }
      }
      return total;
    }

    const db = await this.getIDB();
    return await new Promise<number>((resolve, reject) => {
      const tx = db.transaction(IDB_META_STORE, 'readonly');
      const req = tx.objectStore(IDB_META_STORE).count();
      req.onsuccess = () => resolve(req.result || 0);
      req.onerror = () => reject(req.error);
    });
  }

  async listMeta(): Promise<StoredChunkMeta[]> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      const items: StoredChunkMeta[] = [];
      // @ts-expect-error FileSystemDirectoryHandle async iterator in modern browsers
      for await (const [name, handle] of dir.entries()) {
        if (!name.endsWith('.json') || handle.kind !== 'file') continue;
        const key = name.slice(0, -5);
        try {
          const metaFile = await (handle as FileSystemFileHandle).getFile();
          const meta = JSON.parse(await metaFile.text()) as PendingChunkMeta;
          items.push({ key, meta });
        } catch {
          // Skip corrupt metadata
        }
      }
      return items.sort((a, b) => a.meta.seqNo - b.meta.seqNo);
    }

    const db = await this.getIDB();
    const rows = await new Promise<StoredChunkMeta[]>((resolve, reject) => {
      const tx = db.transaction(IDB_META_STORE, 'readonly');
      const req = tx.objectStore(IDB_META_STORE).getAll();
      req.onsuccess = () => resolve((req.result as StoredChunkMeta[]) || []);
      req.onerror = () => reject(req.error);
    });
    return rows.sort((a, b) => a.meta.seqNo - b.meta.seqNo);
  }

  async readPCM(key: string): Promise<ArrayBuffer | null> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      try {
        const pcmHandle = await dir.getFileHandle(`${key}.pcm`);
        const pcmFile = await pcmHandle.getFile();
        return await pcmFile.arrayBuffer();
      } catch {
        return null;
      }
    }

    const db = await this.getIDB();
    const row = await new Promise<StoredChunk | undefined>((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, 'readonly');
      const req = tx.objectStore(IDB_STORE).get(key);
      req.onsuccess = () => resolve(req.result as StoredChunk | undefined);
      req.onerror = () => reject(req.error);
    });
    return row?.pcm ?? null;
  }

  async list(): Promise<StoredChunk[]> {
    const metas = await this.listMeta();
    const items: StoredChunk[] = [];
    for (const item of metas) {
      const pcm = await this.readPCM(item.key);
      if (pcm) {
        items.push({ key: item.key, meta: item.meta, pcm });
      }
    }
    return items;
  }
}

export type ChunkUploadFn = (meta: PendingChunkMeta, pcm: ArrayBuffer) => Promise<void>;

/**
 * Guarantees every 2-second audio chunk is saved locally before upload,
 * uploaded idempotently with exponential retry, and deleted only after HTTP 200.
 */
export class ChunkUploadQueue {
  private storage: ChunkStorageDriver;
  private uploadFn: ChunkUploadFn;
  private onBacklogChange?: (count: number) => void;
  private flushing = false;
  private flushRequested = false;
  private pendingCount: number | null = null;
  private retryTimer: ReturnType<typeof setTimeout> | null = null;
  private backoffMs = 500;

  constructor(storage: ChunkStorageDriver, uploadFn: ChunkUploadFn, onBacklogChange?: (count: number) => void) {
    this.storage = storage;
    this.uploadFn = uploadFn;
    this.onBacklogChange = onBacklogChange;
  }

  async enqueue(meta: PendingChunkMeta, pcm: ArrayBuffer): Promise<void> {
    const key = chunkKey(meta);
    await this.storage.save({ key, meta, pcm });
    if (this.pendingCount === null) {
      this.pendingCount = await this.storage.count();
    } else {
      this.pendingCount += 1;
    }
    this.onBacklogChange?.(this.pendingCount);
    void this.flush();
  }

  async flush(): Promise<void> {
    if (this.flushing) {
      this.flushRequested = true;
      return;
    }
    this.flushing = true;
    try {
      do {
        this.flushRequested = false;
        const pending = await this.storage.listMeta();
        this.pendingCount = pending.length;
        this.onBacklogChange?.(this.pendingCount);
        let failed = false;
        for (const item of pending) {
          try {
            const pcm = await this.storage.readPCM(item.key);
            if (!pcm) {
              await this.storage.remove(item.key);
              this.pendingCount = Math.max(0, (this.pendingCount ?? 1) - 1);
              this.onBacklogChange?.(this.pendingCount);
              continue;
            }
            await this.uploadFn(item.meta, pcm);
            await this.storage.remove(item.key);
            this.backoffMs = 500;
            this.pendingCount = Math.max(0, (this.pendingCount ?? 1) - 1);
            this.onBacklogChange?.(this.pendingCount);
          } catch {
            this.scheduleRetry();
            failed = true;
            break;
          }
        }
        if (failed) break;
      } while (this.flushRequested);
    } finally {
      this.flushing = false;
    }
  }

  private scheduleRetry(): void {
    if (this.retryTimer) return;
    const delay = this.backoffMs;
    this.backoffMs = Math.min(15000, this.backoffMs * 2);
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null;
      void this.flush();
    }, delay);
  }

  destroy(): void {
    if (this.retryTimer) {
      clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
  }
}
