import {language, uiText} from '../i18n';
import type {L10n} from '../types';

export function tx(value: L10n, fallback = ''): string {
    if (typeof value === 'string') return value;
    if (value) return language === 'en' ? value.en || value.zh || fallback : value.zh || value.en || fallback;
    return fallback;
}

export function prettySize(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes < 1048576) return `${(bytes / 1024).toFixed(1)} KB`;
    return `${(bytes / 1048576).toFixed(2)} MB`;
}

export function prettyDuration(seconds: number): string {
    if (!Number.isFinite(seconds) || seconds <= 0) return '';
    if (seconds < 60) return `${Math.max(1, Math.ceil(seconds))}${uiText(" 秒")}`;
    const totalMinutes = Math.floor(seconds / 60);
    const remainingSeconds = Math.round(seconds % 60);
    if (totalMinutes < 60) {
        return remainingSeconds > 0
            ? `${totalMinutes}${uiText(" 分 ")}${remainingSeconds}${uiText(" 秒")}`
            : `${totalMinutes}${uiText(" 分钟")}`;
    }
    const hours = Math.floor(totalMinutes / 60);
    const minutes = totalMinutes % 60;
    return minutes > 0 ? `${hours}${uiText(" 小时 ")}${minutes}${uiText(" 分")}` : `${hours}${uiText(" 小时")}`;
}

export function relativeTime(timestamp: number): string {
    const diff = Math.max(0, Date.now() - timestamp);
    const minute = 60_000;
    const hour = 60 * minute;
    const day = 24 * hour;
    if (diff < minute) return uiText("刚刚");
    if (diff < hour) return `${Math.floor(diff / minute)}${uiText(" 分钟前")}`;
    if (diff < day) return `${Math.floor(diff / hour)}${uiText(" 小时前")}`;
    if (diff < 2 * day) return uiText("昨天");
    if (diff < 30 * day) return `${Math.floor(diff / day)}${uiText(" 天前")}`;
    const date = new Date(timestamp);
    return `${date.getMonth() + 1}${uiText(" 月 ")}${date.getDate()}${uiText(" 日")}`;
}

export function formatDateTime(timestamp: number): string {
    if (!Number.isFinite(timestamp) || timestamp <= 0) return '—';
    const date = new Date(timestamp < 10_000_000_000 ? timestamp * 1000 : timestamp);
    if (Number.isNaN(date.getTime())) return '—';
    const pad = (value: number) => String(value).padStart(2, '0');
    return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function fileLeaf(path: string): string {
    const parts = path.split(/[\\/]/);
    return parts[parts.length - 1] || path;
}

/** True for the local/imported.zip pack produced by the PS5 download flow. */
export function isImportedPS5Pack(path: string | null | undefined): boolean {
    if (!path) return false;
    const parts = path.replace(/\\/g, '/').split('/').filter(Boolean);
    return parts.length >= 2 &&
        parts[parts.length - 1].toLowerCase() === 'imported.zip' &&
        parts[parts.length - 2].toLowerCase() === 'local';
}

export function cleanError(cause: unknown): string {
    const message = String(cause).trim().replace(/^(?:(?:Runtime)?Error:\s*)+/, '').trim();
    if (language !== 'en') return message;
    const [prefix, ...details] = message.split('：');
    if (!['无法读取备份目录设置', '备份目录不存在，请检查磁盘连接或重新选择目录', '无法读取备份，请检查目录权限和备份文件', '备份目录设置已损坏，请在设置中重新选择目录或恢复默认',
        '模块入口不可用', '此模块使用 Windows 入口，请选择 macOS 版本', '模块入口需要是具有执行权限的 macOS 程序或脚本',
        '无法识别 macOS 更新包，请检查下载版本', '此模块入口不兼容 macOS arm64，请安装对应架构的程序或可执行脚本',
        '此模块入口不兼容 macOS amd64，请安装对应架构的程序或可执行脚本'].includes(prefix)) return message;
    return [uiText(prefix), ...details].join(': ');
}

/** The native dialogs report a dismissed dialog as "cancelled". */
export function isCancelled(message: string): boolean {
    return /\bcancell?ed\b|取消/i.test(message);
}

export function clampValue(value: number, lo: number, hi: number): number {
    if (Number.isNaN(value)) return lo;
    return Math.max(lo, Math.min(hi, value));
}

export function fmtNum(value: unknown): string {
    if (typeof value === 'number') {
        if (Number.isInteger(value)) return String(value);
        return Number(value.toFixed(2)).toString();
    }
    return String(value ?? '');
}

export function cx(...values: Array<string | false | null | undefined>): string {
    return values.filter(Boolean).join(' ');
}


// Discovery and saved manifests retain the original eight-digit firmware code.
export function systemVersion(version?: string, firmware?: string): string {
    const value = (version || firmware || '').trim();
    return /^\d{8}$/.test(value) ? value.slice(0, 2)+'.'+value.slice(2, 4) : value;
}
