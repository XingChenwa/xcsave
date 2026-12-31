import {uiText} from '../i18n';
import {useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent} from 'react';
import {createPortal} from 'react-dom';
import {Icon, type IconName} from './Icon';
import './select.css';
import {SearchHighlight} from './SearchHighlight';

export type SelectItem = {
    value: string;
    label: string;
    detail?: string;
    meta?: string;
    number?: number;
    icon?: IconName;
    tone?: string;
    keywords?: string;
    disabled?: boolean;
};

type Props = {
    id?: string;
    className?: string;
    label: string;
    options: readonly SelectItem[];
    value?: string;
    defaultValue?: string;
    disabled?: boolean;
    required?: boolean;
    autoFocus?: boolean;
    search?: string;
    onChange: (value: string) => void;
};

function normal(text: string) {
    return text.normalize('NFKC').toLowerCase();
}

export function filterChoices(options: readonly SelectItem[], query: string) {
    const tokens = normal(query).trim().split(/\s+/).filter(Boolean);
    if (!tokens.length) return options;
    return options.filter(item => {
        const text = normal([item.number, item.label, item.detail, item.meta, item.keywords].join(' '));
        return tokens.every(token => text.includes(token));
    });
}

// Use the viewport for placement, including when the trigger is in a scrolling dialog.
export function menuPlacement(rect: Pick<DOMRect, 'left'|'width'|'top'|'bottom'>,
    viewport: {width: number; height: number}, searchable: boolean, count: number) {
    const gap = 6, edge = 12;
    const width = Math.min(Math.max(rect.width, searchable ? 318 : 180), viewport.width - 2 * edge);
    const left = Math.max(edge, Math.min(rect.left, viewport.width - width - edge));
    const below = viewport.height - rect.bottom - gap - edge;
    const above = rect.top - gap - edge;
    const cap = searchable ? 358 : 294;
    const up = below < Math.min(cap, count * 44 + (searchable ? 62 : 14)) && above > below;
    return {width, left, up, maxHeight: Math.min(cap, up ? above : below),
        offset: (up ? viewport.height - rect.top : rect.bottom) + gap};
}

function ChoiceText({item, compact = false, tokens = []}: {item: SelectItem; compact?: boolean; tokens?: string[]}) {
    return <>
        {item.number != null && <span className="xc-select-number">{String(item.number).padStart(2, '0')}</span>}
        {item.icon && <Icon name={item.icon} size={16}/>}
        {item.tone && <span className="xc-select-swatch" data-color={item.tone}/>}
        <span className="xc-select-copy">
            <span><SearchHighlight text={item.label} tokens={tokens}/></span>
            {!compact && item.detail && <small><SearchHighlight text={item.detail} tokens={tokens}/></small>}
        </span>
        {item.meta && <span className="xc-select-meta">{item.meta}</span>}
    </>;
}

