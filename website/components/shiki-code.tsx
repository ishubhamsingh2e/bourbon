'use client';

import { useEffect, useState } from 'react';
import { cn } from '@/lib/utils';

interface ShikiCodeProps {
  code: string;
  lang?: string;
  className?: string;
  diff?: boolean;
}

export function ShikiCode({ code, lang = 'go', className, diff = false }: ShikiCodeProps) {
  const [html, setHtml] = useState<string>('');

  useEffect(() => {
    let active = true;
    async function highlight() {
      try {
        const { codeToHtml } = await import('shiki');
        const transformers = diff
          ? [(await import('@shikijs/transformers')).transformerNotationDiff({ matchAlgorithm: 'v3' })]
          : undefined;
        const out = await codeToHtml(code, {
          lang,
          theme: 'github-dark',
          transformers,
        });
        if (active) {
          setHtml(out);
        }
      } catch {
        if (active) {
          setHtml('');
        }
      }
    }
    void highlight();
    return () => {
      active = false;
    };
  }, [code, lang, diff]);

  const baseClass = cn(
    'shiki-home not-fumadocs-codeblock font-mono text-[13px] leading-relaxed [&>pre]:m-0! [&>pre]:overflow-x-auto [&>pre]:bg-transparent! [&>pre]:p-0! [&>pre]:whitespace-pre [&>pre]:[tab-size:4] [&>pre>code]:block [&>pre>code]:w-max [&>pre>code]:min-w-full [&>pre>code]:p-4 [&>pre>code]:font-mono',
    diff &&
      '[&>pre.has-diff>code]:flex [&>pre.has-diff>code]:flex-col [&>pre.has-diff>code]:px-0 [&>pre.has-diff>code]:py-5 [&>pre.has-diff>code>.line]:min-h-[1lh] [&>pre.has-diff>code>.line]:w-full [&>pre.has-diff>code>.line]:pr-5 [&>pre.has-diff>code>.line]:pl-8 [&>pre.has-diff>code>.line.diff.add]:relative [&>pre.has-diff>code>.line.diff.add]:bg-emerald-500/15 [&>pre.has-diff>code>.line.diff.add]:shadow-[inset_2px_0_0_0_rgb(52,211,153)] [&>pre.has-diff>code>.line.diff.add]:before:absolute [&>pre.has-diff>code>.line.diff.add]:before:left-3 [&>pre.has-diff>code>.line.diff.add]:before:font-semibold [&>pre.has-diff>code>.line.diff.add]:before:text-emerald-400 [&>pre.has-diff>code>.line.diff.add]:before:content-["+"] [&>pre.has-diff>code>.line.diff.remove]:relative [&>pre.has-diff>code>.line.diff.remove]:bg-rose-500/15 [&>pre.has-diff>code>.line.diff.remove]:shadow-[inset_2px_0_0_0_rgb(251,113,133)] [&>pre.has-diff>code>.line.diff.remove]:before:absolute [&>pre.has-diff>code>.line.diff.remove]:before:left-3 [&>pre.has-diff>code>.line.diff.remove]:before:font-semibold [&>pre.has-diff>code>.line.diff.remove]:before:text-rose-400 [&>pre.has-diff>code>.line.diff.remove]:before:content-["-"]',
    className,
  );

  if (html) {
    return (
      <div
        className={baseClass}
        dangerouslySetInnerHTML={{ __html: html }}
      />
    );
  }

  return (
    <div className={baseClass}>
      <pre className="text-zinc-100">
        <code>{code}</code>
      </pre>
    </div>
  );
}
