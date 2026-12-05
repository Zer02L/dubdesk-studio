/**
 * Double-Ender AudioWorkletProcessor.
 * Runs in the dedicated real-time audio rendering thread (unaffected by background tab throttling).
 * Slices Float32 mono PCM into 2-second chunks with exact sample offsets and sends them to the main thread for OPFS persistence.
 */
class DoubleEnderProcessor extends AudioWorkletProcessor {
  constructor(options) {
    super();
    const opts = (options && options.processorOptions) || {};
    this.chunkDurationSec = opts.chunkDurationSec || 2;
    this.targetChunkSamples = Math.max(1024, Math.round(sampleRate * this.chunkDurationSec));
    this.buffer = new Float32Array(this.targetChunkSamples);
    this.filled = 0;
    this.seqNo = 0;
    this.totalSamples = 0;
    this.capturing = false;
    this.peakRmsCounter = 0;
    this.peakRmsMax = 0;

    this.port.onmessage = (event) => {
      const msg = event.data;
      if (!msg || typeof msg !== 'object') return;
      if (msg.type === 'start') {
        this.filled = 0;
        this.seqNo = 0;
        this.totalSamples = 0;
        this.capturing = true;
      } else if (msg.type === 'stop') {
        if (this.capturing && this.filled > 0) {
          this.flushChunk(true);
        }
        this.capturing = false;
        this.port.postMessage({ type: 'stopped' });
      }
    };
  }

  flushChunk(isFinal) {
    const slice = this.buffer.slice(0, this.filled);
    const exactSampleOffset = this.totalSamples - this.filled;
    this.port.postMessage(
      {
        type: 'chunk',
        seqNo: this.seqNo,
        sampleRate,
        channels: 1,
        sampleCount: this.filled,
        exactSampleOffset,
        ctxTimeSec: currentTime,
        isFinal: Boolean(isFinal),
        pcmBuffer: slice.buffer,
      },
      [slice.buffer]
    );
    this.seqNo += 1;
    this.filled = 0;
  }

  process(inputs) {
    const input = inputs[0];
    if (!input || input.length === 0 || !input[0]) {
      return true;
    }
    const ch0 = input[0];

    // Always compute lightweight RMS meter with max-hold over ~18 quanta (~20.8 Hz @ 48 kHz)
    let sumSq = 0;
    for (let i = 0; i < ch0.length; i += 1) {
      const s = ch0[i];
      sumSq += s * s;
    }
    const rms = Math.sqrt(sumSq / ch0.length);
    if (rms > this.peakRmsMax) {
      this.peakRmsMax = rms;
    }
    this.peakRmsCounter += 1;
    if (this.peakRmsCounter >= 18) {
      const peakRms = this.peakRmsMax;
      this.peakRmsCounter = 0;
      this.peakRmsMax = 0;
      this.port.postMessage({ type: 'meter', rms: peakRms, capturing: this.capturing });
    }

    if (!this.capturing) {
      return true;
    }

    let offset = 0;
    while (offset < ch0.length) {
      const remaining = this.targetChunkSamples - this.filled;
      const toCopy = Math.min(remaining, ch0.length - offset);
      this.buffer.set(ch0.subarray(offset, offset + toCopy), this.filled);
      this.filled += toCopy;
      this.totalSamples += toCopy;
      offset += toCopy;

      if (this.filled >= this.targetChunkSamples) {
        this.flushChunk(false);
      }
    }

    return true;
  }
}

registerProcessor('double-ender-processor', DoubleEnderProcessor);
