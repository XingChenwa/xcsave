import {uiText} from '../i18n';
import {useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent} from 'react';
import {Icon, type IconName} from './Icon';
import './search-motion.css';
import {SearchHighlight} from './SearchHighlight';

export type SearchEntry = {
    id: string;
    group: string;
    title: string;
    subtitle?: string;
    icon: IconName;
    keywords?: string[];
    disabled?: boolean;
    run: () => void | Promise<void>;
};

const groupOrder = () => [uiText("命令"), uiText("游戏"), uiText("模块"), uiText("当前存档槽"), uiText("编辑分类"), uiText("最近打开"), uiText("PS5 备份")];
const EMPTY_LIMITS: Record<string, number> = {
    命令: 8,
    游戏: 3, 模块: 3,
    当前存档槽: 4,
    编辑分类: 0,
    最近打开: 4,
    'PS5 备份': 4,
};
const QUERY_LIMITS: Record<string, number> = {
    命令: 8,
    游戏: 8, 模块: 6,
    当前存档槽: 14,
    编辑分类: 8,
    最近打开: 8,
    'PS5 备份': 8,
};

function searchTokens(query: string): string[] {
    return query.trim().toLowerCase().split(/\s+/).filter(Boolean);
}

function entryMatches(entry: SearchEntry, tokens: string[]): boolean {
    if (tokens.length === 0) return true;
    const haystack = [
        entry.group,
        entry.title,
        entry.subtitle || '',
        ...(entry.keywords || []),
    ].join(' ').toLowerCase();
    return tokens.every((token) => haystack.includes(token));
}

/**
 * Ctrl/Cmd+K command palette. It searches local navigation commands, game
 * modules, current save slots/sections, recent files and PS5 backups — no
 * network or save-byte access happens here.
 */
