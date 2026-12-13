// Generates the shared test fixture /tmp/genimg/gradient.png (an
// 1800x1200 RGB gradient) that the media/e2e suites upload. Pure Node:
// writes a minimal PNG by hand (zlib + CRC32), no dependencies.
import { mkdirSync, existsSync, writeFileSync } from 'node:fs';
import { deflateSync } from 'node:zlib';

const W = 1800, H = 1200;
const OUT = '/tmp/genimg/gradient.png';

// ── PNG encoder ────────────────────────────────────────────────────
const crcTable = (() => {
  const t = new Uint32Array(256);
  for (let n = 0; n < 256; n++) {
    let c = n;
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    t[n] = c >>> 0;
  }
  return t;
})();

function crc32(buf) {
  let c = 0xffffffff;
  for (const b of buf) c = crcTable[(c ^ b) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}

function chunk(type, data) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length);
  const body = Buffer.concat([Buffer.from(type, 'ascii'), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body));
  return Buffer.concat([len, body, crc]);
}

// Raw scanlines: filter byte 0 + RGB pixels, diagonal gradient.
const raw = Buffer.alloc(H * (1 + W * 3));
let o = 0;
for (let y = 0; y < H; y++) {
  raw[o++] = 0;
  for (let x = 0; x < W; x++) {
    raw[o++] = (x * 255) / W;
    raw[o++] = (y * 255) / H;
    raw[o++] = ((x + y) * 255) / (W + H);
  }
}

const ihdr = Buffer.alloc(13);
ihdr.writeUInt32BE(W, 0);
ihdr.writeUInt32BE(H, 4);
ihdr[8] = 8;  // bit depth
ihdr[9] = 2;  // color type: truecolor RGB

const png = Buffer.concat([
  Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
  chunk('IHDR', ihdr),
  chunk('IDAT', deflateSync(raw, { level: 6 })),
  chunk('IEND', Buffer.alloc(0)),
]);

mkdirSync('/tmp/genimg', { recursive: true });
if (!existsSync(OUT)) {
  writeFileSync(OUT, png);
  console.log('wrote fixture', OUT, png.length, 'bytes');
} else {
  console.log('fixture already present:', OUT);
}

// ── companion fixtures ─────────────────────────────────────────────
// fake.mp4: an ISO-BMFF file whose bytes 4..8 are "ftyp", the magic the
// server's video sniff accepts. evil.*: text masquerading as media,
// which the server must refuse.
const companions = {
  'fake.mp4': Buffer.concat([
    Buffer.from([0x00, 0x00, 0x00, 0x18]),          // box size 24
    Buffer.from('ftyp'),
    Buffer.from('isom'),                            // major brand
    Buffer.from([0x00, 0x00, 0x02, 0x00]),          // minor version
    Buffer.from('isomiso2mp41'),                    // compatible brands
    Buffer.from([0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00]),
  ]),
  'evil.mp4': Buffer.from('#!/bin/sh\necho pwned\n', 'ascii'),
  'evil.png': Buffer.from('<?php echo "pwned"; ?>\n', 'ascii'),
};
for (const [name, data] of Object.entries(companions)) {
  const p = `/tmp/genimg/${name}`;
  if (!existsSync(p)) {
    writeFileSync(p, data);
    console.log('wrote fixture', p, data.length, 'bytes');
  }
}