'use client';

import { useId, useMemo, useState } from 'react';
import { RiFileCodeLine, RiFolderLine, RiTerminalLine } from '@remixicon/react';
import { clsx } from 'clsx';
import { CopyButton } from '@/components/copy-button';
import { GlassOverlay } from '@/components/glass-overlay';
import { ShikiCode } from '@/components/shiki-code';

type Profile = 'api' | 'fullstack' | 'web' | 'worker';
type Structure = 'feature' | 'layered' | 'hexagonal' | 'minimal';
type Database = 'sqlite' | 'postgres' | 'mysql' | 'none';
type Cache = 'memory' | 'none';
type Auth = 'jwt' | 'session' | 'none';
type PreviewTab = 'command' | 'manifest' | 'tree' | 'env';

const SOURCE_DIR_BY_STRUCTURE: Record<Structure, string> = {
  feature: 'internal/modules',
  layered: 'controllers',
  hexagonal: 'internal/adapters/http',
  minimal: 'internal',
};

function sanitizeSlug(raw: string): string {
  const cleaned = raw.trim().toLowerCase().replace(/[^a-z0-9-_]/g, '-').replace(/-+/g, '-');
  return cleaned || 'my-service';
}

function buildDirectoryTree(
  name: string,
  structure: Structure,
  db: Database,
  workspace: boolean,
): string {
  const lines = [`${name}/`, '├── bourbon.yaml', '├── go.mod'];
  if (workspace) {
    lines.push('├── go.work');
  }
  lines.push('├── .env', '├── .env.example', '├── main.go', '├── main_test.go', '├── config/', '│   └── settings.go');

  if (db !== 'none') {
    lines.push('├── cmd/', '│   └── migrate/', '│       └── main.go', '├── db/', '│   └── migrations/', '│       └── 20260819000000_create_users_table.go');
  }

  switch (structure) {
    case 'feature':
      lines.push(
        '└── internal/',
        '    └── modules/',
        '        ├── system/',
        '        │   └── routes.go',
        '        └── users/',
        '            ├── controller.go',
        '            ├── model.go',
        '            ├── repository.go',
        '            ├── routes.go',
        '            └── service.go',
      );
      break;
    case 'layered':
      lines.push(
        '├── controllers/',
        '│   └── users_controller.go',
        '├── services/',
        '│   └── users_service.go',
        '├── repositories/',
        '│   └── users_repository.go',
        '├── models/',
        '│   └── user.go',
        '└── routes/',
        '    └── routes.go',
      );
      break;
    case 'hexagonal':
      lines.push(
        '└── internal/',
        '    ├── domain/',
        '    │   └── user.go',
        '    ├── application/',
        '    │   └── user_service.go',
        '    └── adapters/',
        '        ├── http/',
        '        │   ├── user_handler.go',
        '        │   └── routes.go',
        '        └── repository/',
        '            └── user_repo.go',
      );
      break;
    case 'minimal':
      lines.push(
        '└── internal/',
        '    ├── handlers/',
        '    │   └── users.go',
        '    └── routes.go',
      );
      break;
  }

  return lines.join('\n');
}

interface RadioColumnProps<T extends string> {
  legend: string;
  name: string;
  value: T;
  options: readonly { value: T; label: string; hint?: string }[];
  onChange: (val: T) => void;
}

function RadioColumn<T extends string>({
  legend,
  name,
  value,
  options,
  onChange,
}: RadioColumnProps<T>) {
  return (
    <fieldset className="m-0 flex flex-col gap-2.5 border-0 p-0">
      <legend className="p-0 text-xs font-semibold tracking-tight text-foreground">
        {legend}
      </legend>
      <div className="flex flex-col gap-2">
        {options.map((opt) => {
          const checked = opt.value === value;
          return (
            <label
              key={opt.value}
              className="inline-flex cursor-pointer items-center gap-2.5 text-xs"
            >
              <input
                type="radio"
                name={name}
                value={opt.value}
                checked={checked}
                onChange={() => onChange(opt.value)}
                className="size-3.5 shrink-0 cursor-pointer"
              />
              <span className={clsx('font-mono', checked ? 'font-semibold text-foreground' : 'text-muted-foreground')}>
                {opt.label}
              </span>
              {opt.hint ? (
                <span className="text-[11px] text-muted-foreground/75">{opt.hint}</span>
              ) : null}
            </label>
          );
        })}
      </div>
    </fieldset>
  );
}

interface ToggleSwitchProps {
  id: string;
  label: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}

function ToggleSwitch({ id, label, checked, onChange }: ToggleSwitchProps) {
  return (
    <div className="inline-flex items-center gap-2.5">
      <button
        id={id}
        type="button"
        role="switch"
        aria-checked={checked}
        onClick={() => onChange(!checked)}
        className={clsx(
          'relative inline-flex h-5 w-9 shrink-0 cursor-pointer items-center rounded-full border transition-colors',
          checked
            ? 'border-amber-600 bg-amber-600 dark:border-amber-500 dark:bg-amber-500'
            : 'border-border bg-muted',
        )}
      >
        <span
          aria-hidden="true"
          className={clsx(
            'inline-block size-3.5 rounded-full bg-white shadow-2xs transition-transform',
            checked ? 'translate-x-4.5' : 'translate-x-0.5',
          )}
        />
      </button>
      <label htmlFor={id} className="cursor-pointer text-xs font-medium text-foreground">
        {label}
      </label>
    </div>
  );
}

