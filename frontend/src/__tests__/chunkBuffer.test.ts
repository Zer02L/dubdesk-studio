import { describe, expect, it } from 'vitest';
import { ChunkUploadQueue, type ChunkStorageDriver, type PendingChunkMeta, type StoredChunk } from '../audio/chunkBuffer';

class MemoryStorage implements ChunkStorageDriver {
  map = new Map<string, StoredChunk>();
  async save(chunk: StoredChunk): Promise<void> {
    this.map.set(chunk.key, chunk);
  }
  async remove(key: string): Promise<void> {
    this.map.delete(key);
  }
  async list(): Promise<StoredChunk[]> {
    return Array.from(this.map.values()).sort((a, b) => a.meta.seqNo - b.meta.seqNo);
  }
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

    const meta: PendingChunkMeta = {
      sessionId: 's1',
      actorId: 'a1',
      seqNo: 0,
      sampleRate: 48000,
      channels: 1,
      exactSampleOffset: 0,
      mediaPositionAtChunkMs: 1000,
      serverUtcEstimatedMs: 1000,
      deviceLatencyMs: 20,
      ctxTimeSec: 0,
      sampleCount: 48000,
    };

    await queue.enqueue(meta, new ArrayBuffer(16));
    // First flush failed -> chunk must still be persisted in local storage!
    await new Promise((r) => setTimeout(r, 30));
    expect((await store.list()).length).toBe(1);

    // Manual flush (simulating reconnect) succeeds -> removes local chunk
    await queue.flush();
    expect(uploadedSeqs).toEqual([0]);
    expect((await store.list()).length).toBe(0);
    queue.destroy();
  });
});
