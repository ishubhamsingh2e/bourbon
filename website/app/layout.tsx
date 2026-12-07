import '@fontsource-variable/geist';
import '@fontsource-variable/geist-mono';
import './global.css';

import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { RootProvider } from 'fumadocs-ui/provider/next';
import { withBasePath } from '@/lib/base-path';

export const metadata: Metadata = {
  title: {
    default: 'Bourbon — High-Performance, Small-Footprint Go Web Framework',
    template: '%s | Bourbon',
  },
  description:
    'High flexibility, fast iteration, high performance (26.7k RPS), and a small footprint (8.1 MB RAM) for Go 1.26+.',
  icons: {
    icon: [
      { url: withBasePath('/brand/bourbon-logo.svg'), type: 'image/svg+xml' },
      { url: withBasePath('/favicon.ico'), sizes: 'any' },
    ],
    apple: withBasePath('/apple-icon.png'),
  },
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning>
      <head>
        <meta name="color-scheme" content="light dark" />
      </head>
      <body className="flex min-h-screen flex-col bg-background text-foreground">
        <RootProvider
          theme={{
            defaultTheme: 'system',
            enableSystem: true,
          }}
          search={{
            options: {
              type: 'static',
              api: withBasePath('/api/search.json'),
            },
          }}
        >
          {children}
        </RootProvider>
      </body>
    </html>
  );
}
