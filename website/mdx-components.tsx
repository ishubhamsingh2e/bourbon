import defaultMdxComponents from 'fumadocs-ui/mdx';
import * as TabsComponents from 'fumadocs-ui/components/tabs';
import * as StepsComponents from 'fumadocs-ui/components/steps';
import * as FilesComponents from 'fumadocs-ui/components/files';
import type { MDXComponents } from 'mdx/types';
import { WorkspaceConfigurator } from '@/components/workspace-configurator';
import { BenchmarkExplorer } from '@/components/benchmark-explorer';
import { PlantUMLDiagram } from '@/components/plantuml-diagram';

export function getMDXComponents(components?: MDXComponents): MDXComponents {
  return {
    ...defaultMdxComponents,
    ...TabsComponents,
    ...StepsComponents,
    ...FilesComponents,
    WorkspaceConfigurator,
    BenchmarkExplorer,
    PlantUMLDiagram,
    ...components,
  };
}
