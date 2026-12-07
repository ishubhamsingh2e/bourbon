import { defineConfig, defineDocs } from 'fumadocs-mdx/config';
import { remarkPlantUML } from './lib/remark-plantuml.mjs';

export const docs = defineDocs({
  dir: 'content/docs',
});

export default defineConfig({
  mdxOptions: {
    remarkPlugins: (v) => [remarkPlantUML, ...v],
    rehypeCodeOptions: {
      fallbackLanguage: 'plaintext',
    },
  },
});