export function WorkspaceConfigurator() {
  const baseId = useId();
  const [projectName, setProjectName] = useState('orders-api');
  const [modulePath, setModulePath] = useState('github.com/acme/orders-api');
  const [profile, setProfile] = useState<Profile>('api');
  const [structure, setStructure] = useState<Structure>('feature');
  const [db, setDb] = useState<Database>('sqlite');
  const [cache, setCache] = useState<Cache>('memory');
  const [auth, setAuth] = useState<Auth>('jwt');
  const [workspace, setWorkspace] = useState(true);
  const [activeTab, setActiveTab] = useState<PreviewTab>('command');

  const safeName = useMemo(() => sanitizeSlug(projectName), [projectName]);
  const effectiveModule = modulePath.trim() || safeName;

  const command = useMemo(() => {
    const flags = [
      `--profile=${profile}`,
      `--structure=${structure}`,
      `--db=${db}`,
      `--cache=${cache}`,
      `--auth=${auth}`,
    ];
    if (effectiveModule !== safeName) {
      flags.push(`--module=${effectiveModule}`);
    }
    if (workspace) {
      flags.push('--workspace');
    }
    return `bourbon new ${safeName} ${flags.join(' ')}`;
  }, [auth, cache, db, effectiveModule, profile, safeName, structure, workspace]);

  const manifestYaml = useMemo(() => {
    const srcDir = SOURCE_DIR_BY_STRUCTURE[structure];
    return `version: "1"

project:
  name: ${safeName}
  profile: ${profile}
  structure: ${structure}
  go_module: ${effectiveModule}

paths:
  source_dir: ${srcDir}
  migrations_dir: db/migrations`;
  }, [effectiveModule, profile, safeName, structure]);

  const envAndWork = useMemo(() => {
    const snake = safeName.replace(/-/g, '_');
    let dbUrl = '';
    if (db === 'sqlite') dbUrl = 'file:storage.db?cache=shared&mode=rwc';
    if (db === 'postgres') dbUrl = `postgres://postgres:postgres@localhost:5432/${snake}_dev?sslmode=disable`;
    if (db === 'mysql') dbUrl = `root:root@tcp(localhost:3306)/${snake}_dev?parseTime=true`;

    const parts: string[] = [];
    if (workspace) {
      parts.push(`# go.work\ngo 1.26.0\n\nuse (\n\t.\n)`);
    }

    const envLines = [
      '# .env',
      `APP_NAME=${safeName}`,
      'APP_ENV=development',
      'PORT=8080',
      'HOST=0.0.0.0',
    ];
    if (db !== 'none') {
      envLines.push('', '# Database Configuration', `DB_DRIVER=${db}`, `DATABASE_URL=${dbUrl}`);
    }
    if (cache !== 'none') {
      envLines.push('', '# Cache Configuration', `CACHE_DRIVER=${cache}`);
    }
    if (auth !== 'none') {
      envLines.push('', '# Security & Authentication', `AUTH_STRATEGY=${auth}`);
      if (auth === 'jwt') {
        envLines.push('JWT_SECRET=bourbon-super-secret-development-key-change-in-prod');
      } else if (auth === 'session') {
        envLines.push('SESSION_SECRET=bourbon-session-development-key-change-in-prod');
      }
    }
    parts.push(envLines.join('\n'));
    return parts.join('\n\n');
  }, [auth, cache, db, safeName, workspace]);

  const treeText = useMemo(
    () => buildDirectoryTree(safeName, structure, db, workspace),
    [db, safeName, structure, workspace],
  );

  const previewMap: Record<PreviewTab, { content: string; copyLabel: string }> = {
    command: { content: command, copyLabel: 'Copy workspace setup command' },
    manifest: { content: manifestYaml, copyLabel: 'Copy bourbon.yaml manifest' },
    tree: { content: treeText, copyLabel: 'Copy project directory tree' },
    env: { content: envAndWork, copyLabel: 'Copy go.work and .env configuration' },
  };

  return (
    <div className="not-prose flex flex-col gap-6 border-t border-b border-border py-6">
      {/* Row 1: Project Inputs */}
      <div className="flex flex-wrap items-center gap-4">
        <label htmlFor={`${baseId}-name`} className="flex flex-col gap-1">
          <span className="text-xs font-medium text-muted-foreground">Project directory</span>
          <input
            id={`${baseId}-name`}
            type="text"
            value={projectName}
            onChange={(e) => setProjectName(e.target.value)}
            placeholder="orders-api"
            className="h-8 w-40 rounded-md border border-input bg-background px-2.5 font-mono text-xs text-foreground placeholder:text-muted-foreground"
          />
        </label>
        <label htmlFor={`${baseId}-mod`} className="flex flex-col gap-1">
          <span className="text-xs font-medium text-muted-foreground">Go module path</span>
          <input
            id={`${baseId}-mod`}
            type="text"
            value={modulePath}
            onChange={(e) => setModulePath(e.target.value)}
            placeholder="github.com/acme/orders-api"
            className="h-8 w-60 rounded-md border border-input bg-background px-2.5 font-mono text-xs text-foreground placeholder:text-muted-foreground"
          />
        </label>
      </div>

      {/* Row 2: Clean Aligned Radio Columns */}
      <div className="grid grid-cols-2 gap-6 border-t border-border/60 pt-5 sm:grid-cols-3 lg:grid-cols-5">
        <RadioColumn
          legend="Structure"
          name={`${baseId}-structure`}
          value={structure}
          onChange={setStructure}
          options={[
            { value: 'feature', label: 'feature' },
            { value: 'layered', label: 'layered' },
            { value: 'hexagonal', label: 'hexagonal' },
            { value: 'minimal', label: 'minimal' },
          ]}
        />

        <RadioColumn
          legend="Profile"
          name={`${baseId}-profile`}
          value={profile}
          onChange={setProfile}
          options={[
            { value: 'api', label: 'api' },
            { value: 'fullstack', label: 'fullstack' },
            { value: 'web', label: 'web' },
            { value: 'worker', label: 'worker' },
          ]}
        />

        <RadioColumn
          legend="Database"
          name={`${baseId}-db`}
          value={db}
          onChange={setDb}
          options={[
            { value: 'sqlite', label: 'sqlite' },
            { value: 'postgres', label: 'postgres' },
            { value: 'mysql', label: 'mysql' },
            { value: 'none', label: 'none' },
          ]}
        />

        <RadioColumn
          legend="Auth"
          name={`${baseId}-auth`}
          value={auth}
          onChange={setAuth}
          options={[
            { value: 'jwt', label: 'jwt' },
            { value: 'session', label: 'session' },
            { value: 'none', label: 'none' },
          ]}
        />

        <RadioColumn
          legend="Cache"
          name={`${baseId}-cache`}
          value={cache}
          onChange={setCache}
          options={[
            { value: 'memory', label: 'memory' },
            { value: 'none', label: 'none' },
          ]}
        />
      </div>

      {/* Row 3: Workspace Toggle */}
      <div className="flex flex-wrap items-center justify-between gap-4 border-t border-border/60 pt-4">
        <ToggleSwitch
          id={`${baseId}-workspace`}
          label="Initialize go.work workspace (--workspace)"
          checked={workspace}
          onChange={setWorkspace}
        />
      </div>

      {/* Row 4: Connected Tabbed Code Output */}
      <div className="relative overflow-hidden rounded-2xl border border-zinc-950/15 bg-zinc-950/88 text-zinc-100 shadow-[0_20px_48px_-24px_rgba(0,0,0,0.55),inset_0_1px_0_0_rgba(255,255,255,0.1)] backdrop-blur-xl dark:border-white/10 dark:bg-zinc-900/65">
        <GlassOverlay variant="dark" />
        <div className="relative z-[1] flex items-center justify-between gap-2 border-b border-white/10 bg-white/[0.03] px-3">
          <div
            role="tablist"
            aria-label="Generated output files"
            className="flex items-center gap-1 overflow-x-auto"
          >
            {([
              { id: 'command', label: 'Setup Command', Icon: RiTerminalLine },
              { id: 'manifest', label: 'bourbon.yaml', Icon: RiFileCodeLine },
              { id: 'tree', label: 'Directory Tree', Icon: RiFolderLine },
              { id: 'env', label: 'go.work & .env', Icon: RiFileCodeLine },
            ] as const).map(({ id, label, Icon }) => {
              const active = activeTab === id;
              return (
                <button
                  key={id}
                  id={`${baseId}-tab-${id}`}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setActiveTab(id)}
                  className={clsx(
                    'relative inline-flex shrink-0 cursor-pointer items-center gap-1.5 border-b-2 px-3 py-2.5 text-xs font-medium transition-colors',
                    active
                      ? 'border-amber-400 text-zinc-100'
                      : 'border-transparent text-zinc-400 hover:text-zinc-200',
                  )}
                >
                  <Icon className="size-3.5" aria-hidden="true" />
                  <span>{label}</span>
                </button>
              );
            })}
          </div>

          <CopyButton
            text={previewMap[activeTab].content}
            label={previewMap[activeTab].copyLabel}
            className="rounded-lg border-0 bg-transparent text-zinc-400 hover:bg-white/[0.08] hover:text-zinc-100"
          />
        </div>

        <div
          role="tabpanel"
          aria-labelledby={`${baseId}-tab-${activeTab}`}
          className="relative z-[1] bg-transparent"
        >
          <ShikiCode
            code={previewMap[activeTab].content}
            lang={activeTab === 'command' ? 'bash' : 'go'}
            className={clsx(
              'text-xs leading-relaxed',
              activeTab === 'command' &&
                '[&>pre]:whitespace-pre-wrap [&>pre]:break-words [&>pre>code]:w-full',
            )}
          />
        </div>
      </div>
    </div>
  );
}
