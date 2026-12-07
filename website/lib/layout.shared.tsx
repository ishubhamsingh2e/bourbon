import type { BaseLayoutProps } from 'fumadocs-ui/layouts/shared';
import { BourbonLogo } from '@/components/bourbon-logo';

export function baseOptions(): BaseLayoutProps {
  return {
    nav: {
      title: <BourbonLogo showVersion />,
      url: '/',
      transparentMode: 'top',
    },
    links: [
      {
        text: 'Documentation',
        url: '/docs',
        active: 'nested-url',
      },
      {
        text: 'Workspace Setup',
        url: '/docs/getting-started/workspace-setup',
        active: 'url',
      },
      {
        text: 'Benchmarks',
        url: '/docs/benchmarks',
        active: 'url',
      },
      {
        text: 'CLI Reference',
        url: '/docs/operations/cli-reference',
        active: 'url',
      },
    ],
    githubUrl: 'https://github.com/ishubhamsingh2e/bourbon',
  };
}
