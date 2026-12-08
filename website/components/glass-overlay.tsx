export function GlassOverlay({ variant = 'dark' }: { variant?: 'dark' | 'adaptive' }) {
  return (
    <>
      <div
        aria-hidden="true"
        className={
          variant === 'dark'
            ? 'pointer-events-none absolute inset-0 bg-[radial-gradient(120%_80%_at_0%_0%,rgba(255,255,255,0.08),transparent_55%),radial-gradient(80%_60%_at_100%_100%,rgba(245,158,11,0.06),transparent_60%)]'
            : 'pointer-events-none absolute inset-0 bg-[radial-gradient(120%_80%_at_0%_0%,rgba(255,255,255,0.6),transparent_55%),radial-gradient(80%_60%_at_100%_100%,rgba(245,158,11,0.05),transparent_60%)] dark:bg-[radial-gradient(120%_80%_at_0%_0%,rgba(255,255,255,0.08),transparent_55%),radial-gradient(80%_60%_at_100%_100%,rgba(245,158,11,0.06),transparent_60%)]'
        }
      />
      <div
        aria-hidden="true"
        className={
          variant === 'dark'
            ? 'bourbon-grain pointer-events-none absolute inset-0 opacity-[0.045]'
            : 'bourbon-grain pointer-events-none absolute inset-0 opacity-[0.03] dark:opacity-[0.045]'
        }
      />
    </>
  );
}
