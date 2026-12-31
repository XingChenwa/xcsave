import {language, uiText} from '../i18n';
import {useState} from 'react';
import type {PS5DecryptScope, PS5TransferSave} from '../types';
import {prettySize} from '../lib/format';
import {Icon} from './Icon';
import './decrypt-scope.css';

const preferenceKey = 'xcsave.ps5.decryptScope';
const options = [
    {id: 'all', label: uiText("全部解密"), icon: 'layers'},
    {id: 'game', label: uiText("单个游戏"), icon: 'gamepad'},
    {id: 'slot', label: uiText("单个存档槽"), icon: 'file'},
] as const;

export function defaultDecryptScope(): PS5DecryptScope {
    try {
        const value = localStorage.getItem(preferenceKey);
        if (value === 'game' || value === 'slot') return value;
    } catch {
        /* Defaults also work without local storage. */
    }
    return 'all';
}

export function DecryptScopeButtons({
    scope,
    onChange,
}: {
    scope: PS5DecryptScope;
    onChange: (scope: PS5DecryptScope) => void;
}) {
    return (
        <div className="decrypt-options" role="group" aria-label={uiText("解密范围")}>
            {options.map(({id, label, icon}) => (
                <button key={id} type="button" aria-pressed={scope === id} onClick={() => onChange(id)}>
                    <Icon name={icon} size={16} />
                    {label}
                </button>
            ))}
        </div>
    );
}

export function DecryptPreference() {
    const [scope, setScope] = useState(defaultDecryptScope);
    const [error, setError] = useState(false);
    return (
        <section className="decrypt-preference">
            <strong>{uiText("默认解密范围")}</strong>
            <DecryptScopeButtons
                scope={scope}
                onChange={(next) => {
                    try {
                        localStorage.setItem(preferenceKey, next);
                        setScope(next);
                        setError(false);
                    } catch {
                        setError(true);
                    }
                }}
            />
            {error ? (
                <p role="alert">{uiText("无法保存偏好，请在下载时选择。")}</p>
            ) : (
                <p>{uiText("两项服务共用。下载时可改本次范围。")}</p>
            )}
        </section>
    );
}

export type DecryptRow = {id: string; title: string; detail: string; size: number};

export function gamesForOwner(saves: PS5TransferSave[], owner: string): DecryptRow[] {
    const games = new Map<string, DecryptRow>();
    for (const save of saves) {
        const id = save.titleId.trim().toUpperCase();
        if (!id || !owner || save.owner.toLowerCase() !== owner.toLowerCase()) continue;
        const item = games.get(id) ?? {id, title: id, detail: id, size: 0};
        if (item.title === id && save.titleName?.trim()) item.title = save.titleName.trim();
        item.size += save.size;
        games.set(id, item);
    }
    return [...games.values()].sort((a, b) => a.title.localeCompare(b.title, language, {numeric: true}));
}

export function DecryptRows({
    rows,
    selected,
    onSelect,
    slots = false,
}: {
    rows: DecryptRow[];
    selected?: string;
    onSelect?: (id: string) => void;
    slots?: boolean;
}) {
    const [query, setQuery] = useState('');
    const filter = query.trim().toLowerCase();
    const shown = rows.filter((item) => (item.title + ' ' + item.detail).toLowerCase().includes(filter));
    const label = slots ? uiText("存档槽") : uiText("游戏");
    return (
        <>
            {rows.length > 5 && onSelect && (
                <input
                    type="search"
                    className="decrypt-search"
                    aria-label={uiText("搜索") + label}
                    value={query}
                    placeholder={slots ? uiText("搜索槽位或原始文件名") : uiText("搜索游戏名称或 Title ID")}
                    onChange={(event) => {
                        const value = event.currentTarget.value;
                        setQuery(value);
                        const active = rows.find((row) => row.id === selected);
                        if (
                            active &&
                            !(active.title + ' ' + active.detail)
                                .toLowerCase()
                                .includes(value.trim().toLowerCase())
                        )
                            onSelect('');
                    }}
                />
            )}
            <div className="decrypt-rows" role="group" aria-label={label + uiText("列表")}>
                {shown.map((item) => {
                    const content = (
                        <>
                            {onSelect && <span className="decrypt-dot" aria-hidden="true" />}
                            <span className="decrypt-name">
                                <strong title={item.title}>{item.title}</strong>
                                {item.detail !== item.title && (
                                    <small title={item.detail}>{item.detail}</small>
                                )}
                            </span>
                            <span className="decrypt-size">{prettySize(item.size)}</span>
                        </>
                    );
                    return onSelect ? (
                        <button
                            className="decrypt-row"
                            key={item.id}
                            type="button"
                            aria-pressed={item.id === selected}
                            onClick={() => onSelect(item.id)}
                        >
                            {content}
                        </button>
                    ) : (
                        <div className="decrypt-row" key={item.id}>
                            {content}
                        </div>
                    );
                })}
                {!shown.length && (
                    <p className="transfer-empty">{query ? uiText("没有匹配的") + label : uiText("暂无可选的") + label}</p>
                )}
            </div>
        </>
    );
}
