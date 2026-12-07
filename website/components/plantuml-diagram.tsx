import { withBasePath } from '@/lib/base-path';

interface PlantUMLDiagramProps {
  hash: string;
}

export function PlantUMLDiagram({ hash }: PlantUMLDiagramProps) {
  return (
    <div className="not-prose my-6 flex justify-center overflow-x-auto py-2">
      <img
        src={withBasePath(`/diagrams/${hash}-light.svg`)}
        alt="Bourbon architecture diagram"
        className="h-auto max-w-full dark:hidden"
      />
      <img
        src={withBasePath(`/diagrams/${hash}-dark.svg`)}
        alt="Bourbon architecture diagram"
        className="hidden h-auto max-w-full dark:block"
      />
    </div>
  );
}
