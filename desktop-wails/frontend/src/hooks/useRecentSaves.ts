import {uiText} from '../i18n';
import {useCallback, useEffect, useState} from 'react';
import type {OpenResult, RawWorkspaceManifest, ExternalModuleInfo} from '../types';
import {defaultModule, moduleById, moduleShortName} from '../game-modules';
import {slotDisplayNameForModule, slotLabelForModule, slotProgressText} from '../lib/slots';

const STORAGE_KEY = 'fun.xcsave.recentSaves.v1';
const MAX_RECENT = 8;

function multiSlotLabel(gameId?: string): string {
    return moduleById(gameId) ? `${moduleShortName(gameId)}${uiText(" 存档包")}` : uiText("多槽位存档包");
}

export type RecentSave = {
    path: string;
    name: string;
    format?: string;
    openedAt: number;
    slotCount: number;
    sectionCount: number;
    primaryLabel: string;
    primaryProgress: string;
    gameId: string;
    editorName?: string;
};

function readRecent(): RecentSave[] {
    try {
        const raw = window.localStorage.getItem(STORAGE_KEY);
        if (!raw) return [];
        const value = JSON.parse(raw) as unknown;
        if (!Array.isArray(value)) return [];
        return value.filter((item): item is RecentSave => (
            Boolean(item) &&
            typeof item === 'object' &&
            typeof (item as RecentSave).path === 'string' &&
            typeof (item as RecentSave).name === 'string'
        )).slice(0, MAX_RECENT).map((item) => {
            if (item.slotCount > 1) {
                return {...item, primaryLabel: multiSlotLabel(item.gameId)};
            }
            const module = moduleById(item.gameId) || defaultModule();
            const label = slotLabelForModule(module, item.primaryLabel);
            return label && label !== item.primaryLabel ? {...item, primaryLabel: label} : item;
        });
    } catch {
        return [];
    }
}

/**
 * Tiny local recent-files list. It stores only paths and summary metadata, not
 * save bytes; an entry is resolved through Desktop.OpenPath when reopened.
 */
export function useRecentSaves() {
    const [recent, setRecent] = useState<RecentSave[]>(readRecent);

    useEffect(() => {
        try {
            window.localStorage.setItem(STORAGE_KEY, JSON.stringify(recent));
        } catch {
            // Recent files are a convenience; a restricted WebView may not persist them.
        }
    }, [recent]);

    const add = useCallback((opened: OpenResult, gameId = defaultModule().id) => {
        if (!opened.path) return;
        const module = moduleById(gameId) || defaultModule();
        const firstSlot = opened.slots[0];
        const multiSlot = opened.slots.length > 1;
        const entry: RecentSave = {
            path: opened.path,
            name: opened.name || opened.path,
            format: opened.format,
            openedAt: Date.now(),
            slotCount: opened.slots.length,
            sectionCount: opened.sections.length,
            primaryLabel: multiSlot
                ? multiSlotLabel(gameId)
                : slotDisplayNameForModule(module, firstSlot) || firstSlot?.label || firstSlot?.name || firstSlot?.file || opened.name,
            primaryProgress: slotProgressText(firstSlot?.progress),
            gameId,
        };
        setRecent((previous) => [
            entry,
            ...previous.filter((item) => item.path !== entry.path),
        ].slice(0, MAX_RECENT));
    }, []);

    const remove = useCallback((path: string) => {
        setRecent((previous) => previous.filter((item) => item.path !== path));
    }, []);

    const addWorkspace = useCallback((ws: RawWorkspaceManifest, editor: ExternalModuleInfo) => {
        const entry: RecentSave = {
            path: ws.packPath, gameId: editor.id, editorName: editor.name,
            name: ws.ownerName || ws.owner || 'PS5', format: 'PS5',
            primaryLabel: ws.titles.map(t => t.name || t.titleId).join('、') || editor.name,
            primaryProgress: ws.hostName || 'PS5', openedAt: Date.now(),
            slotCount: 0, sectionCount: 0,
        };
        setRecent(previous => [entry, ...previous.filter(item => item.path !== entry.path)].slice(0, MAX_RECENT));
    }, []);

    return {recent, add, addWorkspace, remove};
}
