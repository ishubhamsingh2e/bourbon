import { mkdir, copyFile } from 'node:fs/promises';

await mkdir('dist', { recursive: true });

const result = await Bun.build({
  entrypoints: ['src/main.tsx'],
  outdir: 'dist',
  target: 'browser',
  minify: true,
  sourcemap: 'external',
});

if (!result.success) {
  for (const log of result.logs) {
    console.error(log);
  }
  process.exit(1);
}

await copyFile('index.html', 'dist/index.html');
console.log(`Built ${result.outputs.length} bundle artifact(s) into dist/`);
