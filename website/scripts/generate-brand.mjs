import fs from 'node:fs/promises';
import path from 'node:path';
import sharp from 'sharp';

const root = path.resolve(import.meta.dirname, '..');
const svgPath = path.join(root, 'public', 'brand', 'bourbon-logo.svg');
const appDir = path.join(root, 'app');
const publicDir = path.join(root, 'public');

function buildIco(pngBuffers) {
  const count = pngBuffers.length;
  const headerSize = 6 + count * 16;
  const header = Buffer.alloc(headerSize);
  header.writeUInt16LE(0, 0);
  header.writeUInt16LE(1, 2);
  header.writeUInt16LE(count, 4);

  let offset = headerSize;
  const chunks = [header];

  pngBuffers.forEach(({ size, data }, index) => {
    const entryOffset = 6 + index * 16;
    header.writeUInt8(size >= 256 ? 0 : size, entryOffset);
    header.writeUInt8(size >= 256 ? 0 : size, entryOffset + 1);
    header.writeUInt8(0, entryOffset + 2);
    header.writeUInt8(0, entryOffset + 3);
    header.writeUInt16LE(1, entryOffset + 4);
    header.writeUInt16LE(32, entryOffset + 6);
    header.writeUInt32LE(data.length, entryOffset + 8);
    header.writeUInt32LE(offset, entryOffset + 12);
    offset += data.length;
    chunks.push(data);
  });

  return Buffer.concat(chunks);
}

async function main() {
  await fs.mkdir(appDir, { recursive: true });
  await fs.mkdir(publicDir, { recursive: true });

  const svg = await fs.readFile(svgPath);

  await fs.copyFile(svgPath, path.join(appDir, 'icon.svg'));

  await sharp(svg, { density: 384 }).resize(64, 64).png().toFile(path.join(appDir, 'icon.png'));
  await sharp(svg, { density: 384 }).resize(180, 180).png().toFile(path.join(appDir, 'apple-icon.png'));

  const icoSizes = [16, 32, 48];
  const pngBuffers = await Promise.all(
    icoSizes.map(async (size) => ({
      size,
      data: await sharp(svg, { density: 384 }).resize(size, size).png().toBuffer(),
    })),
  );

  await fs.writeFile(path.join(publicDir, 'favicon.ico'), buildIco(pngBuffers));
  console.log('Generated cross-OS icon.svg, icon.png, apple-icon.png, and favicon.ico');
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
