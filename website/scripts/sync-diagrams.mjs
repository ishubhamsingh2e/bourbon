import { execFileSync } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs/promises';
import path from 'node:path';

const root = path.resolve(import.meta.dirname, '..');
const docsDir = path.join(root, 'content', 'docs');
const diagramsDir = path.join(root, 'public', 'diagrams');

const THEME_STYLES = {
  light: `!option handwritten false
<style>
root {
  BackgroundColor transparent
  FontName Helvetica
  FontSize 12
  FontColor #18181b
  LineColor #52525b
}
actor {
  BackgroundColor #f4f4f5
  LineColor #3f3f46
  FontColor #18181b
}
participant {
  BackgroundColor #f4f4f5
  LineColor #d4d4d8
  FontColor #18181b
  RoundCorner 6
}
database, queue {
  BackgroundColor #fffbeb
  LineColor #d97706
  FontColor #18181b
  RoundCorner 6
}
arrow {
  LineColor #52525b
  FontColor #27272a
}
sequenceDiagram {
  separator {
    BackgroundColor #f4f4f5
    LineColor #d4d4d8
    FontColor #52525b
  }
}
</style>`,
  dark: `!option handwritten false
<style>
root {
  BackgroundColor transparent
  FontName Helvetica
  FontSize 12
  FontColor #f4f4f5
  LineColor #a1a1aa
}
actor {
  BackgroundColor #27272a
  LineColor #e4e4e7
  FontColor #f4f4f5
}
participant {
  BackgroundColor #18181b
  LineColor #52525b
  FontColor #f4f4f5
  RoundCorner 6
}
database, queue {
  BackgroundColor #1c1917
  LineColor #f59e0b
  FontColor #f4f4f5
  RoundCorner 6
}
arrow {
  LineColor #d4d4d8
  FontColor #e4e4e7
}
sequenceDiagram {
  separator {
    BackgroundColor #18181b
    LineColor #3f3f46
    FontColor #a1a1aa
  }
}
</style>`,
};

async function walkMdx(dir) {
  const entries = await fs.readdir(dir, { withFileTypes: true });
  const files = [];
  for (const entry of entries) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      files.push(...(await walkMdx(full)));
    } else if (entry.name.endsWith('.mdx') || entry.name.endsWith('.md')) {
      files.push(full);
    }
  }
  return files;
}

function hashSource(src) {
  return crypto.createHash('sha256').update(src.trim()).digest('hex').slice(0, 12);
}

function applyTheme(code, theme) {
  const cleanedLines = code
    .split(/\r?\n/)
    .filter((line) => !line.trim().startsWith('skinparam ') && !line.trim().startsWith('!option '));
  const idx = cleanedLines.findIndex((line) => line.trim() === '@startuml');
  if (idx === -1) return code;
  cleanedLines.splice(idx + 1, 0, THEME_STYLES[theme]);
  return cleanedLines.join('\n');
}

async function renderIfMissing(svgFile, source) {
  try {
    await fs.access(svgFile);
    return;
  } catch {
    // Cache miss: render via Kroki using system TLS roots via curl
  }

  const svg = execFileSync(
    'curl',
    ['-sSfL', '-X', 'POST', '-H', 'Content-Type: text/plain', '--data-binary', '@-', 'https://kroki.io/plantuml/svg'],
    { input: source, encoding: 'utf8', maxBuffer: 5 * 1024 * 1024 },
  );
  if (!svg.includes('<svg')) {
    throw new Error(`Invalid SVG output from Kroki for ${path.basename(svgFile)}`);
  }
  if (svg.includes('deprecated')) {
    throw new Error(`PlantUML emitted deprecation warning in ${path.basename(svgFile)}`);
  }
  await fs.writeFile(svgFile, svg, 'utf8');
}

async function main() {
  await fs.mkdir(diagramsDir, { recursive: true });
  const files = await walkMdx(docsDir);
  const blockRe = /```(?:plantuml|puml)\r?\n([\s\S]*?)```/g;

  const uniqueDiagrams = new Map();
  for (const file of files) {
    const content = await fs.readFile(file, 'utf8');
    for (const match of content.matchAll(blockRe)) {
      const code = match[1].trim();
      uniqueDiagrams.set(hashSource(code), code);
    }
  }

  let renderedCount = 0;
  for (const [hash, code] of uniqueDiagrams) {
    await renderIfMissing(path.join(diagramsDir, `${hash}-light.svg`), applyTheme(code, 'light'));
    await renderIfMissing(path.join(diagramsDir, `${hash}-dark.svg`), applyTheme(code, 'dark'));
    renderedCount++;
  }

  console.log(`Synced ${renderedCount} themed SVG diagrams (light + dark) -> public/diagrams/`);
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
