import { readdirSync, readFileSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { gzipSync } from 'node:zlib';

const ASSETS_DIR = join(process.cwd(), 'dist', 'assets');
const MAX_ENTRY_GZIP_BYTES = 350 * 1024;

const files = readdirSync(ASSETS_DIR);
const entryFiles = files.filter((f) => /^index-.*\.js$/.test(f));

if (entryFiles.length !== 1) {
  console.error(`Expected exactly 1 index-*.js entry chunk in ${ASSETS_DIR}, found ${entryFiles.length}:`, entryFiles);
  process.exit(1);
}

const entryFile = entryFiles[0];
const entryPath = join(ASSETS_DIR, entryFile);
const rawBytes = statSync(entryPath).size;
const entrySource = readFileSync(entryPath);
const gzipBytes = gzipSync(entrySource).length;

console.log(
  `Entry chunk ${entryFile}: raw=${(rawBytes / 1024).toFixed(1)} KiB, gzip=${(gzipBytes / 1024).toFixed(1)} KiB`
);

if (gzipBytes > MAX_ENTRY_GZIP_BYTES) {
  console.error(
    `Entry bundle gzip size ${gzipBytes} exceeds budget ${MAX_ENTRY_GZIP_BYTES} bytes (${(MAX_ENTRY_GZIP_BYTES / 1024).toFixed(0)} KiB)`
  );
  process.exit(1);
}

const hlsChunks = files.filter((f) => /^hls-.*\.js$/.test(f));
const jassubChunks = files.filter((f) => /^jassub-.*\.js$/.test(f));
const jassubWasm = files.filter((f) => /^jassub-.*\.wasm$/.test(f));

if (hlsChunks.length === 0) {
  console.error('Expected isolated lazy hls-*.js chunk in dist/assets, found none');
  process.exit(1);
}
if (jassubChunks.length === 0 || jassubWasm.length === 0) {
  console.error('Expected isolated lazy jassub-*.js and jassub-*.wasm assets in dist/assets');
  process.exit(1);
}

const entryText = entrySource.toString('utf8');
if (entryText.includes('hls.js') || entryText.includes('jassub-worker')) {
  console.error('Main entry bundle appears to reference hls.js or jassub-worker directly');
  process.exit(1);
}

console.log(
  `Lazy chunks OK: hls=[${hlsChunks.join(', ')}], jassub=[${jassubChunks.join(', ')}], wasm=${jassubWasm.length}`
);