export function Select({id, className = '', label, options, value, defaultValue, disabled,
    required, autoFocus, search, onChange}: Props) {
    const listId = useId();
    const trigger = useRef<HTMLButtonElement>(null);
    const panel = useRef<HTMLDivElement>(null);
    const input = useRef<HTMLInputElement>(null);
    const list = useRef<HTMLDivElement>(null);
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState(defaultValue);
    const [query, setQuery] = useState('');
    const [cursor, setCursor] = useState('');
    const current = options.find(o => o.value === (value ?? draft));
    const selected = current ?? options[0];
    const searchable = !!search || options.length >= 7;
    const visible = useMemo(() => open ? filterChoices(options, query) : [], [open, options, query]);
    const tokens = normal(query).trim().split(/\s+/).filter(Boolean);
    const enabled = visible.filter(o => !o.disabled);
    const active = enabled.find(o => o.value === cursor) ?? enabled[0];
    const activeIndex = active ? visible.indexOf(active) : -1;
    const activeId = activeIndex < 0 ? undefined : listId + '-' + activeIndex;
    const blocked = disabled || !options.length;
    const expanded = open && !blocked;

    function show(initial = '') {
        if (blocked) return;
        setQuery(initial);
        setCursor(initial ? '' : selected?.value ?? '');
        setOpen(true);
    }
    function dismiss() {
        setOpen(false);
        trigger.current?.focus({preventScroll: true});
    }
    function choose(item: SelectItem) {
        if (item.disabled || blocked) return;
        dismiss();
        if (item.value === current?.value) return;
        if (value === undefined) setDraft(item.value);
        onChange(item.value);
    }

    useLayoutEffect(() => {
        if (blocked) setOpen(false);
    }, [blocked]);

    useLayoutEffect(() => {
        const anchor = trigger.current;
        const popup = panel.current;
        if (!expanded || !popup || !anchor) return;
        const place = () => {
            const p = menuPlacement(anchor.getBoundingClientRect(),
                {width: window.innerWidth, height: window.innerHeight}, searchable, options.length);
            popup.dataset.side = p.up ? 'top' : 'bottom';
            Object.assign(popup.style, {
                left: Math.round(p.left) + 'px', width: p.width + 'px', maxHeight: p.maxHeight + 'px',
                top: p.up ? 'auto' : Math.round(p.offset) + 'px', bottom: p.up ? Math.round(p.offset) + 'px' : 'auto',
            });
        };
        const outside = (e: Event) => {
            const el = e.target as Node;
            if (!anchor.contains(el) && !popup.contains(el)) setOpen(false);
        };
        const scroll = (e: Event) => {
            if (!popup.contains(e.target as Node)) place();
        };
        place();
        // The top layer escapes clipped cards. In a modal the portal stays
        // inside its dialog so the input remains interactive.
        popup.showPopover?.();
        (input.current ?? anchor).focus({preventScroll: true});
        const observer = new ResizeObserver(place);
        observer.observe(anchor);
        document.addEventListener('pointerdown', outside, true);
        document.addEventListener('focusin', outside, true);
        window.addEventListener('resize', place);
        document.addEventListener('scroll', scroll, true);
        return () => {
            observer.disconnect();
            document.removeEventListener('pointerdown', outside, true);
            document.removeEventListener('focusin', outside, true);
            window.removeEventListener('resize', place);
            document.removeEventListener('scroll', scroll, true);
            if (popup.isConnected && popup.hidePopover && popup.matches(':popover-open')) popup.hidePopover();
        };
    }, [expanded, searchable, options.length]);

    useLayoutEffect(() => {
        if (!expanded || !list.current) return;
        const box = list.current;
        const row = box.children[activeIndex] as HTMLElement | undefined;
        if (!row) { box.scrollTop = 0; return; }
        const top = row.offsetTop;
        if (top < box.scrollTop) box.scrollTop = top;
        else if (top + row.offsetHeight > box.scrollTop + box.clientHeight)
            box.scrollTop = top + row.offsetHeight - box.clientHeight;
    }, [expanded, activeIndex, query]);

    function keydown(e: KeyboardEvent) {
        if (e.nativeEvent.isComposing || e.keyCode === 229) { e.stopPropagation(); return; }
        if (!expanded) {
            if (['ArrowDown', 'ArrowUp', 'Enter', ' ', 'F4'].includes(e.key)) {
                e.preventDefault();
                e.stopPropagation();
                show();
            } else if (searchable && e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
                e.preventDefault();
                show(e.key);
            }
            return;
        }
        e.stopPropagation();
        if (e.key === 'Tab') { dismiss(); return; }
        if (e.key === 'Escape') { e.preventDefault(); dismiss(); return; }
        if (e.key === 'Enter' || (!searchable && e.key === ' ')) {
            e.preventDefault();
            if (active) choose(active);
            return;
        }
        const i = enabled.indexOf(active);
        const length = enabled.length;
        if (!length) return;
        const jumps: Record<string, number> = {
            ArrowDown: (i + 1) % length, ArrowUp: (i - 1 + length) % length,
            PageDown: Math.min(length - 1, i + 5), PageUp: Math.max(0, i - 5),
            Home: 0, End: length - 1,
        };
        if (searchable && query && (e.key === 'Home' || e.key === 'End')) return;
        if (Object.prototype.hasOwnProperty.call(jumps, e.key)) {
            e.preventDefault();
            setCursor(enabled[jumps[e.key]].value);
        } else if (!searchable && e.key.length === 1) {
            const next = [...enabled.slice(i + 1), ...enabled.slice(0, i + 1)]
                .find(o => normal(o.label).startsWith(normal(e.key)));
            if (next) setCursor(next.value);
        }
    }

    return <>
        <button type="button" ref={trigger} id={id} value={selected?.value} role="combobox"
            className={`xc-select ${className}`} autoFocus={autoFocus} disabled={blocked}
            aria-label={label} aria-description={search || undefined} aria-haspopup="listbox" aria-expanded={expanded} aria-required={required}
            aria-controls={expanded ? listId : undefined} aria-activedescendant={expanded && !searchable ? activeId : undefined}
            title={selected ? [selected.label, selected.detail, selected.meta].filter(Boolean).join(' · ') : label}
            onClick={() => expanded ? dismiss() : show()} onKeyDown={keydown}>
            {selected ? <ChoiceText item={selected} compact/> : <span className="xc-select-copy">{uiText("暂无选项")}</span>}
            <Icon name="chevron-down" className="xc-select-arrow" size={15}/>
        </button>
        {expanded && createPortal(
            <div className="xc-select-popup" ref={panel} popover="manual" onKeyDown={keydown}
                onClick={e => e.stopPropagation()}>
                {searchable && <div className="xc-select-find">
                    <Icon name="search" size={16}/>
                    <input type="search" ref={input} role="combobox" aria-expanded="true" aria-autocomplete="list"
                        aria-label={uiText("搜索") + label} aria-controls={listId} aria-activedescendant={activeId}
                        placeholder={search || uiText("搜索") + label} value={query} autoComplete="off"
                        onChange={e => { setQuery(e.target.value); setCursor(''); }}/>
                    {query && <button type="button" aria-label={uiText("清空搜索")} tabIndex={-1}
                        onMouseDown={e => e.preventDefault()} onClick={() => { setQuery(''); setCursor(selected?.value); input.current?.focus(); }}>
                        <Icon name="x" size={13}/>
                    </button>}
                    <span aria-live="polite">{visible.length} {uiText("项")}</span>
                </div>}
                <div className="xc-select-list" id={listId} ref={list} role="listbox" aria-label={label}>
                    {visible.map((item, index) => (
                        <div role="option" id={listId + '-' + index} key={item.value}
                            className="xc-select-row" aria-selected={item === selected}
                            aria-disabled={item.disabled || undefined} data-active={item === active}
                            title={[item.label, item.detail, item.meta].filter(Boolean).join(' · ')}
                            onMouseDown={e => e.preventDefault()}
                            onClick={() => choose(item)}>
                            <ChoiceText item={item} tokens={tokens}/>
                            <span className="xc-select-tick">{item === selected && <Icon name="check" size={16}/>}</span>
                        </div>
                    ))}
                </div>
                {!visible.length && <div className="xc-select-empty" role="status">{uiText("没有匹配项")}</div>}
            </div>,
            trigger.current?.closest('dialog[open]') ?? document.body,
        )}
    </>;
}
