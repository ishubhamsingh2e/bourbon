import type { ReactNode } from 'react';
import { DocsLayout } from 'fumadocs-ui/layouts/notebook';
import { baseOptions } from '@/lib/layout.shared';
import { source } from '@/lib/source';

export default function Layout({ children }: { children: ReactNode }) {
  const { links: _links, ...base } = baseOptions();

  return (
    <DocsLayout
      tree={source.pageTree}
      {...base}
      links={[]}
      nav={{
        ...base.nav,
        mode: 'top',
      }}
      sidebar={{
        collapsible: true,
      }}
    >
      {children}
    </DocsLayout>
  );
}
