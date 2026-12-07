import { withBasePath } from '@/lib/base-path';

interface BourbonLogoProps {
  showVersion?: boolean;
  size?: 'sm' | 'md' | 'lg';
}

const SIZES = {
  sm: 'size-5',
  md: 'size-6',
  lg: 'size-8',
} as const;

export function BourbonLogo({ showVersion = false, size = 'md' }: BourbonLogoProps) {
  return (
    <span className="inline-flex items-center gap-2 font-semibold tracking-tight text-foreground">
      <img
        src={withBasePath('/brand/bourbon-logo.svg')}
        alt=""
        aria-hidden="true"
        className={`${SIZES[size]} shrink-0 select-none`}
      />
      <span>Bourbon</span>
      {showVersion ? (
        <span className="rounded-md border border-border bg-muted px-1.5 py-0.5 font-mono text-[11px] font-medium leading-none text-muted-foreground">
          v0.0.1
        </span>
      ) : null}
    </span>
  );
}
