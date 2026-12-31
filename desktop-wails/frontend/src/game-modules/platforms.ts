import {uiText} from '../i18n';
import type {PlatformDef, PlatformId} from './types';

export const PLATFORMS: PlatformDef[] = [
    {id: 'ps5', get label() { return uiText("PS5区"); }, shortLabel: 'PS5', get description() { return uiText("PS5 配对、读取、下载与传回已接入"); }},
    {id: 'xbox', get label() { return uiText("Xbox区"); }, shortLabel: 'Xbox', get description() { return uiText("Xbox 模块与设备服务预留"); }},
    {id: 'pc', get label() { return uiText("PC区"); }, shortLabel: 'PC', get description() { return uiText("本地存档备份、替换与模块副本"); }},
];

export function platformById(id: PlatformId): PlatformDef | undefined {
    return PLATFORMS.find((platform) => platform.id === id);
}

export function platformLabel(id: PlatformId): string {
    return platformById(id)?.label || id;
}

export function platformShortLabel(id: PlatformId): string {
    return platformById(id)?.shortLabel || id.toUpperCase();
}