export function GlobalSearch({
    open,
    entries,
    onClose,
}: {
    open: boolean;
    entries: SearchEntry[];
    onClose: () => void;
}) {
    const overlay = useRef<HTMLDivElement>(null);
    const [present, setPresent] = useState(open);
    // Keep only the closing frame mounted. Inert immediately releases the
    // keyboard, even if a command opens a new dialog during the fade.
    useLayoutEffect(() => {
        if (open) {
            setPresent(true);
            return;
        }
        const leaving = overlay.current?.getAnimations() ?? [];
        if (!leaving.length) {
            setPresent(false);
            return;
        }
        let current = true;
        void Promise.allSettled(leaving.map(a => a.finished)).then(() => {
            if (current) setPresent(false);
        });
        return () => { current = false; };
    }, [open]);

    const [query, setQuery] = useState('');
    const [activeIndex, setActiveIndex] = useState(0);
    const inputRef = useRef<HTMLInputElement>(null);
    const resultsRef = useRef<HTMLDivElement>(null);
    const previousFocus = useRef<HTMLElement | null>(null);

    const tokens = useMemo(() => searchTokens(query), [query]);

    const groups = useMemo(() => {
        const filtered = entries.filter((entry) => entryMatches(entry, tokens));
        const byGroup = new Map<string, SearchEntry[]>();
        for (const entry of filtered) {
            const list = byGroup.get(entry.group) || [];
            list.push(entry);
            byGroup.set(entry.group, list);
        }
        const order = [
            ...groupOrder(),
            ...Array.from(byGroup.keys()).filter((group) => !groupOrder().includes(group)),
        ];
        const empty = tokens.length === 0;
        const result: Array<{group: string; entries: SearchEntry[]}> = [];
        for (const group of order) {
            const items = byGroup.get(group);
            if (!items || items.length === 0) continue;
            const limit = empty
                ? (EMPTY_LIMITS[group] ?? 6)
                : (QUERY_LIMITS[group] ?? 8);
            if (limit <= 0) continue;
            result.push({group, entries: items.slice(0, limit)});
        }
        return result;
    }, [entries, tokens]);

    const selectable = useMemo(
        () => groups.flatMap((group) => group.entries).filter((entry) => !entry.disabled),
        [groups],
    );
    const safeActive = selectable.length === 0
        ? -1
        : Math.max(0, Math.min(activeIndex, selectable.length - 1));
    const activeEntry = safeActive >= 0 ? selectable[safeActive] : undefined;

    useEffect(() => {
        if (!open) return;
        previousFocus.current = document.activeElement instanceof HTMLElement
            ? document.activeElement
            : null;
        setQuery('');
        setActiveIndex(0);
        const frame = window.requestAnimationFrame(() => inputRef.current?.focus());
        return () => {
            window.cancelAnimationFrame(frame);
            previousFocus.current?.focus?.();
        };
    }, [open]);

    useEffect(() => {
        if (!open || !activeEntry) return;
        const node = document.getElementById(`search-option-${activeEntry.id}`);
        const box = resultsRef.current;
        if (!node || !box) return;
        const nodeRect = node.getBoundingClientRect();
        const boxRect = box.getBoundingClientRect();
        if (nodeRect.top < boxRect.top) box.scrollTop -= boxRect.top - nodeRect.top;
        else if (nodeRect.bottom > boxRect.bottom) box.scrollTop += nodeRect.bottom - boxRect.bottom;
    }, [activeEntry, open]);

    if (!open && !present) return null;

    const choose = (entry: SearchEntry) => {
        if (entry.disabled) return;
        onClose();
        // Let the dialog unmount before actions that open a native picker.
        window.setTimeout(() => {
            void Promise.resolve(entry.run()).catch(() => {
                // Actions report their own errors through the app toast.
            });
        }, 0);
    };

    const move = (delta: number) => {
        if (selectable.length === 0) return;
        setActiveIndex((previous) => {
            const current = Math.max(0, Math.min(previous, selectable.length - 1));
            return (current + delta + selectable.length) % selectable.length;
        });
    };

    const onKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
        if (event.nativeEvent.isComposing) return;
        if (event.key === 'ArrowDown') {
            event.preventDefault();
            move(1);
            return;
        }
        if (event.key === 'ArrowUp') {
            event.preventDefault();
            move(-1);
            return;
        }
        if (event.key === 'Enter') {
            event.preventDefault();
            if (activeEntry) choose(activeEntry);
            return;
        }
        if (event.key === 'Escape') {
            event.preventDefault();
            event.stopPropagation();
            onClose();
            return;
        }
        if (event.key === 'Tab') {
            event.preventDefault();
            inputRef.current?.focus();
        }
    };

    return (
        <div
            ref={overlay}
            className="search-overlay"
            data-state={open ? 'open' : 'closing'}
            inert={!open}
            role="presentation"
            onMouseDown={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <section
                className="search-dialog"
                role="dialog"
                aria-modal="true"
                aria-label={uiText("全局搜索")}
                onKeyDown={onKeyDown}
            >
                <div className="search-field">
                    <Icon name="search" size={18}/>
                    <input
                        ref={inputRef}
                        type="text"
                        value={query}
                        role="combobox"
                        aria-expanded="true"
                        aria-controls="global-search-results"
                        aria-activedescendant={activeEntry ? `search-option-${activeEntry.id}` : undefined}
                        aria-autocomplete="list"
                        placeholder={uiText("搜索游戏、存档或命令…")}
                        aria-label={uiText("搜索游戏、存档或命令")}
                        lang="zh-CN"
                        spellCheck={false}
                        autoComplete="off"
                        autoCorrect="off"
                        autoCapitalize="off"
                        onChange={(event) => {
                            setQuery(event.target.value);
                            setActiveIndex(0);
                        }}
                    />
                    {query && (
                        <button
                            type="button"
                            className="search-clear"
                            aria-label={uiText("清空搜索")}
                            title={uiText("清空搜索")}
                            onClick={() => {
                                setQuery('');
                                setActiveIndex(0);
                                inputRef.current?.focus();
                            }}
                        >
                            <Icon name="x" size={14}/>
                        </button>
                    )}
                    <kbd>Esc</kbd>
                </div>

                <div ref={resultsRef} className="search-results" id="global-search-results" role="listbox" aria-label={uiText("搜索结果")}>
                    {groups.length === 0 ? (
                        <div className="search-empty">
                            <strong>{uiText("没有找到匹配项")}</strong>
                            {uiText("试试搜索游戏名、存档槽位、命令（如 设置 / 打开存档）或当前存档的分类。")}</div>
                    ) : (
                        groups.map((group) => (
                            <div className="search-group" key={group.group}>
                                <div className="search-group-label">{group.group}</div>
                                {group.entries.map((entry) => {
                                    const active = entry === activeEntry;
                                    const content = (
                                        <>
                                            <span className="search-item-icon" aria-hidden="true">
                                                <Icon name={entry.icon} size={16}/>
                                            </span>
                                            <span className="search-item-copy">
                                                <span className="search-item-title">
                                                    <SearchHighlight text={entry.title} tokens={tokens}/>
                                                </span>
                                                {entry.subtitle && (
                                                    <span className="search-item-sub">
                                                        <SearchHighlight text={entry.subtitle} tokens={tokens}/>
                                                    </span>
                                                )}
                                            </span>
                                            {active && !entry.disabled && (
                                                <span className="search-item-enter" aria-hidden="true">Enter</span>
                                            )}
                                        </>
                                    );
                                    if (entry.disabled) {
                                        return (
                                            <div
                                                className="search-item is-disabled"
                                                key={entry.id}
                                                role="option"
                                                aria-disabled="true"
                                                aria-selected="false"
                                            >
                                                {content}
                                            </div>
                                        );
                                    }
                                    const index = selectable.indexOf(entry);
                                    return (
                                        <button
                                            type="button"
                                            id={`search-option-${entry.id}`}
                                            className={`search-item${active ? ' is-active' : ''}`}
                                            key={entry.id}
                                            role="option"
                                            aria-selected={active}
                                            onMouseMove={() => {
                                                if (index >= 0 && index !== safeActive) setActiveIndex(index);
                                            }}
                                            onMouseDown={(event) => event.preventDefault()}
                                            onClick={() => choose(entry)}
                                        >
                                            {content}
                                        </button>
                                    );
                                })}
                            </div>
                        ))
                    )}
                </div>

                <footer className="search-footer">
                    <div className="search-footer-hints">
                        <span><kbd>↑</kbd><kbd>↓</kbd> {uiText("选择")}</span>
                        <span><kbd>Enter</kbd> {uiText("打开")}</span>
                        <span><kbd>Esc</kbd> {uiText("关闭")}</span>
                    </div>
                    {selectable.length > 0 && (
                        <span>{selectable.length} {uiText("项结果")}</span>
                    )}
                </footer>
            </section>
        </div>
    );
}
