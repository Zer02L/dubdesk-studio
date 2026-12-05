import { describe, expect, it } from 'vitest';
import {
  ChunkUploadQueue,
  type ChunkStorageDriver,
  type PendingChunkMeta,
  type StoredChunk,
  type StoredChunkMeta,
} from '../audio/chunkBuffer';

class MemoryStorage implements ChunkStorageDriver {
  map = new Map<string, StoredChunk>();
  listCalls = 0;
  listMetaCalls = 0;
  readPCMCalls = 0;
  countCalls = 0;

  async save(chunk: StoredChunk): Promise<void> {
    this.map.set(chunk.key, chunk);
  }
  async remove(key: string): Promise<void> {
    this.map.delete(key);
  }
  async count(): Promise<number> {
    this.countCalls += 1;
    return this.map.size;
  }
  async listMeta(): Promise<StoredChunkMeta[]> {
    this.listMetaCalls += 1;
    return Array.from(this.map.values())
      .map((c) => ({ key: c.key, meta: c.meta }))
      .sort((a, b) => a.meta.seqNo - b.meta.seqNo);
  }
  async readPCM(key: string): Promise<ArrayBuffer | null> {
    this.readPCMCalls += 1;
    return this.map.get(key)?.pcm ?? null;
  }
  async list(): Promise<StoredChunk[]> {
    this.listCalls += 1;
    return Array.from(this.map.values()).sort((a, b) => a.meta.seqNo - b.meta.seqNo);
  }
}

function makeMeta(seqNo: number): PendingChunkMeta {
  return {
    sessionId: 's1',
    actorId: 'a1',
    seqNo,
    sampleRate: 48000,
    channels: 1,
    exactSampleOffset: seqNo * 48000,
    mediaPositionAtChunkMs: 1000 + seqNo * 1000,
    serverUtcEstimatedMs: 1000 + seqNo * 1000,
    deviceLatencyMs: 20,
    ctxTimeSec: seqNo,
    sampleCount: 48000,
  };
}

describe('ChunkUploadQueue crash/offline resilience', () => {
  it('persists chunk locally before upload, retries after failure, and deletes only on 200', async () => {
    const store = new MemoryStorage();
    let failFirst = true;
    const uploadedSeqs: number[] = [];
    const counts: number[] = [];

    const queue = new ChunkUploadQueue(
      store,
      async (meta) => {
        if (failFirst) {
          failFirst = false;
          throw new Error('network offline');
        }
        uploadedSeqs.push(meta.seqNo);
      },
      (c) => counts.push(c)
    );

    await queue.enqueue(makeMeta(0), new ArrayBuffer(16));
    // First flush failed -> chunk must still be persisted in local storage!
    await new Promise((r) => setTimeout(r, 30));
    expect(await store.count()).toBe(1);

    // Manual flush (simulating reconnect) succeeds -> removes local chunk
    await queue.flush();
    expect(uploadedSeqs).toEqual([0]);
    expect(await store.count()).toBe(0);
    queue.destroy();
  });

  it('flushes 50 offline chunks in O(K) storage reads without re-listing all PCM', async () => {
    const store = new MemoryStorage();
    for (let i = 0; i < 50; i += 1) {
      const meta = makeMeta(i);
      await store.save({
        key: `s1__a1__${String(i).padStart(8, '0')}`,
        meta,
        pcm: new ArrayBuffer(16),
      });
    }

    const uploadedSeqs: number[] = [];
    const counts: number[] = [];
    const queue = new ChunkUploadQueue(
      store,
      async (meta) => {
        uploadedSeqs.push(meta.seqNo);
      },
      (c) => counts.push(c)
    );

    await queue.flush();

    expect(uploadedSeqs).toHaveLength(50);
    expect(uploadedSeqs[0]).toBe(0);
    expect(uploadedSeqs[49]).toBe(49);
    expect(store.readPCMCalls).toBe(50);
    expect(store.listMetaCalls).toBe(1);
    expect(store.listCalls).toBe(0);
    expect(counts[counts.length - 1]).toBe(0);
    queue.destroy();
  });
});
