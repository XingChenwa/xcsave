export function lanIssue(error: string): 'read-timeout'|'timeout'|'unreachable'|'permission'|undefined {
    if(/\bread tcp[46]?\b[^\n]*(?:i\/o timeout|timed out)/i.test(error))return 'read-timeout';
    if(/\b(?:read|write|dial) (?:tcp|udp)[46]?\b[^\n]*(?:i\/o timeout|timed out)|ETIMEDOUT/i.test(error))return 'timeout';
    if(/no route to host|network is unreachable|host is (?:down|unreachable)|EHOSTUNREACH|ENETUNREACH|WSAEHOSTUNREACH|WSAENETUNREACH|\b(?:10051|10065)\b|无法访问目标主机|无法访问网络|没有到主机的路由/i.test(error))return 'unreachable';
    if(/权限.*套接字|socket.*forbidden|EACCES|EPERM|permission denied/i.test(error))return 'permission';
    return undefined;
}

export function isLANConnectionError(error: string) {return lanIssue(error)!==undefined;}
