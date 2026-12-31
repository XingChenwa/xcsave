import {uiText} from '../../i18n';
import type {ModuleFormField, ModuleFormValue} from './types';

type Node = {name: string; path: string; children: Map<string, Node>};
export function SectionTree({
    paths,
    current,
    choose,
}: {
    paths: string[];
    current: string;
    choose: (v: string) => void;
}) {
    const tree = new Map<string, Node>();
    for (const path of paths) {
        let base = '',
            level = tree;
        for (const name of path.split('/')) {
            base = base ? base + '/' + name : name;
            if (!level.has(name)) level.set(name, {name, path: base, children: new Map()});
            level = level.get(name)!.children;
        }
    }
    const list = (nodes: Map<string, Node>): React.ReactNode =>
        Array.from(nodes.values()).map((node) => {
            const button = (
                <button
                    key={node.path}
                    type="button"
                    aria-pressed={current === node.path}
                    onClick={() => choose(node.path)}
                >
                    {node.name}
                </button>
            );
            return node.children.size ? (
                <details key={node.path} open>
                    <summary>{button}</summary>
                    <div>{list(node.children)}</div>
                </details>
            ) : (
                button
            );
        });
    return (
        <nav aria-label={uiText("分类中的分组")} className="xc-tabs xc-tree">
            <button type="button" aria-pressed={!current} onClick={() => choose('')}>
                {uiText("全部分组")}</button>
            {list(tree)}
        </nav>
    );
}

export function fieldText(field: ModuleFormField, value: ModuleFormValue) {
    if (field.control === 'multiselect' && typeof value === 'string') {
        try {
            const options = JSON.parse(value) as string[];
            return (
                options.map((v) => field.options?.find((o) => o.value === v)?.label || v).join('、') ||
                uiText('未选择')
            );
        } catch {
            return uiText("无效选项");
        }
    }
    if (typeof value === 'boolean') return value ? uiText("开启") : uiText("关闭");
    if (value == null || value === '') return uiText("空");
    return (
        field.options?.find((o) => o.value === value)?.label ||
        String(value) + (field.unit ? ' ' + field.unit : '')
    );
}
