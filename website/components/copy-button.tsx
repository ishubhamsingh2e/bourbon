'use client';

import { useEffect, useRef, useState } from 'react';
import { RiCheckLine, RiErrorWarningLine, RiFileCopyLine } from '@remixicon/react';
import { cn } from '@/lib/utils';

interface CopyButtonProps {
  text: string;
  label?: string;
  className?: string;
  showLabel?: boolean;
}

export function CopyButton({
  text,
  label = 'Copy snippet',
  className,
  showLabel = false,
}: CopyButtonProps) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'error'>('idle');
  const timerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current !== null) {
        window.clearTimeout(timerRef.current);
      }
    };
  }, []);

  async function handleCopy() {
    if (!text) return;
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
    }
    try {
      await navigator.clipboard.writeText(text);
      setStatus('copied');
    } catch {
      setStatus('error');
    }
    timerRef.current = window.setTimeout(() => {
      setStatus('idle');
    }, 2000);
  }

  return (
    <span className="relative inline-flex items-center">
      <button
        type="button"
        onClick={handleCopy}
        aria-label={label}
        data-copied={status === 'copied' ? '' : undefined}
        data-failed={status === 'error' ? '' : undefined}
        className={cn(
          'inline-flex cursor-pointer items-center justify-center gap-1.5 rounded-full border border-border bg-background/80 text-xs font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          showLabel ? 'min-h-7 px-3 py-1' : 'size-7 p-0',
          className,
        )}
      >
        {status === 'copied' ? (
          <RiCheckLine className="size-3.5 text-amber-600 dark:text-amber-400" aria-hidden="true" />
        ) : status === 'error' ? (
          <RiErrorWarningLine className="size-3.5 text-destructive" aria-hidden="true" />
        ) : (
          <RiFileCopyLine className="size-3.5" aria-hidden="true" />
        )}
        {showLabel ? (
          <span>
            {status === 'copied' ? 'Copied' : status === 'error' ? 'Failed' : 'Copy'}
          </span>
        ) : null}
      </button>
      <span role="status" aria-live="polite" className="sr-only">
        {status === 'copied' ? 'Copied to clipboard' : status === 'error' ? 'Copy failed' : ''}
      </span>
    </span>
  );
}
