import '@fontsource-variable/inter';
import '@fontsource-variable/jetbrains-mono';
import './global.css';

import type { Metadata } from 'next';
import type { ReactNode } from 'react';
import { RootProvider } from 'fumadocs-ui/provider/next';
import { withBasePath } from '@/lib/base-path';

export const metadata: Metadata = {
  title: {
    default: 'Bourbon — Explicit Go. Zero Magic.',
    template: '%s | Bourbon',
  },
  description:
    'A contracts-first Go framework where every router, driver, and middleware is visible, swappable, and 8.0 MB at rest (25.8k RPS on fasthttp).',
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
    <html lang="en" suppressHydrationWarning className="font-sans">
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
