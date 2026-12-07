import crypto from 'node:crypto';

function visit(node, cb) {
  if (!node || typeof node !== 'object') return;
  if (Array.isArray(node.children)) {
    node.children.forEach((child, idx) => {
      cb(child, idx, node);
      visit(child, cb);
    });
  }
}

export function remarkPlantUML() {
  return (tree) => {
    visit(tree, (node, index, parent) => {
      if (
        node?.type === 'code' &&
        (node.lang === 'plantuml' || node.lang === 'puml') &&
        parent &&
        Array.isArray(parent.children)
      ) {
        const trimmed = String(node.value || '').trim();
        const hash = crypto.createHash('sha256').update(trimmed).digest('hex').slice(0, 12);
        parent.children[index] = {
          type: 'mdxJsxFlowElement',
          name: 'PlantUMLDiagram',
          attributes: [
            { type: 'mdxJsxAttribute', name: 'hash', value: hash },
          ],
          children: [],
        };
      }
    });
  };
}
