import {uiText} from '../i18n';
import {editingText, hasShortcutModifier, isMac, shortcutKey} from '../lib/platform';
import {useEffect, useMemo, useRef, useState} from 'react';
import type {GroupDef, SectionDef} from '../types';
import {cx} from '../lib/format';
import {Icon, groupIcon, sectionIcon} from './Icon';

type ResolvedGroup = {
    id: string;
    zh: string;
    en: string;
    items: SectionDef[];
};

/**
 * Grouped category navigation with collapsible groups, a quick filter
 * (Ctrl+K) and an active-section highlight. Groups that the engine returns
 * without a home are collected under "其他" so nothing disappears.
 */
export function Sidebar({
    groups,
    sections,
    pendingSections = [],
    activeId,
    gameLabel,
    moduleEditor = false,
    onSelect,
}: {
    groups: GroupDef[];
    sections: SectionDef[];
    pendingSections?: SectionDef[];
    activeId: string;
    gameLabel?: string;
    moduleEditor?: boolean;
    onSelect: (id: string) => void;
}) {
    const [filter, setFilter] = useState('');
    const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
    const inputRef = useRef<HTMLInputElement>(null);
    const activeRef = useRef<HTMLButtonElement>(null);

    const resolved = useMemo<ResolvedGroup[]>(() => {
        const byId = new Map(sections.map((section) => [section.id, section]));
        const used = new Set<string>();
        const out: ResolvedGroup[] = [];
        for (const group of groups) {
            const items: SectionDef[] = [];
            for (const id of group.sections || []) {
                const section = byId.get(id);
                if (section && !used.has(id)) {
                    items.push(section);
                    used.add(id);
                }
            }
            if (items.length > 0) out.push({id: group.id, zh: group.zh, en: group.en, items});
        }
        const leftovers = sections.filter((section) => !used.has(section.id));
        if (leftovers.length > 0) {
            out.push({id: 'other', zh: uiText("其他"), en: 'Other', items: leftovers});
        }
        return out;
    }, [groups, sections]);

    const activeGroupId = useMemo(
        () => resolved.find((group) => group.items.some((section) => section.id === activeId))?.id,
        [activeId, resolved],
    );

    // Always reveal the group of a newly selected section.
    useEffect(() => {
        if (!activeGroupId) return;
        setCollapsed((prev) => {
            if (!prev.has(activeGroupId)) return prev;
            const next = new Set(prev);
            next.delete(activeGroupId);
            return next;
        });
    }, [activeGroupId]);

    useEffect(() => {
        activeRef.current?.scrollIntoView({block: 'nearest'});
    }, [activeId, filter, collapsed]);

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.defaultPrevented || event.isComposing || !hasShortcutModifier(event) || event.shiftKey) return;
            if (isMac && editingText(event.target)) return;
            if (event.key.toLowerCase() !== 'k') return;
            if (!inputRef.current?.getClientRects().length) return;
            if (!inputRef.current.closest('dialog[open]') && document.querySelector('dialog[open], [aria-modal="true"]')) return;
            event.preventDefault();
            inputRef.current?.focus();
            inputRef.current?.select();
        };
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, []);

    const needle = filter.trim().toLowerCase();
    const visibleGroups = useMemo(() => {
        if (!needle) return resolved;
        return resolved
            .map((group) => {
                const groupMatches = `${group.zh} ${group.en} ${group.id}`.toLowerCase().includes(needle);
                const items = groupMatches
                    ? group.items
                    : group.items.filter((section) =>
                        `${section.zh} ${section.en} ${section.id}`.toLowerCase().includes(needle),
                    );
                return {...group, items};
            })
            .filter((group) => group.items.length > 0);
    }, [needle, resolved]);

    const toggleGroup = (id: string) => {
        setCollapsed((prev) => {
            const next = new Set(prev);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    };

    return (
        <aside className="sidebar" aria-label={uiText("编辑分类导航")}>
            <div className="sidebar-head">
                <div className="sidebar-title-row">
                    {gameLabel ? (
                        <span className="sidebar-game-pill">{gameLabel}</span>
                    ) : (
                        <span className="sidebar-title">{uiText("编辑分类")}</span>
                    )}
                    <span className="sidebar-count">{sections.length} {uiText("个分类")}</span>
                </div>
                <div className="sidebar-search">
                    <Icon name="search" size={15} className="sidebar-search-icon"/>
                    <input
                        ref={inputRef}
                        type="text"
                        value={filter}
                        placeholder={uiText("筛选分类…")}
                        aria-label={uiText("筛选编辑分类")}
                        onChange={(event) => setFilter(event.target.value)}
                        onKeyDown={(event) => {
                            if (event.key !== 'Escape') return;
                            if (filter) setFilter('');
                            else inputRef.current?.blur();
                        }}
                    />
                    {filter ? (
                        <button
                            type="button"
                            className="field-clear"
                            aria-label={uiText("清除分类筛选")}
                            title={uiText("清除分类筛选")}
                            onClick={() => {
                                setFilter('');
                                inputRef.current?.focus();
                            }}
                        >
                            <Icon name="x" size={13}/>
                        </button>
                    ) : (
                        <kbd className="search-kbd">{shortcutKey} K</kbd>
                    )}
                </div>
            </div>

            <div className="sidebar-scroll">
                {visibleGroups.length === 0 ? (
                    <div className="sidebar-empty">
                        <Icon name="search" size={20}/>
                        <p>{uiText("没有匹配「")} {filter.trim()}{uiText("」的分类")}</p>
                        <button type="button" className="btn ghost sm" onClick={() => setFilter('')}>
                            {uiText("清除筛选")}</button>
                    </div>
                ) : (
                    visibleGroups.map((group) => {
                        const open = Boolean(needle) || !collapsed.has(group.id);
                        const icon = groupIcon(group.id);
                        return (
                            <section className="nav-group" key={group.id}>
                                <button
                                    type="button"
                                    className="nav-group-head"
                                    aria-expanded={open}
                                    onClick={() => toggleGroup(group.id)}
                                >
                                    <span className="nav-group-icon" aria-hidden="true">
                                        <Icon name={icon} size={15}/>
                                    </span>
                                    <span className="nav-group-label">{group.zh}</span>
                                    <span className="nav-group-count">{group.items.length}</span>
                                    <Icon
                                        name="chevron-down"
                                        size={14}
                                        className={cx('nav-group-caret', !open && 'is-collapsed')}
                                    />
                                </button>
                                {open && (
                                    <div className="nav-group-items">
                                        {group.items.map((section) => {
                                            const active = section.id === activeId;
                                            return (
                                                <button
                                                    type="button"
                                                    key={section.id}
                                                    ref={active ? activeRef : undefined}
                                                    className={cx('nav-item', active && 'is-active')}
                                                    aria-current={active ? 'page' : undefined}
                                                    title={`${section.zh} · ${section.en}`}
                                                    onClick={() => onSelect(section.id)}
                                                >
                                                    <span className="nav-item-icon" aria-hidden="true">
                                                        <Icon name={sectionIcon(section.icon)} size={17}/>
                                                    </span>
                                                    <span className="nav-item-label">{section.zh}</span>
                                                </button>
                                            );
                                        })}
                                    </div>
                                )}
                            </section>
                        );
                    })
                )}
            </div>

            {pendingSections.length > 0 && (
                <details className="sidebar-pending" title={uiText("以下分类仍由过渡引擎提供视图")}>
                    <summary>
                        <span>{uiText("待迁移分类")}</span>
                        <span className="badge muted">{pendingSections.length}</span>
                    </summary>
                    <div className="sidebar-pending-list">
                        {pendingSections.map((section) => (
                            <span key={section.id} className="pending-chip" title={section.en}>
                                {section.zh}
                            </span>
                        ))}
                    </div>
                </details>
            )}

            <div className="sidebar-foot">
                <span className="sidebar-foot-icon" aria-hidden="true">
                    <Icon name="shield" size={18}/>
                </span>
                <div>
                    <strong>{moduleEditor ? uiText("模块编辑") : uiText("本地离线处理")}</strong>
                    <span>{moduleEditor ? uiText("保存后由模块写入") : uiText("修改只在导出时写出")}</span>
                </div>
            </div>
        </aside>
    );
}
