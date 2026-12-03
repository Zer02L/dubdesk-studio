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

export interface ChunkStorageDriver {
  save(chunk: StoredChunk): Promise<void>;
  remove(key: string): Promise<void>;
  list(): Promise<StoredChunk[]>;
}

const IDB_NAME = 'dubdesk-chunk-buffer';
const IDB_STORE = 'chunks';

function chunkKey(meta: PendingChunkMeta): string {
  return `${meta.sessionId}__${meta.actorId}__${String(meta.seqNo).padStart(8, '0')}`;
}

/**
 * OPFS persistent store (with IndexedDB fallback for browsers or test environments without OPFS).
 */
export class PersistentChunkStorage implements ChunkStorageDriver {
  private async hasOPFS(): Promise<boolean> {
    return typeof navigator !== 'undefined' && Boolean(navigator.storage && 'getDirectory' in navigator.storage);
  }

  private async getOpfsDir(): Promise<FileSystemDirectoryHandle> {
    const root = await navigator.storage.getDirectory();
    return root.getDirectoryHandle('dubdesk-chunks', { create: true });
  }

  private openIDB(): Promise<IDBDatabase> {
    return new Promise((resolve, reject) => {
      const req = indexedDB.open(IDB_NAME, 1);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains(IDB_STORE)) {
          db.createObjectStore(IDB_STORE, { keyPath: 'key' });
        }
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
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

    const db = await this.openIDB();
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, 'readwrite');
      tx.objectStore(IDB_STORE).put(chunk);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
    db.close();
  }

  async remove(key: string): Promise<void> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      await dir.removeEntry(`${key}.json`).catch(() => {});
      await dir.removeEntry(`${key}.pcm`).catch(() => {});
      return;
    }

    const db = await this.openIDB();
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, 'readwrite');
      tx.objectStore(IDB_STORE).delete(key);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error);
    });
    db.close();
  }

  async list(): Promise<StoredChunk[]> {
    if (await this.hasOPFS()) {
      const dir = await this.getOpfsDir();
      const items: StoredChunk[] = [];
      // @ts-expect-error FileSystemDirectoryHandle async iterator in modern browsers
      for await (const [name, handle] of dir.entries()) {
        if (!name.endsWith('.json') || handle.kind !== 'file') continue;
        const key = name.slice(0, -5);
        try {
          const metaFile = await (handle as FileSystemFileHandle).getFile();
          const meta = JSON.parse(await metaFile.text()) as PendingChunkMeta;
          const pcmHandle = await dir.getFileHandle(`${key}.pcm`);
          const pcmFile = await pcmHandle.getFile();
          const pcm = await pcmFile.arrayBuffer();
          items.push({ key, meta, pcm });
        } catch {
          // Skip partial pair
        }
      }
      return items.sort((a, b) => a.meta.seqNo - b.meta.seqNo);
    }

    const db = await this.openIDB();
    const rows = await new Promise<StoredChunk[]>((resolve, reject) => {
      const tx = db.transaction(IDB_STORE, 'readonly');
      const req = tx.objectStore(IDB_STORE).getAll();
      req.onsuccess = () => resolve((req.result as StoredChunk[]) || []);
      req.onerror = () => reject(req.error);
    });
    db.close();
    return rows.sort((a, b) => a.meta.seqNo - b.meta.seqNo);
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
    await this.notifyCount();
    void this.flush();
  }

  async flush(): Promise<void> {
    if (this.flushing) return;
    this.flushing = true;
    try {
      const pending = await this.storage.list();
      this.onBacklogChange?.(pending.length);
      for (const item of pending) {
        try {
          await this.uploadFn(item.meta, item.pcm);
          await this.storage.remove(item.key);
          this.backoffMs = 500;
          await this.notifyCount();
        } catch {
          this.scheduleRetry();
          break;
        }
      }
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

  private async notifyCount(): Promise<void> {
    const all = await this.storage.list();
    this.onBacklogChange?.(all.length);
  }

  destroy(): void {
    if (this.retryTimer) {
      clearTimeout(this.retryTimer);
      this.retryTimer = null;
    }
  }
}
