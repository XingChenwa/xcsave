import {uiText} from '../../i18n';
import {copyText} from '../../lib/clipboard';
import {useEffect, useLayoutEffect, useRef, useState, type ReactNode} from 'react';
import {createPortal} from 'react-dom';
import {Icon} from '../../components/Icon';

export function Panel({
    title,
    sub,
    children,
    close,
    wide = false,
    busy = false,
    suspended = false,
}: {
    title: string;
    sub?: string;
    children: ReactNode;
    close: () => void;
    wide?: boolean;
    busy?: boolean;
    suspended?: boolean;
}) {
    const el = useRef<HTMLDialogElement>(null);
    useEffect(() => {
        const d = el.current!;
        if (!suspended) d.showModal();
        return () => d.close();
    }, [suspended]);
    return createPortal(
        <dialog
            ref={el}
            aria-label={title}
            className={'xc-panel' + (wide ? ' xc-wide' : '')}
            onCancel={(e) => {
                e.preventDefault();
                if (!busy) close();
            }}
            onClick={(e) => {
                if (e.target === el.current && !busy) close();
            }}
        >
            <div>
                <header>
                    <div>
                        <h2>{title}</h2>
                        {sub && <small>{sub}</small>}
                    </div>
                    <button
                        type="button"
                        disabled={busy}
                        className="btn sm"
                        aria-label={uiText("关闭")}
                        onClick={close}
                    >
                        <Icon name="x" size={16} />
                    </button>
                </header>
                {children}
            </div>
        </dialog>,
        document.body,
    );
}
export function gameMenu(e: React.MouseEvent, open: () => void, toggle: () => void, star: boolean) {
    e.preventDefault();
    const items = [
        {name: uiText("进入游戏"), run: open},
        {name: star ? uiText("取消收藏") : uiText("收藏游戏"), run: toggle},
        {name: uiText("模块管理"), run: () => window.dispatchEvent(new Event('xc:modules'))},
    ];
    window.dispatchEvent(new CustomEvent<Menu>('xc:menu', {detail: {x: e.clientX, y: e.clientY, items,anchor:e.currentTarget as HTMLElement}}));
}
type Menu = {x: number; y: number; anchor?:HTMLElement; items: {name: string; run: () => void; disabled?:boolean}[]};
export function ContextMenus() {
    const [menu, setMenu] = useState<Menu>();
    const ref = useRef<HTMLDivElement>(null);
    useEffect(() => {
        const close = () => setMenu(undefined);
        const custom = (e: Event) => {
            const detail=(e as CustomEvent<Menu>).detail;
            if (detail.items.length) setMenu({...detail,anchor:detail.anchor||document.activeElement as HTMLElement});
        };
        const outside = (e: Event) => {
            if (!ref.current?.contains(e.target as Node)) close();
        };
        const show = (e: MouseEvent) => {
            if (
                !(e.target instanceof HTMLElement || e.target instanceof SVGElement) ||
                e.target.closest('input,[role=combobox],textarea,[contenteditable]')
            )
                return;
            if (e.target.closest('[data-game-menu],[data-library-file-menu]')) return;
            const row = e.target.closest(
                '.backup-item,.gl-tool,.share-row,.gl-card,.gl-game,.gl-list-row,[data-quick-menu]',
            );
            const copyable=e.target.closest('code,pre,.backup-path,.raw-workspace-path');
            if (!row && !copyable) {
                close();
                return;
            }
            e.preventDefault();
            const items = Array.from(row?.querySelectorAll<HTMLButtonElement>('button:not(:disabled)')||[])
                .filter((btn) => !!btn.offsetWidth)
                .map((btn) => ({
                    name: btn.getAttribute('aria-label') || btn.title || btn.textContent?.trim() || '',
                    run: () => btn.click(),
                }))
                .filter((i) => i.name && i.name.length < 70);
            if (row?.matches('.gl-tool'))
                items.push({name: uiText("模块管理"), run: () => window.dispatchEvent(new Event('xc:modules'))});
            const selection=window.getSelection();
            const selected=copyable&&selection?.anchorNode&&copyable.contains(selection.anchorNode)?selection.toString():'';
            items.push({
                name: copyable ? selected?uiText("复制选中文本"):uiText("复制内容") : uiText("复制信息"),
                run: () =>
                    void copyText(copyable?(selected||(copyable as HTMLElement).innerText):(row as HTMLElement).innerText || '').catch(() => {}),
            });
            const anchor=e.target.closest<HTMLElement>('button,[tabindex]')||row?.querySelector<HTMLElement>('button')||copyable as HTMLElement;
            const rect=anchor?.getBoundingClientRect();
            setMenu({x: e.clientX||rect?.left||8,y:e.clientY||rect?.bottom||8,items,anchor:anchor||undefined});
        };
        window.addEventListener('xc:menu', custom);
        document.addEventListener('contextmenu', show);
        document.addEventListener('pointerdown', outside, true);
        window.addEventListener('blur', close);
        window.addEventListener('resize', close);
        window.addEventListener('scroll', outside, true);
        return () => {
            window.removeEventListener('xc:menu', custom);
            document.removeEventListener('contextmenu', show);
            document.removeEventListener('pointerdown', outside, true);
            window.removeEventListener('blur', close);
            window.removeEventListener('resize', close);
            window.removeEventListener('scroll', outside, true);
        };
    }, []);
    useLayoutEffect(() => {
        const el = ref.current;
        if (!el || !menu) return;
        el.showPopover?.();
        el.style.top = Math.max(8, Math.min(menu.y, innerHeight - el.offsetHeight - 8)) + 'px';
        el.style.left = Math.max(8, Math.min(menu.x, innerWidth - el.offsetWidth - 8)) + 'px';
        el.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({preventScroll:true});
        return ()=>{if(el.isConnected&&el.hidePopover&&el.matches(':popover-open'))el.hidePopover();};
    }, [menu]);
    const dismiss=()=>{setMenu(undefined);if(menu?.anchor?.isConnected)menu.anchor.focus({preventScroll:true});};
    return (
        menu &&
        createPortal(
            <div
                className="xc-context"
                popover="manual"
                ref={ref}
                role="menu"
                onKeyDown={(e) => {
                    if (e.key === 'Escape' || e.key === 'Tab') {e.preventDefault();e.stopPropagation();dismiss();}
                    if (['ArrowDown', 'ArrowUp','Home','End'].includes(e.key)) {
                        e.preventDefault();
                        e.stopPropagation();
                        const list = Array.from(ref.current!.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'));
                        if(!list.length)return;
                        list[
                            e.key==='Home'?0:e.key==='End'?list.length-1:(list.indexOf(document.activeElement as HTMLButtonElement) +
                                (e.key === 'ArrowDown' ? 1 : -1) +
                                list.length) %
                                list.length
                        ].focus();
                    }
                }}
            >
                {menu.items.map((o, i) => (
                    <button
                        role="menuitem"
                        key={i}
                        disabled={o.disabled}
                        aria-disabled={o.disabled||undefined}
                        onClick={() => {
                            dismiss();
                            o.run();
                        }}
                    >
                        {o.name}
                    </button>
                ))}
            </div>,
            menu.anchor?.closest('dialog[open]')||document.body,
        )
    );
}
