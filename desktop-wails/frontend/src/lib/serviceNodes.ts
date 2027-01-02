import type {ServiceNodeID, ServiceNodeProbe, ServiceNodeReport} from '../types';

export type SelectableNodeID = Exclude<ServiceNodeID, 'auto'>;
export const SELECTABLE_NODE_IDS: readonly SelectableNodeID[] = ['official', 'edgeone'];

export function isSelectableNodeID(value: unknown): value is SelectableNodeID {
    return value === 'official' || value === 'edgeone';
}

export const nodeMetadata: Record<SelectableNodeID, {title: string; endpoint: string; description: string}> = {
    official: {
        title: '节点 1',
        endpoint: 'api.xcsave.fun/v2',
        description: '原官方入口，保留官网备用',
    },
    edgeone: {
        title: '节点 2',
        endpoint: 'savecdn.uuze.cn/v3',
        description: '节点 2',
    },
};

export function serviceNodeTitle(id: string): string {
    return isSelectableNodeID(id) ? nodeMetadata[id].title : '自动';
}

export function serviceNodeEndpoint(id: SelectableNodeID): string {
    return nodeMetadata[id].endpoint;
}

export function serviceNodeDescription(id: SelectableNodeID): string {
    return nodeMetadata[id].description;
}

// Preselect the last valid choice, otherwise the fastest measured node. Nothing
// is preselected while both nodes are unreachable.
export function initialNodeChoice(report: ServiceNodeReport | null | undefined): SelectableNodeID | '' {
    if (!report) return '';
    const available = new Map(report.nodes.map(node => [node.id, node.available]));
    if (isSelectableNodeID(report.selected) && available.get(report.selected)) return report.selected;
    if (isSelectableNodeID(report.fastest) && available.get(report.fastest)) return report.fastest;
    const first = report.nodes.find(node => isSelectableNodeID(node.id) && node.available);
    return first && isSelectableNodeID(first.id) ? first.id : '';
}

export function probeErrorLabel(probe: ServiceNodeProbe | null | undefined): string {
    if (!probe) return '';
    switch (probe.error) {
        case 'dns_failed':
            return 'DNS 解析失败';
        case 'timeout':
            return '连接超时';
        case 'tls_failed':
            return '安全连接失败';
        case 'http_error':
            return probe.statusCode ? `HTTP ${probe.statusCode}` : '节点响应异常';
        case 'invalid_response':
            return '节点响应异常';
        default:
            return '连接失败';
    }
}

export function probeAddress(probe: ServiceNodeProbe | null | undefined): string {
    if (!probe) return '';
    if (probe.ip) return probe.ip;
    return probe.ips?.[0] || '';
}
